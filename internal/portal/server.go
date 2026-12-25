package portal

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// Errors returned by the Portal server.
var (
	ErrNoSession      = errors.New("portal: no active session for user")
	ErrNoChallenge    = errors.New("portal: session has no valid challenge")
	ErrNASNotFound    = errors.New("portal: NAS not configured")
	ErrNASRejected    = errors.New("portal: NAS rejected the request")
	ErrRequestTimeout = errors.New("portal: no response from NAS")
)

// NAS is a Portal-capable access device.
type NAS struct {
	Addr   string // "host:port"; port defaults to 2000 when omitted
	Secret string // legacy configuration field; Portal V2 does not use a packet shared secret
}

// MacQuery describes a REQ_MACBINDING_INFO (type 0x30 / 48) received from a NAS.
// The device asks whether this terminal MAC has a matching enabled RADIUS user
// binding; the Portal server only reports the lookup result.
type MacQuery struct {
	NASAddr  string // resolved NAS Portal address (host:port)
	UserIP   string // terminal IPv4 from the packet header
	MAC      string // normalized terminal MAC, empty when the packet has none
	BASIP    string // BAS address carried in Type 48 attribute 0x0a
	NASID    string // NAS identifier carried in Type 48 attribute 0x30
	SerialNo uint16
	ReqID    uint16
}

// MacQueryResult is resolved by the application layer against the RADIUS
// user's MAC binding data. Matched controls the Type 49 ErrCode; Username is
// returned as binding information when a unique enabled user is found.
type MacQueryResult struct {
	Matched  bool
	Username string
}

// ServerConfig controls the Portal UDP server.
type ServerConfig struct {
	BindHost    string                           // listener host (default 0.0.0.0)
	BindPort    int                              // single local UDP port (default 50100), used for BOTH directions
	NASPort     int                              // default NAS Portal port (default 2000)
	Timeout     time.Duration                    // response wait per attempt (default 5s)
	Retries     int                              // retransmissions after the first try (default 2)
	SessionTTL  time.Duration                    // session lifetime (default 10m)
	SecretFor   func(host string) (string, bool) // legacy callback; bool acts as a trusted-NAS allow-list
	OnNtfLogout func(userIP, username string)    // legacy callback for NTF_LOGOUT
	OnNotification func(Notification)             // confirmed NAS notifications; no guessed ACK is sent
	// OnMacQuery resolves REQ_MACBINDING_INFO (type 48) against the RADIUS user's
	// configured MAC binding. A nil resolver answers with Type 49 ErrCode=1.
	// The handler only reports the lookup result; the NAS decides whether to
	// initiate a separate RADIUS authentication exchange.
	OnMacQuery func(MacQuery) MacQueryResult
}

func (c *ServerConfig) normalize() {
	if c.BindHost == "" {
		c.BindHost = "0.0.0.0"
	}
	if c.BindPort <= 0 {
		c.BindPort = 50100
	}
	if c.NASPort <= 0 {
		c.NASPort = 2000
	}
	if c.Timeout <= 0 {
		c.Timeout = 5 * time.Second
	}
	if c.Retries < 0 {
		c.Retries = 0
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 10 * time.Minute
	}
}

// Session tracks one Portal authentication attempt. SerialNo identifies
// the Challenge request for auth_ticket correlation; each later request gets
// its own SerialNo, while ReqID carries the NAS-issued auth correlation value.
type Session struct {
	SerialNo  uint16
	UserIP    net.IP
	Username  string
	ReqID     uint16
	Challenge []byte
	UpdatedAt time.Time
	NASHost   string
	AuthState string
}

type pendingRequest struct {
	expectedType   MessageType
	expectedRemote string
	expectedUserIP string
	expectedReqID  uint16
	checkReqID     bool
	result         chan *Packet
}

// Server implements the Portal V2 protocol side. It sends requests to NAS
// devices and processes their responses/notifications on a single UDP socket.
type Server struct {
	cfg       ServerConfig
	conn      net.PacketConn
	serial    atomic.Uint32
	sessions  map[uint16]*Session
	byNASUserIP map[string]uint16
	flowLocks  [256]sync.Mutex
	pending   map[uint16]*pendingRequest
	nasByHost map[string]*NAS
	mu        sync.RWMutex
	closeOnce sync.Once
	done      chan struct{}
}

