//go:build integration

package integration

import (
	"encoding/hex"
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
	const portalSecret = "it-portal-secret" // legacy allow-list callback value; Portal packets do not use it
	username := "alice@campus"
	require.NoError(t, h.appCtx.DB().Create(&domain.RadiusUser{
		ID:        common.UUIDint64(),
		Username:  username,
		MacAddr:   "7C-67-A2-C2-8C-AB",
		BindMac:   1,
		Status:    common.ENABLED,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}).Error)

	// The RADIUS username is deliberately unique per run; the resolver returns
	// that exact account while looking up the MAC stored in RadiusUser.MacAddr.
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
		wire, decodeErr := hex.DecodeString("013000007eb900000adc0115000000030b0822f92487e3d80a06ac0a0319300c53582d515a592d626173")
		require.NoError(t, decodeErr)
		macBytes, macErr := net.ParseMAC(mac)
		require.NoError(t, macErr)
		copy(wire[18:24], macBytes)
		_, writeErr := client.WriteTo(wire, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: portalPort})
		require.NoError(t, writeErr)

		buffer := make([]byte, portal.MaxPacketLen+1)
		n, _, readErr := client.ReadFrom(buffer)
		require.NoError(t, readErr)
		response, parseErr := portal.Parse(buffer[:n])
		require.NoError(t, parseErr)
		require.Equal(t, portal.TypeAckMacBindingInfo, response.Type)
		require.Equal(t, portal.VersionV1, response.Version)
		return response
	}

	t.Run("unique enabled binding returns ErrCode zero", func(t *testing.T) {
		response := exchange("7c:67:a2:c2:8c:ab")
		require.Equal(t, byte(0), response.ErrCode)
		require.Equal(t, byte(3), response.AttrNum)
		require.Equal(t, "7C:67:A2:C2:8C:AB", response.MacAddress())
		require.Equal(t, "SX-QZY-bas", response.GetStringAttr(portal.AttrNASID))
	})
	t.Run("unbound MAC returns ErrCode one response", func(t *testing.T) {
		response := exchange("7c:67:a2:c2:8c:ff")
		require.Equal(t, byte(1), response.ErrCode)
		require.Equal(t, byte(3), response.AttrNum)
		require.Equal(t, "7C:67:A2:C2:8C:FF", response.MacAddress())
	})
}
