package radiusd

import (
	"context"
	"errors"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/talkincode/toughradius/v9/internal/app"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
	"layeh.com/radius/rfc3576"
)

// DynAuthService implements the RFC 5176 Dynamic Authorization Server (DAS)
// role: it accepts CoA-Request / Disconnect-Request packets from upstream
// RADIUS servers (multi-level ISP topology) and relays the operation to the
// owning NAS through CoAService.
//
// Client identity is resolved independently as either an enabled proxy upstream
// or an inventoried NAS. A source IP matching both identities is ambiguous and
// is dropped; there is no shared/global fallback secret.
type dynAuthClient struct {
	kind       string // upstream | nas
	sourceIP   string
	upstreamID int64
	nasID      int64
	secret     []byte
}

type DynAuthService struct {
	*RadiusService
	coa *CoAService
}

func NewDynAuthService(radiusService *RadiusService) *DynAuthService {
	return &DynAuthService{
		RadiusService: radiusService,
		coa:           NewCoAService(radiusService),
	}
}

// dynAuthServer binds the UDP listener and serves packets until shutdown.
// Duplicate-request state is stored in the shared database, not process memory,
// so retransmissions are suppressed across restarts and service instances.
type dynAuthServer struct {
	conn    net.PacketConn
	service *DynAuthService
	cleanupCounter atomic.Uint64
}

// ListenDynAuthServer binds the dynamic-authorization UDP listener. It is a
// no-op when DynAuthEnabled is false or the radius service is disabled.
func ListenDynAuthServer(appCtx app.AppContext, service *DynAuthService) error {
	cfg := appCtx.Config()
	if !cfg.Radiusd.Enabled || !cfg.Radiusd.DynAuthEnabled {
		return nil
	}
	port := cfg.Radiusd.DynAuthPort
	if port <= 0 {
		port = DefaultCoAPort
	}
	addr := net.JoinHostPort(cfg.Radiusd.Host, strconv.Itoa(port))

	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck

	zap.S().Infof("Starting Radius Dynamic Authorization (CoA/DM) server on %s", addr)

	server := &dynAuthServer{conn: conn, service: service}
	buffer := make([]byte, 4096)
	for {
		n, remote, err := conn.ReadFrom(buffer)
		if err != nil {
			zap.L().Error("dynauth read error", zap.Error(err))
			return err
		}
		server.handlePacket(buffer[:n], remote)
	}
}

// handlePacket processes one inbound CoA/Disconnect request.
func (s *dynAuthServer) handlePacket(data []byte, remote net.Addr) {
	client, ok := s.service.resolveClient(remoteAddrHost(remote))
	if !ok {
		zap.L().Warn("dynauth request from unknown client dropped",
			zap.String("namespace", "dynauth"),
			zap.String("remote", remoteAddrHost(remote)),
		)
		return
	}

	packet, err := radius.Parse(data, client.secret)
	if err != nil {
		zap.L().Warn("dynauth packet parse failed",
			zap.String("namespace", "dynauth"),
			zap.String("remote", remoteAddrHost(remote)),
			zap.Error(err),
		)
		return
	}

	if result := s.service.verifyMessageAuthenticator(packet, client.secret); result != msgAuthValid {
		// RFC 5176 §3.4: a request with an invalid Message-Authenticator MUST
		// be silently discarded. An absent attribute is also rejected here so
		// only signed requests reach the session relay.
		zap.L().Warn("dynauth packet message-authenticator invalid, dropped",
			zap.String("namespace", "dynauth"),
			zap.String("remote", remoteAddrHost(remote)),
			zap.Int("result", int(result)),
		)
		return
	}

	// RFC 5176 §6.3: when Event-Timestamp is present, the DAS MUST reject
	// stale or future-dated requests silently. Absence remains accepted for
	// compatibility with deployed peers; outbound requests always include it.
	if !validDynAuthEventTimestamp(packet, time.Now().UTC(), dynAuthEventTimestampWindow) {
		zap.L().Warn("dynauth Event-Timestamp outside replay window, dropped",
			zap.String("namespace", "dynauth"),
			zap.String("remote", remoteAddrHost(remote)),
			zap.Int("identifier", int(packet.Identifier)),
			zap.String("code", packet.Code.String()),
		)
		return
	}

	if packet.Code != radius.CodeDisconnectRequest && packet.Code != radius.CodeCoARequest {
		zap.L().Warn("dynauth unsupported packet code dropped",
			zap.String("namespace", "dynauth"),
			zap.String("remote", remoteAddrHost(remote)),
			zap.String("code", packet.Code.String()),
		)
		return
	}

	// RFC 5176 §2.3: reserve the source IP/UDP port + Identifier before any
	// session side effect. A duplicate replays the exact cached response; a
	// duplicate arriving while the first request is processing is silently
	// discarded and can be retransmitted by the peer later.
	duplicate, cached, dedupErr := s.reserveDynAuthRequest(packet, remote, time.Now().UTC())
	if dedupErr != nil {
		zap.L().Error("dynauth duplicate journal unavailable; request dropped",
			zap.String("namespace", "dynauth"), zap.Error(dedupErr))
		return
	}
	if duplicate {
		if len(cached) > 0 {
			if _, err := s.conn.WriteTo(cached, remote); err != nil {
				zap.L().Error("dynauth duplicate response write failed", zap.Error(err))
			}
		}
		return
	}

	switch packet.Code {
	case radius.CodeDisconnectRequest:
		s.handleDisconnect(packet, client, remote)
	case radius.CodeCoARequest:
		s.handleCoA(packet, client, remote)
	default:
		zap.L().Warn("dynauth unsupported packet code dropped",
			zap.String("namespace", "dynauth"),
			zap.String("remote", remoteAddrHost(remote)),
			zap.String("code", packet.Code.String()),
		)
	}
}