func NewServer(cfg ServerConfig) *Server {
	cfg.normalize()
	s := &Server{
		cfg:       cfg,
		sessions:  make(map[uint16]*Session),
		byNASUserIP: make(map[string]uint16),
		pending:   make(map[uint16]*pendingRequest),
		nasByHost: make(map[string]*NAS),
		done:      make(chan struct{}),
	}
	s.serial.Store(uint32(time.Now().UnixNano() & 0xffff))
	return s
}

// Listen binds the UDP socket and starts the receive loop. It blocks until
// Close is called or a fatal socket error occurs.
func (s *Server) Listen() error {
	addr := net.JoinHostPort(s.cfg.BindHost, strconv.Itoa(s.cfg.BindPort))
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return fmt.Errorf("portal: listen %s: %w", addr, err)
	}
	s.conn = conn
	zap.S().Infof("Starting Huawei/CMCC Portal V2 server on %s", addr)
	return s.serve(conn)
}

// serve runs the receive loop on an already bound socket. Tests inject a
// loopback socket through this method.
func (s *Server) serve(conn net.PacketConn) error {
	go s.cleanupLoop()
	buffer := make([]byte, MaxPacketLen+1)
	for {
		n, remote, err := conn.ReadFrom(buffer)
		if err != nil {
			select {
			case <-s.done:
				return nil
			default:
			}
			return fmt.Errorf("portal: read: %w", err)
		}
		go s.handlePacket(buffer[:n], remote)
	}
}

// Close stops the server. Safe to call multiple times.
func (s *Server) Close() error {
	var err error
	s.closeOnce.Do(func() {
		close(s.done)
		if s.conn != nil {
			err = s.conn.Close()
		}
	})
	return err
}

// nextSerial returns a non-zero, monotonically increasing SerialNo.
func (s *Server) nextSerial() uint16 {
	for {
		v := uint16(s.serial.Add(1))
		if v != 0 {
			return v
		}
	}
}

// RegisterNAS registers a Portal-capable NAS. The host key is the address
// without a port; the stored Addr (with optional port) is used when sending.
func (s *Server) RegisterNAS(nas *NAS) error {
	host, _, err := nasHostPort(nas, s.cfg.NASPort)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.nasByHost[host] = &NAS{Addr: nas.Addr, Secret: nas.Secret}
	s.mu.Unlock()
	return nil
}

// UnregisterNAS removes a registered NAS.
func (s *Server) UnregisterNAS(addr string) {
	host := addr
	if h, _, err := net.SplitHostPort(addr); err == nil {
		host = h
	}
	s.mu.Lock()
	delete(s.nasByHost, host)
	s.mu.Unlock()
}

// ResolveNAS looks up a registered NAS by address (with or without port).
// Unregistered addresses are accepted only when the legacy SecretFor callback
// explicitly allows the host; its returned secret is not used by Portal packets.
func (s *Server) ResolveNAS(addr string) (*NAS, error) {
	host, _, err := nasHostPort(&NAS{Addr: addr}, s.cfg.NASPort)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	nas := s.nasByHost[host]
	s.mu.RUnlock()
	if nas != nil {
		return &NAS{Addr: nas.Addr, Secret: nas.Secret}, nil
	}
	if s.trustedNAS(host) {
		return &NAS{Addr: addr}, nil
	}
	return nil, ErrNASNotFound
}

// trustedNAS authorizes Portal traffic by registered NAS source address.
// Portal V2 has no packet-level Authenticator; this is an address allow-list,
// not cryptographic packet authentication.
func (s *Server) trustedNAS(host string) bool {
	s.mu.RLock()
	nas := s.nasByHost[host]
	s.mu.RUnlock()
	if nas != nil {
		return true
	}
	if s.cfg.SecretFor != nil {
		_, ok := s.cfg.SecretFor(host)
		return ok
	}
	return false
}

func nasHostPort(nas *NAS, defaultPort int) (string, string, error) {
	if nas == nil || nas.Addr == "" {
		return "", "", ErrNASNotFound
	}
	host, port, err := net.SplitHostPort(nas.Addr)
	if err != nil {
		host = nas.Addr
		port = strconv.Itoa(defaultPort)
	}
	if port == "" {
		port = strconv.Itoa(defaultPort)
	}
	if host == "" {
		return "", "", ErrNASNotFound
	}
	return host, net.JoinHostPort(host, port), nil
}

