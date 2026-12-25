// Package portalweb provides signed browser-session primitives exclusively for
// the standalone subscriber Self-Service application. Auth Portal protocol state
// and its one-time challenge tickets live in internal/portal and use separate keys.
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

// Session is the signed identity context for one Self-Service browser session.
// It is not an Auth Portal protocol session and deliberately contains no NAS,
// terminal, IP, MAC, or RADIUS accounting data.
type Session struct {
	UserID   int64  `json:"id,omitempty"`
	Username string `json:"u"`
	Nonce    string `json:"o"`
	Expires  int64  `json:"e"`
}

// Manager signs, verifies, and revokes Self-Service browser sessions only. Its
// key is domain-separated from Auth Portal challenge tickets, management JWT,
// payment, webhook, and protocol credentials.
type Manager struct {
	sessionKey []byte
	sessionTTL time.Duration
	mu         sync.Mutex
	revoked    map[string]time.Time
	revokedUsers map[int64]time.Time
	revokedUsernames map[string]time.Time
	lastGC     time.Time
}

func deriveKey(secret, label string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("toughradius:portal-web:" + label + ":v1"))
	return mac.Sum(nil)
}

// NewManager creates the signed Web-session manager.
func NewManager(secret string, sessionTTL time.Duration) *Manager {
	if sessionTTL <= 0 {
		sessionTTL = 12 * time.Hour
	}
	return &Manager{
		sessionKey: deriveKey(secret, "session"),
		sessionTTL: sessionTTL,
		revoked:    make(map[string]time.Time),
		revokedUsers: make(map[int64]time.Time),
		revokedUsernames: make(map[string]time.Time),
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
		if token[i] != '.' {
			continue
		}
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
	return errors.New("portal-web: malformed token")
}

// IssueSession signs a Web session for the authenticated subscriber using the legacy username-only identity.
func (m *Manager) IssueSession(username string) (string, error) {
	return m.issueSession(0, username)
}

// IssueIdentitySession signs a Web session using the stable user-system identity.
func (m *Manager) IssueIdentitySession(userID int64, username string) (string, error) {
	if userID <= 0 {
		return "", errors.New("portal-web: stable subscriber identity is required")
	}
	return m.issueSession(userID, username)
}

func (m *Manager) issueSession(userID int64, username string) (string, error) {
	if m == nil || username == "" {
		return "", errors.New("portal-web: subscriber identity is required")
	}
	n, err := nonce()
	if err != nil {
		return "", err
	}
	return seal(Session{
		UserID:   userID,
		Username: username,
		Nonce:    n,
		Expires:  time.Now().Add(m.sessionTTL).Unix(),
	}, m.sessionKey)
}

// VerifySession checks the signature, identity, expiry, and revocation state.
func (m *Manager) VerifySession(token string) (*Session, error) {
	if m == nil {
		return nil, errors.New("portal-web: session manager unavailable")
	}
	var session Session
	if err := unseal(token, m.sessionKey, &session); err != nil {
		return nil, err
	}
	if session.Expires <= time.Now().Unix() {
		return nil, errors.New("portal-web: session expired")
	}
	if session.Username == "" || session.Nonce == "" {
		return nil, errors.New("portal-web: incomplete session")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, revoked := m.revoked[token]; revoked {
		return nil, errors.New("portal-web: session revoked")
	}
	if session.UserID > 0 {
		if until, revoked := m.revokedUsers[session.UserID]; revoked && until.After(time.Now()) {
			return nil, errors.New("portal-web: subscriber sessions revoked")
		}
	}
	if until, revoked := m.revokedUsernames[session.Username]; revoked && until.After(time.Now()) {
		return nil, errors.New("portal-web: subscriber sessions revoked")
	}
	return &session, nil
}

// Revoke invalidates one Web session immediately.
func (m *Manager) Revoke(token string) {
	if m == nil || token == "" {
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

// RevokeUser invalidates all currently issued sessions for one stable subscriber identity.
func (m *Manager) RevokeUser(userID int64) {
	if m == nil || userID <= 0 { return }
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	m.revokedUsers[userID] = now.Add(m.sessionTTL)
	if m.lastGC.Add(time.Minute).Before(now) {
		for key, at := range m.revoked {
			if at.Add(m.sessionTTL).Before(now) { delete(m.revoked, key) }
		}
		for id, until := range m.revokedUsers {
			if until.Before(now) { delete(m.revokedUsers, id) }
		}
		for username, until := range m.revokedUsernames {
			if until.Before(now) { delete(m.revokedUsernames, username) }
		}
		m.lastGC = now
	}
}

// RevokeUsername also invalidates legacy username-only sessions during the token migration window.
func (m *Manager) RevokeUsername(username string) {
	if m == nil || username == "" { return }
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revokedUsernames[username] = time.Now().Add(m.sessionTTL)
}

// SessionTTL exposes the configured session lifetime.
func (m *Manager) SessionTTL() time.Duration { return m.sessionTTL }

// String implements fmt.Stringer without exposing signing material.
func (m *Manager) String() string {
	return fmt.Sprintf("portalweb.Manager(ttl=%s)", m.sessionTTL)
}