// handleDisconnect resolves the targeted session and relays a
// Disconnect-Request to its NAS, replying ACK/NAK to the upstream.
func (s *dynAuthServer) handleDisconnect(packet *radius.Packet, client dynAuthClient, remote net.Addr) {
	if !validateDynAuthAttributes(packet, false, false) {
		s.reply(packet, client.secret, radius.CodeDisconnectNAK, rfc3576.ErrorCause_Value_UnsupportedAttribute, remote)
		return
	}
	target, id, nakCause, ok := s.service.resolveTarget(packet, client)
	if !ok {
		s.reply(packet, client.secret, radius.CodeDisconnectNAK, nakCause, remote)
		return
	}
	if client.kind == "nas" {
		// Persist the local state transition and its audit event atomically.
		// Never ACK a NAS-originated action if the audit record was not committed.
		if err := s.service.applyNASDynamicAuthorization(client, id.AcctSessionID, "nas_disconnect", 0); err != nil {
			s.reply(packet, client.secret, radius.CodeDisconnectNAK, rfc3576.ErrorCause_Value_ResourcesUnavailable, remote)
			return
		}
		// NAS-originated Disconnect updates only local session state. It is not
		// forwarded upstream and does not synthesize Accounting-Stop.
		s.reply(packet, client.secret, radius.CodeDisconnectACK, 0, remote)
		return
	}
	result, err := s.service.coa.Disconnect(context.Background(), target, id)
	s.relayResult(packet, client.secret, radius.CodeDisconnectACK, radius.CodeDisconnectNAK, result, err, remote)
}

// handleCoA resolves the targeted session and relays a CoA-Request with the
// authorization-change attributes (Session-Timeout, Filter-Id) to its NAS.
func (s *dynAuthServer) handleCoA(packet *radius.Packet, client dynAuthClient, remote net.Addr) {
	if !validateDynAuthAttributes(packet, true, client.kind == "upstream") {
		s.reply(packet, client.secret, radius.CodeCoANAK, rfc3576.ErrorCause_Value_UnsupportedAttribute, remote)
		return
	}
	target, id, nakCause, ok := s.service.resolveTarget(packet, client)
	if !ok {
		s.reply(packet, client.secret, radius.CodeCoANAK, nakCause, remote)
		return
	}

	if client.kind == "nas" {
		st := rfc2865.SessionTimeout_Get(packet)
		if st <= 0 || rfc2865.FilterID_GetString(packet) != "" {
			s.reply(packet, client.secret, radius.CodeCoANAK, rfc3576.ErrorCause_Value_UnsupportedAttribute, remote)
			return
		}
		if err := s.service.applyNASDynamicAuthorization(client, id.AcctSessionID, "nas_coa", int(st)); err != nil {
			s.reply(packet, client.secret, radius.CodeCoANAK, rfc3576.ErrorCause_Value_ResourcesUnavailable, remote)
			return
		}
		s.reply(packet, client.secret, radius.CodeCoAACK, 0, remote)
		return
	}

	var changes []AttributeSetter
	if st := rfc2865.SessionTimeout_Get(packet); st > 0 {
		changes = append(changes, WithSessionTimeout(uint32(st)))
	}
	if fid := rfc2865.FilterID_GetString(packet); fid != "" {
		changes = append(changes, WithFilterID(fid))
	}

	result, err := s.service.coa.CoA(context.Background(), target, id, changes...)
	s.relayResult(packet, client.secret, radius.CodeCoAACK, radius.CodeCoANAK, result, err, remote)
}

