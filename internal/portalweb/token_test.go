package portalweb

import (
	"testing"
	"time"
)

func TestBindingRoundTripPreservesMACResolvedAccount(t *testing.T) {
	manager := NewManager("portal-test-secret", time.Hour)
	token, err := manager.IssueBinding(Binding{
		UserIP: "10.110.0.26", NASAddr: "172.10.3.25:2000",
		MAC: "7C:67:A2:C2:8C:AB", BoundUsername: "alice@campus",
	})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := manager.VerifyBinding(token)
	if err != nil {
		t.Fatal(err)
	}
	if binding.BoundUsername != "alice@campus" {
		t.Fatalf("bound username = %q, want alice@campus", binding.BoundUsername)
	}
}

func TestBindingSignatureRejectsPayloadTampering(t *testing.T) {
	manager := NewManager("portal-test-secret", time.Hour)
	token, err := manager.IssueBinding(Binding{
		UserIP: "10.110.0.26", NASAddr: "172.10.3.25:2000",
		MAC: "7C:67:A2:C2:8C:AB", BoundUsername: "alice@campus",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Change the signed payload while keeping its original HMAC signature.
	replacement := "A"
	if token[0] == 'A' {
		replacement = "B"
	}
	mutated := replacement + token[1:]
	if _, err := manager.VerifyBinding(mutated); err == nil {
		t.Fatal("tampered binding payload unexpectedly verified")
	}
}
