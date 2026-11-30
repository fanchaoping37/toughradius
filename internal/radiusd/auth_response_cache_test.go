package radiusd

import (
	"net"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
)

type authDedupAppContext struct {
	metricsTestAppContext
	db *gorm.DB
}

func (a *authDedupAppContext) DB() *gorm.DB { return a.db }

func authDedupTestService(t *testing.T) (*AuthService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "auth-dedup.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&domain.RadiusAuthDedup{}))
	return &AuthService{RadiusService: &RadiusService{
		appCtx: &authDedupAppContext{db: db},
	}}, db
}

func authDedupTestRequest(port int, secret []byte) *radius.Request {
	pkt := radius.New(radius.CodeAccessRequest, secret)
	pkt.Identifier = 42
	pkt.Authenticator = [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	_ = rfc2865.UserName_SetString(pkt, "dedup-user")
	_ = rfc2865.ProxyState_Add(pkt, []byte("ps-one"))
	_ = rfc2865.ProxyState_Add(pkt, []byte("ps-two"))
	return &radius.Request{
		Packet:     pkt,
		RemoteAddr: &net.UDPAddr{IP: net.ParseIP("192.0.2.10"), Port: port},
		LocalAddr:  &net.UDPAddr{IP: net.ParseIP("192.0.2.1"), Port: 1812},
	}
}

func TestAuthResponseCacheReplaysExactResponse(t *testing.T) {
	svc, _ := authDedupTestService(t)
	secret := []byte("dedup-secret")
	req := authDedupTestRequest(34000, secret)

	firstWriter := &captureResponseWriter{}
	first := newAuthResponseCache(svc, firstWriter, req)
	require.False(t, first.ClaimOrReplay(), "first request must claim the dedup key")

	resp := req.Response(radius.CodeAccessAccept)
	_ = rfc2865.ReplyMessage_SetString(resp, "accepted")
	require.NoError(t, first.Write(resp))
	require.NotNil(t, firstWriter.last)

	secondWriter := &captureResponseWriter{}
	secondReq := authDedupTestRequest(34000, secret)
	second := newAuthResponseCache(svc, secondWriter, secondReq)
	require.True(t, second.ClaimOrReplay(), "retransmission must be served from cache")
	require.NotNil(t, secondWriter.last, "cached response must be written to the NAS")

	firstWire, err := firstWriter.last.Encode()
	require.NoError(t, err)
	secondWire, err := secondWriter.last.Encode()
	require.NoError(t, err)
	assert.Equal(t, firstWire, secondWire, "response bytes must be identical on replay")
}

func TestAuthResponseCacheKeyIncludesSourcePort(t *testing.T) {
	svc, _ := authDedupTestService(t)
	secret := []byte("dedup-secret")

	first := newAuthResponseCache(svc, &captureResponseWriter{}, authDedupTestRequest(34000, secret))
	second := newAuthResponseCache(svc, &captureResponseWriter{}, authDedupTestRequest(34001, secret))
	require.False(t, first.ClaimOrReplay())
	require.False(t, second.ClaimOrReplay(), "different source ports must not share a response cache entry")
}

func TestAuthResponseCacheEchoesProxyStateAndResigns(t *testing.T) {
	svc, _ := authDedupTestService(t)
	secret := []byte("dedup-secret")
	req := authDedupTestRequest(34002, secret)

	writer := &captureResponseWriter{}
	cache := newAuthResponseCache(svc, writer, req)
	require.False(t, cache.ClaimOrReplay())

	resp := req.Response(radius.CodeAccessAccept)
	_ = rfc2865.ProxyState_Add(resp, []byte("upstream-added"))
	require.NoError(t, cache.Write(resp))

	values, err := rfc2865.ProxyState_Gets(writer.last)
	require.NoError(t, err)
	require.Len(t, values, 2, "upstream-added Proxy-State must be stripped before echoing the request values")
	assert.Equal(t, []byte("ps-one"), values[0])
	assert.Equal(t, []byte("ps-two"), values[1])
	assert.Equal(t, msgAuthValid, verifyResponseMessageAuthenticator(writer.last, req.Authenticator, secret),
		"Proxy-State must be appended before Message-Authenticator is recomputed")
}
