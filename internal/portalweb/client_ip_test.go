package portalweb

import "testing"

func TestResolveClientIPIgnoresForwardedHeaderFromUntrustedPeer(t *testing.T) {
	got, err := ResolveClientIP("198.51.100.10:443", "203.0.113.9", []string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "198.51.100.10" {
		t.Fatalf("client IP = %q, want 198.51.100.10", got)
	}
}

func TestResolveClientIPWalksTrustedProxyChainRightToLeft(t *testing.T) {
	got, err := ResolveClientIP(
		"10.0.0.2:443",
		"198.51.100.7, 10.0.0.1",
		[]string{"10.0.0.0/8"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got != "198.51.100.7" {
		t.Fatalf("client IP = %q, want 198.51.100.7", got)
	}
}

func TestResolveClientIPFailsClosedForInvalidTrustedProxyChain(t *testing.T) {
	if _, err := ResolveClientIP("10.0.0.2:443", "not-an-ip", []string{"10.0.0.0/8"}); err == nil {
		t.Fatal("invalid forwarded chain unexpectedly accepted")
	}
	if _, err := ResolveClientIP("10.0.0.2:443", "", []string{"10.0.0.0/8"}); err == nil {
		t.Fatal("missing forwarded chain unexpectedly accepted")
	}
}

func TestResolveClientIPSupportsIPv6(t *testing.T) {
	got, err := ResolveClientIP("[2001:db8::2]:443", "2001:db8::7", []string{"2001:db8::/32"})
	if err != nil {
		t.Fatal(err)
	}
	if got != "2001:db8::7" {
		t.Fatalf("client IP = %q, want 2001:db8::7", got)
	}
}