// handlePacket processes one inbound NAS packet: ACKs are routed to the
// waiting sendAndWait call; notifications are handled inline.
func (s *Server) handlePacket(data []byte, remote net.Addr) {
	packet, err := Parse(data)
	if err != nil {
		zap.L().Warn("portal packet parse failed",
			zap.String("namespace", "portal"),
			zap.String("remote", remote.String()), zap.Error(err))
		return
	}
	host, _, err := net.SplitHostPort(remote.String())
	if err != nil {
		host = remote.String()
	}
	if !s.trustedNAS(host) {
		zap.L().Warn("portal packet from unregistered NAS dropped",
			zap.String("namespace", "portal"), zap.String("remote", host))
		return
	}

	switch packet.Type {
	case TypeAckChallenge, TypeAckAuth, TypeAckLogout, TypeAckInfo:
		s.handleAck(packet, remote)
	case TypeNtfLogout:
		s.handleNtfLogout(packet, remote, host)
	case TypeNtfMacUserLogon, TypeNtfMacUserLogout:
		s.handleNotification(packet, remote)
	case TypeReqMacBindingInfo:
		s.handleMacQuery(packet, remote, host)
	default:
		zap.L().Warn("portal unsupported message dropped",
			zap.String("type", packet.Type.String()), zap.String("remote", host))
	}
}

func (s *Server) handleAck(packet *Packet, remote net.Addr) {
	s.mu.RLock()
	pend, ok := s.pending[packet.SerialNo]
	s.mu.RUnlock()
	if !ok || packet.Type != pend.expectedType || remote.String() != pend.expectedRemote ||
		packet.UserIP.String() != pend.expectedUserIP ||
		(pend.checkReqID && packet.ReqID != pend.expectedReqID) {
		return // late, duplicate, or unrelated response
	}
	select {
	case pend.result <- packet:
	default:
	}
}

func (s *Server) handleNtfLogout(packet *Packet, remote net.Addr, host string) {
	notification, err := ParseNotification(packet, remote.String())
	if err != nil {
		zap.L().Warn("portal logout notification rejected", zap.String("remote", remote.String()), zap.Error(err))
		return
	}
	userIP := notification.UserIP
	zap.S().Infow("portal forced logout notification",
		"namespace", "portal", "user_ip", userIP, "username", notification.Username)
	// Only clear the Portal attempt created through this NAS. Portal logout
	// never synthesizes or terminates a RADIUS Accounting session.
	s.mu.Lock()
	key := portalSessionKey(host, net.ParseIP(userIP))
	if serial, ok := s.byNASUserIP[key]; ok {
		if session := s.sessions[serial]; session != nil && session.NASHost == host {
			delete(s.byNASUserIP, key)
			delete(s.sessions, serial)
		}
	}
	s.mu.Unlock()
	if s.cfg.OnNtfLogout != nil {
		s.cfg.OnNtfLogout(userIP, notification.Username)
	}
	if s.cfg.OnNotification != nil {
		s.cfg.OnNotification(notification)
	}
	// H3C Portal command references define ACK_NTF_LOGOUT as the response
	// to NTF_LOGOUT. The minimal response uses the common 16-byte fixed header,
	// echoes request correlation fields, and carries no TLVs. Confirm this
	// response layout against the target NAS capture before vendor certification.
	s.ackNotification(TypeAckNtfLogout, packet, remote)
}

func (s *Server) handleNotification(packet *Packet, remote net.Addr) {
	notification, err := ParseNotification(packet, remote.String())
	if err != nil {
		zap.L().Warn("portal notification rejected", zap.String("remote", remote.String()), zap.Error(err))
		return
	}
	zap.S().Debugw("portal NAS notification received",
		"namespace", "portal",
		"type", notification.Type.String(),
		"nas", notification.NASAddr,
		"user_ip", notification.UserIP,
		"username", notification.Username,
		"session_id", notification.SessionID)
	if s.cfg.OnNotification != nil {
		s.cfg.OnNotification(notification)
	}
	// NTF_USER_HEARTBEAT / NTF_MACUSER_LOGON / NTF_MACUSER_LOGOUT are
	// one-way notifications in the supplied captures. No ACK is invented.
}

