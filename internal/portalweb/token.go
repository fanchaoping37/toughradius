// Package portalweb provides the security primitives used by the hosted
// subscriber Portal page. It deliberately has no dependency on adminapi or
// on the Portal UDP protocol so the bindings can be reused by other entry
// points (for example a future native app) without creating import cycles.
package portalweb

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Binding describes the NAS redirect context captured when the login page is
// rendered. It is signed so a browser cannot swap the NAS address or user IP
// between the bootstrap call and the authentication call.
type Binding struct {
	UserIP    string `json:"i"`
	NASAddr   string `json:"n"`
	MAC       string `json:"m,omitempty"`
	BoundUsername string `json:"a,omitempty"`
	SSID      string `json:"s,omitempty"`
	ReturnURL string `json:"r,omitempty"`
	Profile   string `json:"p,omitempty"` // login page path that selected the NAS
	Pushed    bool   `json:"u,omitempty"` // NAS redirect entry (vs. direct visit)
	IPFromURL bool   `json:"h,omitempty"` // terminal IP came from a NAS-pushed URL
	Nonce     string `json:"o"`
	Expires   int64  `json:"e"`
}

// Session is the signed bearer context used by Portal Web APIs. Current
// terminal-session tokens are issued only after one exact RADIUS Accounting
// online row is found; self-service handlers read the username from this
// structure and never trust a client-supplied username.
type Session struct {
	Username      string `json:"u"`
	UserIP        string `json:"i"`
	NASAddr       string `json:"n"`
	MAC           string `json:"m,omitempty"`
	IPFromURL     bool   `json:"h,omitempty"` // legacy claim; current terminal tokens always bind the server-resolved IP
	OnlineID      int64  `json:"sid,omitempty"`
	AcctSessionID string `json:"as,omitempty"`
	Nonce         string `json:"o"`
	Expires       int64  `json:"e"`
}

// Manager signs and verifies Portal Web bindings and sessions. Keys are
// domain-separated from JWT, payment and Portal auth_ticket signatures so a
// token from one subsystem cannot be replayed in another.
type Manager struct {
	bindingKey []byte
	sessionKey []byte
	bindingTTL time.Duration
	sessionTTL time.Duration
	mu         sync.Mutex
	revoked    map[string]time.Time
	lastGC     time.Time
}

func deriveKey(secret, label string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("toughradius:portal-web:" + label + ":v1"))
	return mac.Sum(nil)
}

func NewManager(secret string, sessionTTL time.Duration) *Manager {
	if sessionTTL <= 0 {
		sessionTTL = 12 * time.Hour
	}
	return &Manager{
		bindingKey: deriveKey(secret, "binding"),
		sessionKey: deriveKey(secret, "session"),
		bindingTTL: 10 * time.Minute,
		sessionTTL: sessionTTL,
		revoked:    make(map[string]time.Time),
		lastGC:     time.Now(),
	}
}

func nonce() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func sign(payload []byte, key []byte) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func seal(value interface{}, key []byte) (string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(payload)
	return body + "." + sign([]byte(body), key), nil
}

func unseal(token string, key []byte, target interface{}) error {
	for i := 0; i < len(token); i++ {
		if token[i] == '.' {
			body, signature := token[:i], token[i+1:]
			expected := sign([]byte(body), key)
			if !hmac.Equal([]byte(expected), []byte(signature)) {
				return errors.New("portal-web: invalid signature")
			}
			payload, err := base64.RawURLEncoding.DecodeString(body)
			if err != nil {
				return errors.New("portal-web: malformed token")
			}
			if err := json.Unmarshal(payload, target); err != nil {
				return errors.New("portal-web: malformed claims")
			}
			return nil
		}
	}
	return errors.New("portal-web: malformed token")
}

// IssueBinding signs the redirect context observed by the server.
func (m *Manager) IssueBinding(in Binding) (string, error) {
	n, err := nonce()
	if err != nil {
		return "", err
	}
	in.Nonce = n
	in.Expires = time.Now().Add(m.bindingTTL).Unix()
	return seal(in, m.bindingKey)
}

// VerifyBinding checks signature and expiry of a bootstrap binding token.
func (m *Manager) VerifyBinding(token string) (*Binding, error) {
	var b Binding
	if err := unseal(token, m.bindingKey, &b); err != nil {
		return nil, err
	}
	if b.Expires <= time.Now().Unix() {
		return nil, errors.New("portal-web: binding expired")
	}
	if b.UserIP == "" || b.NASAddr == "" {
		return nil, errors.New("portal-web: incomplete binding")
	}
	return &b, nil
}

// IssueSession signs a bearer session for a subscriber self-service context.
func (m *Manager) IssueSession(username, userIP, nasAddr, mac string, ipFromURL bool) (string, error) {
	return m.issueSession(Session{
		Username: username, UserIP: userIP, NASAddr: nasAddr, MAC: mac, IPFromURL: ipFromURL,
	})
}

// IssueTerminalSession signs a bearer token bound to one exact RADIUS Accounting
// online row. The row ID and Acct-Session-Id are both retained to prevent a
// stale token from targeting a later session that reuses the same terminal IP.
func (m *Manager) IssueTerminalSession(username, userIP, nasAddr, mac string, onlineID int64, acctSessionID string) (string, error) {
	if username == "" || userIP == "" || nasAddr == "" || onlineID <= 0 || acctSessionID == "" {
		return "", errors.New("portal-web: complete exact online session identity is required")
	}
	return m.issueSession(Session{
		Username: username, UserIP: userIP, NASAddr: nasAddr, MAC: mac,
		OnlineID: onlineID, AcctSessionID: acctSessionID,
	})
}

func (m *Manager) issueSession(s Session) (string, error) {
	n, err := nonce()
	if err != nil {
		return "", err
	}
	s.Nonce = n
	s.Expires = time.Now().Add(m.sessionTTL).Unix()
	return seal(s, m.sessionKey)
}

// VerifySession checks a bearer token and rejects revoked or expired sessions.
func (m *Manager) VerifySession(token string) (*Session, error) {
	var s Session
	if err := unseal(token, m.sessionKey, &s); err != nil {
		return nil, err
	}
	if s.Expires <= time.Now().Unix() {
		return nil, errors.New("portal-web: session expired")
	}
	if s.Username == "" || s.UserIP == "" {
		return nil, errors.New("portal-web: incomplete session")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, revoked := m.revoked[token]; revoked {
		return nil, errors.New("portal-web: session revoked")
	}
	return &s, nil
}

// Revoke invalidates one session token immediately (used by logout).
func (m *Manager) Revoke(token string) {
	if token == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revoked[token] = time.Now()
	if m.lastGC.Add(time.Minute).Before(time.Now()) {
		now := time.Now()
		for key, at := range m.revoked {
			if at.Add(m.sessionTTL).Before(now) {
				delete(m.revoked, key)
			}
		}
		m.lastGC = now
	}
}

// SessionTTL exposes the configured lifetime for API responses.
func (m *Manager) SessionTTL() time.Duration { return m.sessionTTL }

// String implements fmt.Stringer without leaking signing keys.
func (m *Manager) String() string { return fmt.Sprintf("portalweb.Manager(ttl=%s)", m.sessionTTL) }