// resolveTarget extracts the session identity from the request, finds the
// matching online session and NAS. When the session cannot be resolved it
// returns the RFC 5176 Error-Cause for the NAK reply.
func (s *DynAuthService) resolveTarget(packet *radius.Packet, client dynAuthClient) (CoATarget, SessionIdentity, rfc3576.ErrorCause, bool) {
	acctSessionID := rfc2866.AcctSessionID_GetString(packet)
	if acctSessionID == "" {
		return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
	}

	online, err := s.SessionRepo.GetBySessionId(context.Background(), acctSessionID)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
		}
		return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_ResourcesUnavailable, false
	}

	requestUsername := rfc2865.UserName_GetString(packet)
	if requestUsername != "" {
		expectedUsername := online.Username
		if client.kind == "upstream" {
			if online.AuthSource != "upstream" || online.ProxyUpstreamID != client.upstreamID {
				return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
			}
			expectedUsername = online.ProxyUsername
		}
		if expectedUsername == "" || requestUsername != expectedUsername {
			return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
		}
	}
	requestNASID := rfc2865.NASIdentifier_GetString(packet)
	if requestNASID != "" && online.NasId != "" && online.NasId != "NA" && requestNASID != online.NasId {
		return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
	}
	requestNASIP := rfc2865.NASIPAddress_Get(packet)
	if requestNASIP != nil {
		ip := requestNASIP.String()
		if ip != online.NasAddr && ip != online.NasPaddr {
			return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
		}
	}
	if client.kind == "nas" {
		if online.NasPaddr != client.sourceIP {
			return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
		}
		return CoATarget{}, SessionIdentityFromOnline(online), 0, true
	}
	if client.kind != "upstream" || online.AuthSource != "upstream" || online.ProxyUpstreamID != client.upstreamID {
		return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
	}
	nas, err := s.GetNas(online.NasAddr, online.NasId)
	if err != nil {
		return CoATarget{}, SessionIdentity{}, rfc3576.ErrorCause_Value_SessionContextNotFound, false
	}
	return CoATargetFromNas(nas), SessionIdentityFromOnline(online), 0, true
}

// relayResult maps the NAS-side CoA exchange outcome onto the upstream reply.
func (s *dynAuthServer) relayResult(packet *radius.Packet, secret []byte, ack, nak radius.Code, result *CoAResult, err error, remote net.Addr) {
	if err != nil || (result != nil && !result.Success) {
		app.IncRadiusMetric(app.MetricsRadiusProxyDynAuthRelayFail)
		s.reply(packet, secret, nak, 0, remote)
		return
	}
	app.IncRadiusMetric(app.MetricsRadiusProxyDynAuthRelay)
	s.reply(packet, secret, ack, 0, remote)
}

// reply sends an ACK/NAK response to the dynamic-authorization client. The
// Response Authenticator is computed by packet.Encode (RFC 5176 §3.3) and the
// reply is signed with a Message-Authenticator per RFC 5176 §3.4.
func (s *dynAuthServer) reply(packet *radius.Packet, secret []byte, code radius.Code, cause rfc3576.ErrorCause, remote net.Addr) {
	resp := packet.Response(code)
	if cause != 0 {
		_ = rfc3576.ErrorCause_Set(resp, cause) //nolint:errcheck
	}
	if err := rfc2869.MessageAuthenticator_Set(resp, make([]byte, 16)); err == nil {
		if wire, marshalErr := resp.MarshalBinary(); marshalErr == nil {
			_ = rfc2869.MessageAuthenticator_Set(resp, computeMessageAuthenticator(wire, secret)) //nolint:errcheck
		}
	}
	wire, err := resp.Encode()
	if err != nil {
		zap.L().Error("dynauth reply encode error", zap.Error(err))
		return
	}
	if err := s.completeDynAuthRequest(packet, remote, wire, time.Now().UTC()); err != nil {
		zap.L().Error("dynauth duplicate journal response persistence failed",
			zap.String("namespace", "dynauth"), zap.Error(err))
	}
	if _, err := s.conn.WriteTo(wire, remote); err != nil {
		zap.L().Error("dynauth reply write error", zap.Error(err))
	}
}