func portalAttrIPv4(packet *Packet, attrType byte) string {
	value, ok := packet.GetAttr(attrType)
	if !ok || len(value) != net.IPv4len {
		return ""
	}
	return net.IP(value).String()
}

// handleMacQuery answers REQ_MACBINDING_INFO (Type 48) with ACK_MACBINDING_INFO (Type 49).
// This exchange only reports whether a matching RADIUS user binding exists;
// it never starts Challenge/Auth. The NAS owns any subsequent RADIUS request.
func (s *Server) handleMacQuery(packet *Packet, remote net.Addr, host string) {
	_, nasAddr, err := nasHostPort(&NAS{Addr: host}, s.cfg.NASPort)
	if err != nil {
		zap.L().Warn("portal MAC binding query from unresolvable NAS dropped", zap.String("remote", host))
		return
	}
	query := MacQuery{
		NASAddr:  nasAddr,
		UserIP:   packet.UserIP.To4().String(),
		MAC:      packet.MacAddress(),
		BASIP:    portalAttrIPv4(packet, AttrBasIP),
		NASID:    packet.GetStringAttr(AttrNASID),
		SerialNo: packet.SerialNo,
		ReqID:    packet.ReqID,
	}
	result := MacQueryResult{}
	if query.MAC != "" && s.cfg.OnMacQuery != nil {
		result = s.cfg.OnMacQuery(query)
	}

	errCode := ErrReject
	if result.Matched && result.Username != "" {
		errCode = ErrSuccess
	} else {
		result = MacQueryResult{}
	}
	resp := NewPacket(TypeAckMacBindingInfo, packet.AuthType, packet.SerialNo, packet.ReqID, packet.UserIP, errCode)
	resp.Version = packet.Version
	resp.Reserved = packet.Reserved
	resp.UserPort = packet.UserPort
	// The observed Type 49 failure response echoes the request context TLVs.
	// Keep the same confirmed context fields for either ErrCode. Do not invent
	// a success-only username attribute until a successful device capture
	// confirms that response layout.
	for _, attr := range packet.Attributes {
		switch attr.Type {
		case AttrUserMac, AttrBasIP, AttrNASID:
			if err := resp.AddAttr(attr.Type, attr.Value); err != nil {
				zap.L().Error("portal ACK_MACBINDING_INFO attribute encode failed", zap.Error(err))
				return
			}
		}
	}
	wire, err := resp.Encode()
	if err != nil {
		zap.L().Error("portal ACK_MACBINDING_INFO encode failed", zap.Error(err))
		return
	}
	if s.conn != nil {
		if _, err := s.conn.WriteTo(wire, remote); err != nil {
			zap.L().Error("portal ACK_MACBINDING_INFO write failed", zap.Error(err))
		}
	}
}

func (s *Server) ackNotification(typ MessageType, request *Packet, remote net.Addr) {
	resp := NewPacket(typ, request.AuthType, request.SerialNo, request.ReqID, request.UserIP, ErrSuccess)
	resp.Version = request.Version
	resp.Reserved = request.Reserved
	resp.UserPort = request.UserPort
	wire, err := resp.Encode()
	if err != nil {
		zap.L().Error("portal notification ACK encode failed", zap.Error(err))
		return
	}
	if s.conn != nil {
		if _, err := s.conn.WriteTo(wire, remote); err != nil {
			zap.L().Error("portal notification ACK write failed", zap.Error(err))
		}
	}
}

