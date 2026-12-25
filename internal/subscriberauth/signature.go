// Package subscriberauth provides the service-authentication signature used by
// trusted Self-Service Portal backends when calling the user-system API.
package subscriberauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// SignatureWindow is the maximum accepted age or future skew for service API signatures.
const SignatureWindow = 5 * time.Minute

var (
	// ErrServiceSignatureInvalid represents a missing, stale, or invalid service signature.
	ErrServiceSignatureInvalid = errors.New("subscriber authentication service signature is invalid")
)

// SignRequest creates a hex HMAC-SHA256 signature for one server-to-server request.
func SignRequest(secret, method, path, timestamp string, body []byte) string {
	bodyHash := sha256.Sum256(body)
	message := method + "\n" + path + "\n" + timestamp + "\n" + hex.EncodeToString(bodyHash[:])
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyRequest validates the service signature and rejects timestamps outside the allowed window.
func VerifyRequest(secret, method, path, timestamp, signature string, body []byte, now time.Time) error {
	if secret == "" || timestamp == "" || signature == "" {
		return ErrServiceSignatureInvalid
	}
	unixTime, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrServiceSignatureInvalid
	}
	delta := now.Unix() - unixTime
	if delta < 0 {
		delta = -delta
	}
	if delta > int64(SignatureWindow/time.Second) {
		return ErrServiceSignatureInvalid
	}
	expected, err := hex.DecodeString(SignRequest(secret, method, path, timestamp, body))
	if err != nil {
		return ErrServiceSignatureInvalid
	}
	provided, err := hex.DecodeString(signature)
	if err != nil || !hmac.Equal(expected, provided) {
		return ErrServiceSignatureInvalid
	}
	return nil
}
