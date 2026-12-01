package proxy

// Upstream session termination.
//
// A kicked session that belongs to a proxied realm must also be terminated on
// the upstream AAA. The protocol is configuration-driven, never guessed:
// "coa" sends an RFC 5176 Disconnect-Request to the upstream's CoA port,
// "radius" sends an RFC 2866 Accounting-Request with Acct-Status-Type=Stop to
// the upstream's accounting port. Both use the upstream shared secret, never
// the local NAS secret.

import (
	"fmt"
	"net"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

// NormalizeDisconnectMode maps a configured value to a supported mode.
// Unknown or empty values fall back to "coa" so an existing deployment keeps
// its previous behavior; callers should still validate configuration at write
// time through the management API.
func NormalizeDisconnectMode(mode string) string {
	if mode == domain.UpstreamDisconnectRADIUS {
		return domain.UpstreamDisconnectRADIUS
	}
	return domain.UpstreamDisconnectCoA
}

// UpstreamAcctPort returns the accounting port used for upstream Stop relays.
func UpstreamAcctPort(up *domain.RadiusUpstream) int {
	if up == nil || up.AcctPort <= 0 {
		return 1813
	}
	return up.AcctPort
}

// UpstreamCoAPort returns the dynamic-authorization port of an upstream.
func UpstreamCoAPort(up *domain.RadiusUpstream) int {
	if up == nil || up.CoaPort <= 0 {
		return 3799
	}
	return up.CoaPort
}

// UpstreamStopIdentity carries the session identifiers needed for an upstream
// Accounting-Stop. Username must already be converted to the operator account
// by the realm route's prefix/suffix rules.
type UpstreamStopIdentity struct {
	Username       string
	SessionID      string
	NASIP          string
	NASPortID      string
	CallingStation string
	SessionTime    int64
	InputOctets    int64
	OutputOctets   int64
	TerminateCause int
	Identifier     int
	EventTimestamp time.Time
}

// BuildUpstreamAcctStop builds a signed Accounting-Request(Stop) for an
// upstream AAA. The RFC 2866 Request Authenticator and Message-Authenticator
// are recomputed with the upstream secret; the packet never carries user
// passwords or challenge credentials.
func BuildUpstreamAcctStop(up *domain.RadiusUpstream, id UpstreamStopIdentity) (*radius.Packet, error) {
	if up == nil || up.Addr == "" || up.Secret == "" {
		return nil, fmt.Errorf("proxy: upstream address and secret are required")
	}
	if id.SessionID == "" {
		return nil, fmt.Errorf("proxy: acct session id is required for upstream stop")
	}

	secret := []byte(up.Secret)
	packet := radius.New(radius.CodeAccountingRequest, secret)
	packet.Identifier = byte(id.Identifier)
	if id.Username != "" {
		if err := rfc2865.UserName_SetString(packet, id.Username); err != nil {
			return nil, fmt.Errorf("proxy: set upstream stop user-name: %w", err)
		}
	}
	if err := rfc2866.AcctStatusType_Set(packet, rfc2866.AcctStatusType_Value_Stop); err != nil {
		return nil, fmt.Errorf("proxy: set upstream stop status: %w", err)
	}
	if err := rfc2866.AcctSessionID_SetString(packet, id.SessionID); err != nil {
		return nil, fmt.Errorf("proxy: set upstream stop session id: %w", err)
	}
	if err := rfc2866.AcctSessionTime_Set(packet, rfc2866.AcctSessionTime(maxInt64(id.SessionTime, 0))); err != nil {
		return nil, fmt.Errorf("proxy: set upstream stop session time: %w", err)
	}
	setOctets(packet, id.InputOctets, true)
	setOctets(packet, id.OutputOctets, false)

	cause := id.TerminateCause
	if cause <= 0 {
		cause = int(rfc2866.AcctTerminateCause_Value_AdminReset)
	}
	if err := rfc2866.AcctTerminateCause_Set(packet, rfc2866.AcctTerminateCause(cause)); err != nil {
		return nil, fmt.Errorf("proxy: set upstream stop terminate cause: %w", err)
	}
	if id.CallingStation != "" {
		if err := rfc2865.CallingStationID_SetString(packet, id.CallingStation); err != nil {
			return nil, fmt.Errorf("proxy: set upstream stop calling-station: %w", err)
		}
	}
	if id.NASPortID != "" {
		if err := rfc2869.NASPortID_SetString(packet, id.NASPortID); err != nil {
			return nil, fmt.Errorf("proxy: set upstream stop nas-port-id: %w", err)
		}
	}
	if ip := net.ParseIP(id.NASIP); ip != nil && ip.To4() != nil {
		if err := rfc2865.NASIPAddress_Set(packet, ip.To4()); err != nil {
			return nil, fmt.Errorf("proxy: set upstream stop nas-ip: %w", err)
		}
	}
	eventTime := id.EventTimestamp
	if eventTime.IsZero() {
		eventTime = time.Now().UTC()
	}
	if err := rfc2869.EventTimestamp_Set(packet, eventTime); err != nil {
		return nil, fmt.Errorf("proxy: set upstream stop event time: %w", err)
	}

	// RFC 2866 §3 uses a keyed Request Authenticator for Accounting-Request.
	// No Message-Authenticator is added here: RFC 3579 §3.3 only calls for it
	// on accounting packets carrying EAP-Message, and adding it after the
	// keyed authenticator would invalidate that authenticator (both values
	// cover the wire attributes, creating a circular dependency).
	if err := recomputeAcctAuthenticator(packet); err != nil {
		return nil, err
	}
	return packet, nil
}

// setOctets writes a 64-bit cumulative counter as the RFC 2866 32-bit low
// value plus the RFC 2869 Gigawords high value when the counter wrapped.
func setOctets(packet *radius.Packet, value int64, input bool) {
	if value < 0 {
		value = 0
	}
	low := uint32(value & 0xffffffff)
	high := uint32(value >> 32)
	if input {
		_ = rfc2866.AcctInputOctets_Set(packet, rfc2866.AcctInputOctets(low))
		if high > 0 {
			_ = rfc2869.AcctInputGigawords_Set(packet, rfc2869.AcctInputGigawords(high))
		}
		return
	}
	_ = rfc2866.AcctOutputOctets_Set(packet, rfc2866.AcctOutputOctets(low))
	if high > 0 {
		_ = rfc2869.AcctOutputGigawords_Set(packet, rfc2869.AcctOutputGigawords(high))
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