// sendAndWait sends a request, retransmitting identical Portal wire bytes on
// timeout, and returns the first response matching the expected message type.
func (s *Server) sendAndWait(nas *NAS, packet *Packet) (*Packet, error) {
	host, addr, err := nasHostPort(nas, s.cfg.NASPort)
	if err != nil {
		return nil, err
	}
	if !s.trustedNAS(host) {
		return nil, ErrNASNotFound
	}
	wire, err := packet.Encode()
	if err != nil {
		return nil, err
	}
	target := mustResolveUDP(addr)
	if s.conn == nil {
		return nil, errors.New("portal: server is not listening")
	}

	expectedType := responseType(packet.Type)
	if expectedType == 0 {
		return nil, fmt.Errorf("portal: no response type defined for %s", packet.Type)
	}
	pend := &pendingRequest{
		expectedType:   expectedType,
		expectedRemote: target.String(),
		expectedUserIP: packet.UserIP.To4().String(),
		expectedReqID:  packet.ReqID,
		checkReqID:     packet.Type != TypeReqChallenge,
		result:         make(chan *Packet, 1),
	}
	s.mu.Lock()
	s.pending[packet.SerialNo] = pend
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, packet.SerialNo)
		s.mu.Unlock()
	}()

	for attempt := 0; attempt <= s.cfg.Retries; attempt++ {
		if _, err := s.conn.WriteTo(wire, target); err != nil {
			return nil, fmt.Errorf("portal: write to NAS: %w", err)
		}
		timer := time.NewTimer(s.cfg.Timeout)
		select {
		case resp := <-pend.result:
			timer.Stop()
			return resp, nil
		case <-timer.C:
			if attempt == s.cfg.Retries {
				return nil, ErrRequestTimeout
			}
			zap.S().Debugw("portal request timed out, retransmitting",
				"namespace", "portal", "serial", packet.SerialNo, "type", packet.Type.String(), "attempt", attempt+1)
		case <-s.done:
			timer.Stop()
			return nil, errors.New("portal: server closed")
		}
	}
	return nil, ErrRequestTimeout
}

// SendHeartbeat sends the captured Portal-to-NAS heartbeat message (Type 14).
// The target profile's response behavior is not established by the supplied
// capture, so this is a one-way send and does not wait for an ACK.
func (s *Server) SendHeartbeat(nas *NAS, userIP net.IP, reqID uint16, textInfo string) error {
	if userIP == nil || userIP.To4() == nil {
		return errors.New("portal: user IP must be IPv4")
	}
	host, addr, err := nasHostPort(nas, s.cfg.NASPort)
	if err != nil {
		return err
	}
	if !s.trustedNAS(host) {
		return ErrNASNotFound
	}
	if s.conn == nil {
		return errors.New("portal: server is not listening")
	}
	packet := NewPacket(TypeNtfHeartbeat, AuthChap, s.nextSerial(), reqID, userIP, ErrSuccess)
	if textInfo != "" {
		if err := packet.AddStringAttr(AttrTextInfo, textInfo); err != nil {
			return err
		}
	}
	wire, err := packet.Encode()
	if err != nil {
		return err
	}
	_, err = s.conn.WriteTo(wire, mustResolveUDP(addr))
	if err != nil {
		return fmt.Errorf("portal: send user heartbeat: %w", err)
	}
	return nil
}

// responseType returns the response expected for a request message.
func responseType(typ MessageType) MessageType {
	switch typ {
	case TypeReqChallenge:
		return TypeAckChallenge
	case TypeReqAuth:
		return TypeAckAuth
	case TypeReqLogout:
		return TypeAckLogout
	case TypeReqInfo:
		return TypeAckInfo
	default:
		return 0
	}
}

// mustResolveUDP converts a "host:port" string to a UDP address.
func mustResolveUDP(addr string) net.Addr {
	if a, err := net.ResolveUDPAddr("udp", addr); err == nil {
		return a
	}
	return &net.UDPAddr{} // unreachable in practice; WriteTo will fail visibly
}

// Challenge starts a CHAP authentication: REQ_CHALLENGE → ACK_CHALLENGE,
// caching the challenge and NAS-assigned ReqID in a new session.
func (s *Server) Challenge(nas *NAS, username string, userIP net.IP) (*Session, error) {
	if userIP == nil || userIP.To4() == nil {
		return nil, errors.New("portal: user IP must be IPv4")
	}
	unlock := s.lockSessionFlow(nasHost(nas, s.cfg.NASPort), userIP)
	defer unlock()
	return s.challenge(nas, username, userIP)
}

