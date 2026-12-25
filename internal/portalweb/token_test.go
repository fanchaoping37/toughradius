package portalweb

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSessionRoundTripContainsOnlyWebIdentity(t *testing.T) {
	manager := NewManager("portal-test-secret", time.Hour)
	token, err := manager.IssueSession("alice@campus")
	if err != nil {
		t.Fatal(err)
	}
	session, err := manager.VerifySession(token)
	if err != nil {
		t.Fatal(err)
	}
	if session.Username != "alice@campus" {
		t.Fatalf("username = %q, want alice@campus", session.Username)
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[0])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]interface{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"nas", "ip", "mac", "sid", "as"} {
		if _, exists := claims[forbidden]; exists {
			t.Fatalf("Web session unexpectedly contains network claim %q", forbidden)
		}
	}
}

func TestSessionSignatureRejectsPayloadTampering(t *testing.T) {
	manager := NewManager("portal-test-secret", time.Hour)
	token, err := manager.IssueSession("alice")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		t.Fatalf("token parts = %d, want 2", len(parts))
	}
	mutated := "A" + parts[0][1:] + "." + parts[1]
	if _, err := manager.VerifySession(mutated); err == nil {
		t.Fatal("tampered session unexpectedly verified")
	}
}

func TestSessionRevoke(t *testing.T) {
	manager := NewManager("portal-test-secret", time.Hour)
	token, err := manager.IssueSession("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.VerifySession(token); err != nil {
		t.Fatal(err)
	}
	manager.Revoke(token)
	if _, err := manager.VerifySession(token); err == nil {
		t.Fatal("revoked session unexpectedly verified")
	}
}
