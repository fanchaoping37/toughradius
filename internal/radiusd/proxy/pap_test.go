package proxy

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

// microsoftVSA builds a raw Vendor-Specific attribute for Microsoft (IANA PEN
// 311), the namespace used by all MS-CHAP / MS-MPPE credentials.
func microsoftVSA(subType byte, value []byte) radius.Attribute {
	vsa := make([]byte, 4+2+len(value))
	binary.BigEndian.PutUint32(vsa[:4], microsoftVendorID)
	vsa[4] = subType
	vsa[5] = byte(len(vsa))
	copy(vsa[6:], value)
	return vsa
}

func TestBuildUpstreamPacketPAPOnlyStripsChallengeCredentials(t *testing.T) {
	orig := radius.New(radius.CodeAccessRequest, []byte("nassecret"))
	orig.Secret = []byte("nassecret")
	require.NoError(t, rfc2865.UserName_SetString(orig, "alice@campus"))
	require.NoError(t, rfc2865.UserPassword_SetString(orig, "campuspwd"))
	orig.Add(rfc2865.CHAPPassword_Type, radius.Attribute{0x01, 0xAA, 0xBB})
	orig.Add(rfc2865.CHAPChallenge_Type, radius.Attribute("challenge"))
	orig.Add(rfc2865.State_Type, radius.Attribute("state"))
	orig.Add(rfc2865.VendorSpecific_Type, microsoftVSA(1, []byte("mschap-response")))

	pkt, err := buildUpstreamPacket(orig,
		&domain.RadiusUpstream{Secret: "upsecret"},
		&domain.RadiusRealmRoute{}, "alice@campus")
	require.NoError(t, err)

	assert.Equal(t, "campuspwd", rfc2865.UserPassword_GetString(pkt))
	for _, typ := range []radius.Type{
		rfc2865.CHAPPassword_Type,
		rfc2865.CHAPChallenge_Type,
		rfc2865.State_Type,
		rfc2869.EAPMessage_Type,
	} {
		_, ok := pkt.Lookup(typ)
		assert.False(t, ok, "attribute %d must not be forwarded upstream", typ)
	}
	for _, attr := range pkt.Attributes {
		if attr.Type == rfc2865.VendorSpecific_Type && len(attr.Attribute) >= 4 {
			assert.NotEqual(t, microsoftVendorID, binary.BigEndian.Uint32(attr.Attribute[:4]),
				"Microsoft VSA must not reach a PAP upstream")
		}
	}
	_, hasMA := pkt.Lookup(rfc2869.MessageAuthenticator_Type)
	assert.True(t, hasMA, "Message-Authenticator must be re-signed for the upstream secret")
}

func TestBuildUpstreamPacketMappedPAPFromCHAP(t *testing.T) {
	orig := radius.New(radius.CodeAccessRequest, []byte("nassecret"))
	orig.Secret = []byte("nassecret")
	require.NoError(t, rfc2865.UserName_SetString(orig, "alice@campus"))
	orig.Add(rfc2865.CHAPPassword_Type, radius.Attribute{0x01, 0xAA})
	orig.Add(rfc2865.VendorSpecific_Type, microsoftVSA(25, []byte("mschap2-response")))

	route := &domain.RadiusRealmRoute{UserPrefix: "isp_", MappedPassword: "carrierpwd"}
	pkt, err := buildUpstreamPacket(orig, &domain.RadiusUpstream{Secret: "upsecret"}, route, "alice@campus")
	require.NoError(t, err)

	assert.Equal(t, "carrierpwd", rfc2865.UserPassword_GetString(pkt),
		"configured operator password must be sent as PAP")
	_, hasCHAP := pkt.Lookup(rfc2865.CHAPPassword_Type)
	assert.False(t, hasCHAP)
	uname, _ := rfc2865.UserName_LookupString(pkt)
	assert.Equal(t, "isp_alice", uname)
}

func TestBuildUpstreamPacketRejectsCHAPWithoutMappedPassword(t *testing.T) {
	orig := radius.New(radius.CodeAccessRequest, []byte("nassecret"))
	orig.Secret = []byte("nassecret")
	require.NoError(t, rfc2865.UserName_SetString(orig, "alice"))
	orig.Add(rfc2865.CHAPPassword_Type, radius.Attribute{0x01, 0xAA})

	_, err := buildUpstreamPacket(orig,
		&domain.RadiusUpstream{Secret: "upsecret"},
		&domain.RadiusRealmRoute{}, "alice")
	assert.ErrorIs(t, err, ErrUpstreamPAPRequired)
}

func TestBuildUpstreamPacketRejectsEAP(t *testing.T) {
	orig := radius.New(radius.CodeAccessRequest, []byte("nassecret"))
	orig.Secret = []byte("nassecret")
	require.NoError(t, rfc2865.UserName_SetString(orig, "alice"))
	orig.Add(rfc2869.EAPMessage_Type, radius.Attribute{0x02, 0x00, 0x00, 0x04})

	_, err := buildUpstreamPacket(orig,
		&domain.RadiusUpstream{Secret: "upsecret"},
		&domain.RadiusRealmRoute{MappedPassword: "carrierpwd"}, "alice")
	assert.ErrorIs(t, err, ErrEAPNotSupported)
}

func TestBuildUpstreamPacketNoCredentialAllowed(t *testing.T) {
	orig := radius.New(radius.CodeAccessRequest, []byte("nassecret"))
	orig.Secret = []byte("nassecret")
	require.NoError(t, rfc2865.UserName_SetString(orig, "00:11:22:33:44:55"))

	pkt, err := buildUpstreamPacket(orig,
		&domain.RadiusUpstream{Secret: "upsecret"},
		&domain.RadiusRealmRoute{}, "00:11:22:33:44:55")
	require.NoError(t, err)
	_, hasPAP := pkt.Lookup(rfc2865.UserPassword_Type)
	assert.False(t, hasPAP, "credential-less requests must not gain a password attribute")
}

func TestBuildUpstreamPacketAccountingUnaffected(t *testing.T) {
	orig := radius.New(radius.CodeAccountingRequest, []byte("nassecret"))
	orig.Secret = []byte("nassecret")
	require.NoError(t, rfc2865.UserName_SetString(orig, "alice"))
	orig.Add(rfc2866.AcctStatusType_Type, radius.NewInteger(2)) // Stop

	pkt, err := buildUpstreamPacket(orig,
		&domain.RadiusUpstream{Secret: "upsecret"},
		&domain.RadiusRealmRoute{}, "alice")
	require.NoError(t, err)
	assert.Equal(t, rfc2866.AcctStatusType(2), rfc2866.AcctStatusType_Get(pkt))
	uname, _ := rfc2865.UserName_LookupString(pkt)
	assert.Equal(t, "alice", uname)
}
