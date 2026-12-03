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

func TestBindingSignatureProtectsMACResolvedAccount(t *testing.T) {
	manager := NewManager("portal-test-secret", time.Hour)
	token, err := manager.IssueBinding(Binding{
		UserIP: "10.110.0.26", NASAddr: "172.10.3.25:2000",
		MAC: "7C:67:A2:C2:8C:AB", BoundUsername: "alice@campus",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Alter the serialized account claim without recomputing the HMAC.
	mutated := token
	for i := 0; i+len("alice@campus") <= len(mutated); i++ {
		if mutated[i:i+len("alice@campus")] == "alice@campus" {
			mutated = mutated[:i] + "mallory@evil" + mutated[i+len("alice@campus"):]
			break
		}
	}
	if _, err := manager.VerifyBinding(mutated); err == nil {
		t.Fatal("tampered bound account claim unexpectedly verified")
	}
}