func (s *Server) challenge(nas *NAS, username string, userIP net.IP) (*Session, error) {
	if userIP == nil || userIP.To4() == nil {
		return nil, errors.New("portal: user IP must be IPv4")
	}
	serial := s.nextSerial()
	p := NewPacket(TypeReqChallenge, AuthChap, serial, 0, userIP, 0)
	resp, err := s.sendAndWait(nas, p)
	if err != nil {
		return nil, err
	}
	if resp.ErrCode != ErrSuccess && resp.ErrCode != ErrLinkEstablished {
		return nil, fmt.Errorf("%w: challenge errcode=0x%02x", ErrNASRejected, resp.ErrCode)
	}
	challenge, ok := resp.GetAttr(AttrChallenge)
	if !ok || len(challenge) != 16 {
		return nil, ErrNoChallenge
	}
	session := &Session{
		SerialNo:  serial,
		UserIP:    append(net.IP(nil), userIP.To4()...),
		Username:  username,
		ReqID:     resp.ReqID,
		Challenge: append([]byte(nil), challenge...),
		UpdatedAt: time.Now(),
		NASHost:   nasHost(nas, s.cfg.NASPort),
		AuthState: "challenge_ready",
	}
	key := portalSessionKey(session.NASHost, userIP)
	s.mu.Lock()
	if previous, exists := s.byNASUserIP[key]; exists {
		delete(s.sessions, previous)
	}
	s.sessions[serial] = session
	s.byNASUserIP[key] = serial
	s.mu.Unlock()
	return session, nil
}

// Authenticate sends REQ_AUTH with either CHAP (hashed with the cached
// challenge) or PAP (plaintext, no Challenge step needed), then sends
// AFF_ACK_AUTH on success. RADIUS itself is performed by the NAS.
func (s *Server) Authenticate(nas *NAS, userIP net.IP, username, password string, pap bool) (byte, string, error) {
	if userIP == nil || userIP.To4() == nil {
		return ErrFailed, "", errors.New("portal: user IP must be IPv4")
	}
	unlock := s.lockSessionFlow(nasHost(nas, s.cfg.NASPort), userIP)
	defer unlock()
	return s.authenticate(nas, userIP, username, password, pap)
}

func (s *Server) authenticate(nas *NAS, userIP net.IP, username, password string, pap bool) (byte, string, error) {
	if userIP == nil || userIP.To4() == nil {
		return ErrFailed, "", errors.New("portal: user IP must be IPv4")
	}
	host := nasHost(nas, s.cfg.NASPort)
	key := portalSessionKey(host, userIP)
	s.mu.RLock()
	serial, ok := s.byNASUserIP[key]
	session := s.sessions[serial]
	s.mu.RUnlock()
	if !ok || session == nil || session.NASHost != host || session.Username != username {
		return ErrFailed, "", ErrNoSession
	}

	authType := AuthChap
	authSerial := s.nextSerial()
	p := NewPacket(TypeReqAuth, authType, authSerial, session.ReqID, userIP, 0)
	_ = p.AddStringAttr(AttrUserName, username)
	if pap {
		authType = AuthPap
		p.AuthType = AuthPap
		if err := p.AddStringAttr(AttrPassword, password); err != nil {
			return ErrFailed, "", err
		}
	} else {
		chap, err := ChapPassword(ChapID(session.ReqID), password, session.Challenge)
		if err != nil {
			return ErrFailed, "", err
		}
		if err := p.AddAttr(AttrChapPassword, chap[:]); err != nil {
			return ErrFailed, "", err
		}
	}

	resp, err := s.sendAndWait(nas, p)
	if err != nil {
		return ErrFailed, "", err
	}
	info := resp.GetStringAttr(AttrTextInfo)
	errCode := resp.ErrCode
	if errCode == ErrSuccess || errCode == ErrLinkEstablished {
		// AFF_ACK_AUTH has no response; it is a plain Portal V2 notification.
		aff := NewPacket(TypeAffAckAuth, authType, authSerial, resp.ReqID, userIP, ErrSuccess)
		if s.trustedNAS(nasHost(nas, s.cfg.NASPort)) {
			if wire, err := aff.Encode(); err == nil && s.conn != nil {
				if _, err := s.conn.WriteTo(wire, mustResolveUDP(nasAddr(nas, s.cfg.NASPort))); err != nil {
					zap.L().Warn("portal AFF_ACK_AUTH write failed", zap.Error(err))
				}
			}
		}
		s.mu.Lock()
		session.UpdatedAt = time.Now()
		s.mu.Unlock()
	}
	return errCode, info, nil
}

func nasHost(nas *NAS, defaultPort int) string {
	host, _, err := nasHostPort(nas, defaultPort)
	if err != nil {
		return ""
	}
	return host
}

func nasAddr(nas *NAS, defaultPort int) string {
	_, addr, err := nasHostPort(nas, defaultPort)
	if err != nil {
		return ""
	}
	return addr
}

