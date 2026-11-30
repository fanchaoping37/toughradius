package proxy

import (
	"crypto/hmac"
	"crypto/md5"
	"errors"

	"layeh.com/radius"
	"layeh.com/radius/rfc2869"
)

// ErrUpstreamResponseMAInvalid reports that an upstream Access-Accept/Reject
// omitted or mishandled its RFC 3579 Message-Authenticator. Because every
// proxied Access-Request is signed, the upstream response is required to carry
// a valid attribute; an UNKNOWN response must never be relayed to the NAS as
// a successful authentication.
var ErrUpstreamResponseMAInvalid = errors.New("proxy: upstream response message-authenticator invalid")

// verifyUpstreamMessageAuthenticator validates the upstream response with the
// upstream shared secret. It is intentionally independent of the NAS secret:
// proxy responses are re-signed for the NAS only after this check succeeds.
func verifyUpstreamMessageAuthenticator(resp *radius.Packet, secret []byte) error {
	values, err := rfc2869.MessageAuthenticator_Gets(resp)
	if err != nil || len(values) != 1 || len(values[0]) != md5.Size {
		return ErrUpstreamResponseMAInvalid
	}
	wire, err := resp.MarshalBinary()
	if err != nil {
		return ErrUpstreamResponseMAInvalid
	}
	buf := append([]byte(nil), wire...)
	for i := 20; i+2 <= len(buf); {
		attrLen := int(buf[i+1])
		if attrLen < 2 || i+attrLen > len(buf) {
			return ErrUpstreamResponseMAInvalid
		}
		if buf[i] == byte(rfc2869.MessageAuthenticator_Type) && attrLen == 18 {
			for j := i + 2; j < i+attrLen; j++ {
				buf[j] = 0
			}
		}
		i += attrLen
	}
	mac := hmac.New(md5.New, secret)
	mac.Write(buf)
	if !hmac.Equal(values[0], mac.Sum(nil)) {
		return ErrUpstreamResponseMAInvalid
	}
	return nil
}
