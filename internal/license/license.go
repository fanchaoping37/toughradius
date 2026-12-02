// Package license implements offline commercial authorization validation.
//
// A license is an HMAC-SHA256 signed payload issued by the vendor. Signing is
// performed by a separate tool with the vendor key; the running product only
// holds a verification key and can therefore never mint its own license. A
// missing, tampered, expired or revoked license fails closed: the caller must
// refuse to start (or refuse the gated feature) rather than run unrestricted.
package license

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrMissing   = errors.New("license is not installed")
	ErrInvalid   = errors.New("license signature is invalid")
	ErrExpired   = errors.New("license has expired")
	ErrRevoked   = errors.New("license is revoked")
	ErrNodeLimit = errors.New("license node limit exceeded")
	ErrNoFeature = errors.New("license does not include feature")
	ErrNoSignKey = errors.New("license signing key is not configured")
)

// Payload is the canonical signed material. Field order is fixed by the
// canonical() encoding below; adding fields is a license format version bump.
type Payload struct {
	Customer  string   `json:"customer"`
	Features  []string `json:"features"`
	MaxNodes  int      `json:"max_nodes"`
	IssuedAt  int64    `json:"issued_at"`
	ExpiresAt int64    `json:"expires_at"`
}

// canonical produces a deterministic byte string independent of JSON map
// ordering, so signatures verify across Go versions and toolchains.
func canonical(p Payload) string {
	features := append([]string(nil), p.Features...)
	sort.Strings(features)
	return fmt.Sprintf("customer=%s\nfeatures=%s\nmax_nodes=%d\nissued_at=%d\nexpires_at=%d\n",
		p.Customer, strings.Join(features, ","), p.MaxNodes, p.IssuedAt, p.ExpiresAt)
}

func sign(key string, p Payload) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(canonical(p)))
	return hex.EncodeToString(mac.Sum(nil))
}

// Sign issues a signature for a payload. Only the vendor-side tool should be
// given the key; it is exported so the generator command can reuse this code.
func Sign(key string, p Payload) (string, error) {
	if strings.TrimSpace(key) == "" {
		return "", ErrNoSignKey
	}
	return sign(key, p), nil
}

// PayloadJSON serializes a payload for storage alongside the signature.
func PayloadJSON(p Payload) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Validate verifies signature, expiry, revocation and node limit. It returns
// the validated payload so callers can gate individual features.
func Validate(key, payloadJSON, signature, status string, nodes int, now time.Time) (Payload, error) {
	var p Payload
	if payloadJSON == "" || signature == "" {
		return p, ErrMissing
	}
	if strings.TrimSpace(key) == "" {
		return p, ErrNoSignKey
	}
	if err := json.Unmarshal([]byte(payloadJSON), &p); err != nil {
		return p, ErrInvalid
	}
	want := sign(key, p)
	got, err := hex.DecodeString(signature)
	if err != nil {
		return p, ErrInvalid
	}
	wantBytes, _ := hex.DecodeString(want)
	if !hmac.Equal(got, wantBytes) {
		return p, ErrInvalid
	}
	if strings.EqualFold(status, "revoked") {
		return p, ErrRevoked
	}
	if p.ExpiresAt > 0 && now.Unix() > p.ExpiresAt {
		return p, ErrExpired
	}
	if p.MaxNodes > 0 && nodes > p.MaxNodes {
		return p, ErrNodeLimit
	}
	return p, nil
}

// HasFeature reports whether the validated payload contains a feature. An
// empty feature list means "all features" for a full commercial license.
func HasFeature(p Payload, feature string) bool {
	if len(p.Features) == 0 {
		return true
	}
	for _, f := range p.Features {
		if strings.EqualFold(strings.TrimSpace(f), feature) || strings.TrimSpace(f) == "*" {
			return true
		}
	}
	return false
}

// RequireFeature combines validation and feature gating.
func RequireFeature(key, payloadJSON, signature, status string, nodes int, now time.Time, feature string) (Payload, error) {
	p, err := Validate(key, payloadJSON, signature, status, nodes, now)
	if err != nil {
		return p, err
	}
	if !HasFeature(p, feature) {
		return p, fmt.Errorf("%w: %s", ErrNoFeature, feature)
	}
	return p, nil
}