// dynAuthDuplicateKey follows RFC 5176 §2.3: source IP, source UDP port and
// Identifier identify a duplicate dynamic-authorization request.
func dynAuthDuplicateKey(packet *radius.Packet, remote net.Addr) string {
	if packet == nil || remote == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(remote.String() + "|" + strconv.Itoa(int(packet.Identifier))))
	return hex.EncodeToString(sum[:])
}

// reserveDynAuthRequest durably reserves a request before session processing.
// A still-processing duplicate is dropped; a completed duplicate receives the
// exact previously signed response bytes.
func (s *dynAuthServer) reserveDynAuthRequest(packet *radius.Packet, remote net.Addr, now time.Time) (bool, []byte, error) {
	key := dynAuthDuplicateKey(packet, remote)
	if key == "" || s.service == nil || s.service.AppContext() == nil {
		return false, nil, errors.New("dynauth duplicate journal is unavailable")
	}
	db := s.service.AppContext().DB().WithContext(context.Background())
	// Expired duplicate journals are compacted opportunistically rather than
	// creating a cleanup write for every packet.
	if s.cleanupCounter.Add(1)%1000 == 0 {
		if err := db.Where("expires_at < ?", now).Delete(&domain.RadiusDynAuthDedup{}).Error; err != nil {
			return false, nil, err
		}
	}
	row := domain.RadiusDynAuthDedup{
		DedupKey: key, SourceEndpoint: remote.String(), Identifier: int(packet.Identifier),
		RequestCode: int(packet.Code), RequestAuthenticator: append([]byte(nil), packet.Authenticator[:]...),
		Status: "processing", ExpiresAt: now.Add(dynAuthEventTimestampWindow), CreatedAt: now, UpdatedAt: now,
	}
	res := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "dedup_key"}}, DoNothing: true,
	}).Create(&row)
	if res.Error != nil {
		return false, nil, res.Error
	}
	if res.RowsAffected == 1 {
		return false, nil, nil
	}

	// Reclaim only an expired row. The conditional update is the cross-instance
	// compare-and-swap; exactly one DAS instance can own the new request window.
	updates := map[string]interface{}{
		"source_endpoint": remote.String(), "identifier": int(packet.Identifier),
		"request_code": int(packet.Code),
		"request_authenticator": append([]byte(nil), packet.Authenticator[:]...),
		"status": "processing", "response_packet": nil,
		"expires_at": now.Add(dynAuthEventTimestampWindow), "created_at": now, "updated_at": now,
	}
	claim := db.Model(&domain.RadiusDynAuthDedup{}).
		Where("dedup_key = ? AND expires_at <= ?", key, now).Updates(updates)
	if claim.Error != nil {
		return false, nil, claim.Error
	}
	if claim.RowsAffected == 1 {
		return false, nil, nil
	}

	var existing domain.RadiusDynAuthDedup
	if err := db.Where("dedup_key = ?", key).First(&existing).Error; err != nil {
		return false, nil, err
	}
	if !now.Before(existing.ExpiresAt) {
		return false, nil, errors.New("dynauth duplicate journal claim raced; retry packet")
	}
	return true, append([]byte(nil), existing.ResponsePacket...), nil
}

