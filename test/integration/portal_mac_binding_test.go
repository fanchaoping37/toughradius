//go:build integration

package integration

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portal"
	"github.com/talkincode/toughradius/v9/pkg/common"
)

// TestPortalMACBindingInfoExchange drives a real UDP Type 48/49 exchange
// against the Portal server and a PostgreSQL-backed RadiusUser MAC binding.
func TestPortalMACBindingInfoExchange(t *testing.T) {
	const portalSecret = "it-portal-secret"
	suffix := uniqueSuffix()
	username := "22aff7a047ae"
	require.NoError(t, h.appCtx.DB().Create(&domain.RadiusUser{
		ID:        common.UUIDint64(),
		Username:  username + "-" + suffix,
		MacAddr:   "22-AF-F7-A0-47-AE",
		Status:    common.ENABLED,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}).Error)

	// The RADIUS username is deliberately unique per run; the resolver returns
	// that exact account while looking up the MAC stored in RadiusUser.MacAddr.
	expectedUsername := username + "-" + suffix
	portalPort, err := freeUDPPort()
	require.NoError(t, err)
	server := portal.NewServer(portal.ServerConfig{
		BindHost: "127.0.0.1",
		BindPort: portalPort,
		SecretFor: func(host string) (string, bool) {
			return portalSecret, host == "127.0.0.1"
		},
		OnMacQuery: func(q portal.MacQuery) portal.MacQueryResult {
			result, lookupErr := portal.LookupRadiusUserMACBinding(h.appCtx.DB(), q.MAC)
			if lookupErr != nil {
				t.Errorf("lookup RADIUS MAC binding: %v", lookupErr)
				return portal.MacQueryResult{}
			}
			return result
		},
	})
	go func() { _ = server.Listen() }()
	t.Cleanup(func() { _ = server.Close() })
	serverAddr := fmt.Sprintf("127.0.0.1:%d", portalPort)
	require.NoError(t, waitForUDP(serverAddr, 3*time.Second))

	client, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer client.Close()
	require.NoError(t, client.SetReadDeadline(time.Now().Add(3*time.Second)))

	exchange := func(mac string) *portal.Packet {
		t.Helper()
		request := portal.NewPacket(portal.TypeReqMacBindingInfo, portal.AuthChap, 0x7eb9, 0, net.ParseIP("10.220.1.21"), 0)
		request.Version = portal.VersionV1
		// The supplied capture labels the first TLV Session-ID; its numeric
		// attribute code is not present in the decoded evidence.
		require.NoError(t, request.AddStringAttr(0x7e, mac))
		require.NoError(t, request.AddStringAttr(portal.AttrBasIP, "172.10.3.25"))
		require.NoError(t, request.AddStringAttr(0x7f, "SX-QZY-bas"))
		wire, encodeErr := request.EncodeRequest([]byte(portalSecret))
		require.NoError(t, encodeErr)
		_, writeErr := client.WriteTo(wire, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: portalPort})
		require.NoError(t, writeErr)

		buffer := make([]byte, portal.MaxPacketLen+1)
		n, _, readErr := client.ReadFrom(buffer)
		require.NoError(t, readErr)
		response, parseErr := portal.Parse(buffer[:n])
		require.NoError(t, parseErr)
		require.Equal(t, portal.TypeAckMacBindingInfo, response.Type)
		require.Equal(t, portal.VersionV1, response.Version)
		require.True(t, response.Verify([]byte(portalSecret), &request.Authenticator))
		return response
	}

	t.Run("unique enabled binding returns ErrCode zero", func(t *testing.T) {
		response := exchange("22:af:f7:a0:47:ae")
		require.Equal(t, byte(0), response.ErrCode)
		require.Equal(t, expectedUsername, response.GetStringAttr(portal.AttrUserName))
	})
	t.Run("unbound MAC returns ErrCode one response", func(t *testing.T) {
		response := exchange("22:f9:24:87:e3:ff")
		require.Equal(t, byte(1), response.ErrCode)
		require.Empty(t, response.GetStringAttr(portal.AttrUserName))
	})
}
