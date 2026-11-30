package proxy

import (
	"crypto/md5"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

func TestNormalizeDisconnectMode(t *testing.T) {
	assert.Equal(t, domain.UpstreamDisconnectCoA, NormalizeDisconnectMode(""))
	assert.Equal(t, domain.UpstreamDisconnectCoA, NormalizeDisconnectMode("unknown"))
	assert.Equal(t, domain.UpstreamDisconnectCoA, NormalizeDisconnectMode(domain.UpstreamDisconnectCoA))
	assert.Equal(t, domain.UpstreamDisconnectRADIUS, NormalizeDisconnectMode(domain.UpstreamDisconnectRADIUS))
}

func TestBuildUpstreamAcctStop(t *testing.T) {
	up := &domain.RadiusUpstream{
		ID: 7, Addr: "10.0.0.9", AcctPort: 1813, CoaPort: 3799, Secret: "upsecret",
	}
	packet, err := BuildUpstreamAcctStop(up, UpstreamStopIdentity{
		Username:       "isp_alice",
		SessionID:      "sess-1",
		NASIP:          "10.0.0.1",
		NASPortID:      "eth0/1",
		CallingStation: "00:11:22:33:44:55",
		SessionTime:    120,
		InputOctets:    int64(1<<32) + 100,
		OutputOctets:   50,
	})
	require.NoError(t, err)

	assert.Equal(t, radius.CodeAccountingRequest, packet.Code)
	username, _ := rfc2865.UserName_LookupString(packet)
	assert.Equal(t, "isp_alice", username, "converted operator username must be sent")
	assert.Equal(t, rfc2866.AcctStatusType_Value_Stop, rfc2866.AcctStatusType_Get(packet))
	assert.Equal(t, "sess-1", rfc2866.AcctSessionID_GetString(packet))
	assert.Equal(t, rfc2866.AcctSessionTime(120), rfc2866.AcctSessionTime_Get(packet))
	assert.Equal(t, rfc2866.AcctInputOctets(100), rfc2866.AcctInputOctets_Get(packet))
	assert.Equal(t, rfc2869.AcctInputGigawords(1), rfc2869.AcctInputGigawords_Get(packet))
	assert.Equal(t, rfc2866.AcctOutputOctets(50), rfc2866.AcctOutputOctets_Get(packet))
	assert.Equal(t, rfc2866.AcctTerminateCause_Value_AdminReset, rfc2866.AcctTerminateCause_Get(packet))
	assert.Equal(t, "00:11:22:33:44:55", rfc2865.CallingStationID_GetString(packet))
	assert.Equal(t, "eth0/1", rfc2869.NASPortID_GetString(packet))

	_, hasMA := packet.Lookup(rfc2869.MessageAuthenticator_Type)
	assert.False(t, hasMA, "accounting stop without EAP must not carry a Message-Authenticator")
	_, hasPAP := packet.Lookup(rfc2865.UserPassword_Type)
	assert.False(t, hasPAP, "accounting stop must never carry credentials")
	_, hasCHAP := packet.Lookup(rfc2865.CHAPPassword_Type)
	assert.False(t, hasCHAP)

	// RFC 2866 Request Authenticator: MD5(packet with authenticator zeroed ||
	// upstream secret) must equal the authenticator on the wire.
	saved := packet.Authenticator
	packet.Authenticator = [16]byte{}
	wire, err := packet.MarshalBinary()
	require.NoError(t, err)
	packet.Authenticator = saved
	sum := md5.Sum(append(wire, []byte("upsecret")...))
	assert.Equal(t, sum[:], saved[:], "Request Authenticator must use the upstream secret")
}

func TestBuildUpstreamAcctStopValidatesInput(t *testing.T) {
	_, err := BuildUpstreamAcctStop(nil, UpstreamStopIdentity{SessionID: "s1"})
	assert.Error(t, err)

	_, err = BuildUpstreamAcctStop(&domain.RadiusUpstream{Addr: "10.0.0.9"}, UpstreamStopIdentity{SessionID: "s1"})
	assert.Error(t, err, "missing upstream secret must fail closed")

	_, err = BuildUpstreamAcctStop(&domain.RadiusUpstream{Addr: "10.0.0.9", Secret: "upsecret"}, UpstreamStopIdentity{})
	assert.Error(t, err, "missing acct session id must fail closed")
}

func TestUpstreamPortFallbacks(t *testing.T) {
	assert.Equal(t, 1813, UpstreamAcctPort(nil))
	assert.Equal(t, 3799, UpstreamCoAPort(nil))
	assert.Equal(t, 1813, UpstreamAcctPort(&domain.RadiusUpstream{AcctPort: -1}))
	assert.Equal(t, 3799, UpstreamCoAPort(&domain.RadiusUpstream{CoaPort: 0}))
	assert.Equal(t, 1813, UpstreamAcctPort(&domain.RadiusUpstream{AcctPort: 1813}))
}
