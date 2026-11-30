package proxy

// PAP-only egress enforcement.
//
// Frozen business rule (2026-11-27 clarification 2): requests sent from this
// project to an upstream RADIUS server, dial gateway or operator AAA always
// use PAP. CHAP, MS-CHAPv2 and EAP credentials must never leave the local
// authentication boundary. This file classifies inbound credentials and
// derives the single PAP password that may be rebuilt for the upstream.

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2869"
)

// ErrUpstreamPAPRequired is returned when an Access-Request carries only
// challenge-based credentials and no PAP password can be derived for the
// upstream. Such a request is rejected closed instead of leaking CHAP or
// MS-CHAP attributes to the operator AAA.
var ErrUpstreamPAPRequired = errors.New("proxy: upstream PAP credential unavailable")

// microsoftVendorID is the IANA PEN used by all MS-CHAP / MS-MPPE attributes.
const microsoftVendorID uint32 = 311

// challengeAttributeTypes are standard RADIUS attributes that belong to a
// challenge-based authentication conversation. State(24) is included because
// it only has meaning for a multi-round (typically EAP/CHAP) dialog; a PAP
// upstream request has no such dialog.
var challengeAttributeTypes = map[radius.Type]bool{
	rfc2865.CHAPPassword_Type:  true, // 3
	rfc2865.CHAPChallenge_Type: true, // 60 (also used as a DRCOM legacy attribute)
	rfc2865.State_Type:         true, // 24
	rfc2869.EAPMessage_Type:    true, // 79
}

// hasUpstreamChallengeAttribute reports whether any challenge-based credential
// attribute is present on the inbound packet.
func hasUpstreamChallengeAttribute(p *radius.Packet) bool {
	if p == nil {
		return false
	}
	for _, attr := range p.Attributes {
		if isUpstreamChallengeAttribute(attr) {
			return true
		}
	}
	return false
}

// isUpstreamChallengeAttribute reports whether a single attribute must be
// stripped before the packet is forwarded upstream. All Microsoft VSA
// attributes are treated as challenge/key material: MS-CHAP challenge,
// response, success/error and MS-MPPE keys are only meaningful for
// CHAP-based conversations and must not be sent in a PAP upstream request.
// Explicit operator-specific VSAs may still be injected afterwards by
// ApplyDialProxyProfile from validated route configuration.
func isUpstreamChallengeAttribute(attr *radius.AVP) bool {
	if attr == nil {
		return false
	}
	if challengeAttributeTypes[attr.Type] {
		return true
	}
	if attr.Type != rfc2865.VendorSpecific_Type || len(attr.Attribute) < 4 {
		return false
	}
	return binary.BigEndian.Uint32(attr.Attribute[:4]) == microsoftVendorID
}

// upstreamPAPPassword resolves the plaintext password for an upstream PAP
// request. The second return value distinguishes "no credential present"
// (for example a MAC-only or status request) from a deliberately empty
// password, so an empty configured password is still sent when requested.
//
// Precedence:
//  1. EAP-Message -> ErrEAPNotSupported (EAP is terminated locally);
//  2. route.MappedPassword -> configured operator-account password;
//  3. inbound PAP User-Password -> decrypted with the NAS secret on orig;
//  4. challenge-only credentials -> ErrUpstreamPAPRequired (fail closed);
//  5. no credential -> no User-Password is added to the upstream packet.
func upstreamPAPPassword(orig *radius.Packet, route *domain.RadiusRealmRoute) (string, bool, error) {
	if orig == nil {
		return "", false, ErrUpstreamPAPRequired
	}
	if hasEAPMessage(orig) {
		return "", false, ErrEAPNotSupported
	}
	if route != nil && route.MappedPassword != "" {
		return route.MappedPassword, true, nil
	}
	if UserPassword_Has(orig) {
		return rfc2865.UserPassword_GetString(orig), true, nil
	}
	if hasUpstreamChallengeAttribute(orig) {
		return "", false, fmt.Errorf("%w: username credentials are CHAP/MS-CHAP and no mapped password is configured", ErrUpstreamPAPRequired)
	}
	return "", false, nil
}