// Logout sends REQ_LOGOUT and waits for ACK_LOGOUT, then removes the session.
func (s *Server) Logout(nas *NAS, userIP net.IP) error {
	if userIP == nil || userIP.To4() == nil {
		return errors.New("portal: user IP must be IPv4")
	}
	host := nasHost(nas, s.cfg.NASPort)
	unlock := s.lockSessionFlow(host, userIP)
	defer unlock()
	key := portalSessionKey(host, userIP)
	s.mu.RLock()
	serial, ok := s.byNASUserIP[key]
	session := s.sessions[serial]
	s.mu.RUnlock()
	if ok && (session == nil || session.NASHost != host) {
		return ErrNoSession
	}
	// REQ_LOGOUT carries the terminal IP and does not require a prior
	// Challenge ReqID. Allow a mapped NAS logout after process restart even
	// when the in-memory Portal transaction has expired.
	logoutSerial := s.nextSerial()
	p := NewPacket(TypeReqLogout, 0, logoutSerial, 0, userIP, 0)
	if _, err := s.sendAndWait(nas, p); err != nil {
		return err
	}
	s.mu.Lock()
	if ok {
		delete(s.byNASUserIP, key)
		delete(s.sessions, serial)
	}
	s.mu.Unlock()
	return nil
}

// SessionByNASIP returns a copy of the active session scoped to a NAS IP and terminal IP.
func (s *Server) SessionByNASIP(nasAddr, userIP string) (*Session, bool) {
	host := nasAddr
	if h, _, err := net.SplitHostPort(nasAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(userIP)
	if ip == nil || ip.To4() == nil || host == "" {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	serial, ok := s.byNASUserIP[portalSessionKey(host, ip)]
	if !ok {
		return nil, false
	}
	session, ok := s.sessions[serial]
	if !ok || session.NASHost != host {
		return nil, false
	}
	copy := *session
	return &copy, true
}

// SessionByIP is retained for legacy callers. It returns a result only when the
// terminal IP maps to exactly one Portal session; ambiguous multi-NAS matches fail closed.
func (s *Server) SessionByIP(userIP string) (*Session, bool) {
	ip := net.ParseIP(userIP)
	if ip == nil || ip.To4() == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var found *Session
	for _, session := range s.sessions {
		if session.UserIP.Equal(ip) {
			if found != nil {
				return nil, false
			}
			found = session
		}
	}
	if found == nil {
		return nil, false
	}
	copy := *found
	return &copy, true
}

func portalSessionKey(nasHost string, userIP net.IP) string {
	return nasHost + "|" + userIP.To4().String()
}

// lockSessionFlow serializes a complete Portal login/logout flow for one NAS and terminal pair.
func (s *Server) lockSessionFlow(nasHost string, userIP net.IP) func() {
	key := portalSessionKey(nasHost, userIP)
	var hash uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		hash ^= uint32(key[i])
		hash *= 16777619
	}
	lock := &s.flowLocks[hash%uint32(len(s.flowLocks))]
	lock.Lock()
	return lock.Unlock
}

// SetSessionAuthState updates the in-memory Portal transaction state for one NAS and terminal IP.
func (s *Server) SetSessionAuthState(nasAddr string, userIP net.IP, state string) {
	host := nasAddr
	if h, _, err := net.SplitHostPort(nasAddr); err == nil {
		host = h
	}
	if userIP == nil || userIP.To4() == nil || state == "" {
		return
	}
	key := portalSessionKey(host, userIP)
	s.mu.Lock()
	if serial, ok := s.byNASUserIP[key]; ok {
		if session := s.sessions[serial]; session != nil && session.NASHost == host {
			session.AuthState = state
			session.UpdatedAt = time.Now()
		}
	}
	s.mu.Unlock()
}


func (s *Server) cleanupLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.mu.Lock()
			now := time.Now()
			for serial, session := range s.sessions {
				if now.Sub(session.UpdatedAt) > s.cfg.SessionTTL {
					delete(s.byNASUserIP, portalSessionKey(session.NASHost, session.UserIP))
					delete(s.sessions, serial)
				}
			}
			s.mu.Unlock()
		case <-s.done:
			return
		}
	}
}

// Context-aware wrapper used by tests and callers that need cancellation.
func (s *Server) Wait(ctx context.Context, userIP string) (*Session, error) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if session, ok := s.SessionByIP(userIP); ok {
			return session, nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