func (s *dynAuthServer) completeDynAuthRequest(packet *radius.Packet, remote net.Addr, wire []byte, now time.Time) error {
	key := dynAuthDuplicateKey(packet, remote)
	if key == "" || s.service == nil || s.service.AppContext() == nil {
		return errors.New("dynauth duplicate journal is unavailable")
	}
	res := s.service.AppContext().DB().WithContext(context.Background()).
		Model(&domain.RadiusDynAuthDedup{}).
		Where("dedup_key = ? AND status = ? AND request_code = ? AND request_authenticator = ?",
			key, "processing", int(packet.Code), append([]byte(nil), packet.Authenticator[:]...)).
		Updates(map[string]interface{}{
			"status": "done", "response_packet": append([]byte(nil), wire...), "updated_at": now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("dynauth duplicate journal reservation was lost before response")
	}
	return nil
}

// validateDynAuthAttributes enforces the currently supported RFC 5176 attribute
// surface. Unsupported standard or vendor attributes are rejected rather than
// silently acknowledged after being dropped during NAS relay.
func validateDynAuthAttributes(packet *radius.Packet, allowSessionTimeout, allowFilterID bool) bool {
	if packet == nil {
		return false
	}
	for _, attr := range packet.Attributes {
		switch attr.Type {
		case rfc2865.UserName_Type,
			rfc2865.NASIPAddress_Type,
			rfc2865.NASIdentifier_Type,
			rfc2865.NASPort_Type,
			rfc2865.FramedIPAddress_Type,
			rfc2865.CallingStationID_Type,
			rfc2866.AcctSessionID_Type,
			rfc2869.NASPortID_Type,
			rfc2869.MessageAuthenticator_Type,
			rfc2869.EventTimestamp_Type:
			continue
		case rfc2865.SessionTimeout_Type:
			if allowSessionTimeout {
				continue
			}
		case rfc2865.FilterID_Type:
			if allowFilterID {
				continue
			}
		}
		return false
	}
	return true
}

// resolveClient identifies exactly one trusted dynamic-authorization peer.
// Upstream and NAS credentials are resolved with their own secret types. A
// collision is rejected rather than choosing one identity by lookup order.
func (s *DynAuthService) resolveClient(host string) (dynAuthClient, bool) {
	var upstreams []domain.RadiusUpstream
	if err := s.AppContext().DB().Where("role = ? AND status = ? AND addr = ?",
		domain.UpstreamRoleProxy, "enabled", host).Find(&upstreams).Error; err != nil {
		return dynAuthClient{}, false
	}
	var nasList []domain.NetNas
	if err := s.AppContext().DB().Where("ipaddr = ?", host).Find(&nasList).Error; err != nil {
		return dynAuthClient{}, false
	}
	if len(upstreams) > 1 || len(nasList) > 1 || (len(upstreams) == 1 && len(nasList) == 1) {
		zap.L().Warn("dynauth source identity is ambiguous; request dropped",
			zap.String("namespace", "dynauth"), zap.String("remote", host))
		return dynAuthClient{}, false
	}
	if len(upstreams) == 1 {
		up := upstreams[0]
		secret, err := secretvault.ResolveConfigured(context.Background(), s.Secrets, up.Secret, domain.SecretTypeUpstreamRADIUS)
		if err != nil || secret == "" {
			return dynAuthClient{}, false
		}
		return dynAuthClient{kind: "upstream", sourceIP: host, upstreamID: up.ID, secret: []byte(secret)}, true
	}
	if len(nasList) == 1 {
		nas := nasList[0]
		secret, err := secretvault.ResolveConfigured(context.Background(), s.Secrets, nas.Secret, domain.SecretTypeNASRADIUS)
		if err != nil || secret == "" {
			return dynAuthClient{}, false
		}
		return dynAuthClient{kind: "nas", sourceIP: host, nasID: nas.ID, secret: []byte(secret)}, true
	}
	return dynAuthClient{}, false
}

func remoteAddrHost(addr net.Addr) string {
	if host, _, err := net.SplitHostPort(addr.String()); err == nil {
		return host
	}
	return addr.String()
}

const dynAuthEventTimestampWindow = 300 * time.Second

// validDynAuthEventTimestamp enforces RFC 5176 §6.3 for requests carrying
// Event-Timestamp. Peers that omit the optional attribute remain accepted for
// backward compatibility; multiple or malformed instances fail closed.
func validDynAuthEventTimestamp(packet *radius.Packet, now time.Time, window time.Duration) bool {
	if packet == nil {
		return false
	}
	values, err := rfc2869.EventTimestamp_Gets(packet)
	if err != nil {
		return false
	}
	if len(values) == 0 {
		return true
	}
	if len(values) != 1 {
		return false
	}
	if window <= 0 {
		window = dynAuthEventTimestampWindow
	}
	timestamp := values[0]
	delta := now.Sub(timestamp)
	return delta <= window && delta >= -window
}
