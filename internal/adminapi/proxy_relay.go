package adminapi

// Upstream relay for operator-triggered session termination.
//
// The protocol is configuration-driven (radius_upstream.disconnect_mode):
// "coa" sends an RFC 5176 Disconnect-Request to the upstream CoA port, while
// "radius" sends an RFC 2866 Accounting-Stop to the upstream accounting port.
// Both are durable upstream intents. The upstream shared secret is resolved
// by the background worker and is never used to operate the local NAS.

import (
	"context"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/radiusd"
	"github.com/talkincode/toughradius/v9/internal/radiusd/proxy"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"go.uber.org/zap"
)

const upstreamRelayTimeout = 5 * time.Second

// relayDisconnectUpstream sends a session termination to the upstream server
// when a kicked session belongs to a proxied realm (multi-level ISP scenario).
// The upstream username is reconstructed with the route's credential
// transformation so the upstream can match its own session.
//
// The relay runs synchronously in the caller's context but is invoked from a
// goroutine by DisconnectOnlineSession.
func relayDisconnectUpstream(c echo.Context, session *domain.RadiusOnline) {
	if session == nil || session.Username == "" || session.AcctSessionId == "" {
		return
	}
	appCtx := GetAppContext(c)
	if appCtx == nil || !appCtx.Config().Radiusd.ProxyEnabled {
		return // proxy subsystem disabled: nothing to relay
	}

	proxySvc := proxy.NewService(appCtx, upstreamRelayTimeout, 2)
	if vault, err := secretvault.New(appCtx.DB()); err == nil {
		proxySvc.SetSecretResolver(func(ctx context.Context, configured, expectedType string) (string, error) {
			return secretvault.ResolveConfigured(ctx, vault, configured, expectedType)
		})
	}
	route := proxySvc.MatchRoute(session.Username)
	if route == nil {
		return
	}
	pool := proxySvc.UpstreamsFor(route)
	if len(pool) == 0 {
		return
	}
	up := pool[0]

	_, localPart := proxy.SplitUsername(session.Username)
	upstreamUsername := route.UserPrefix + localPart + route.UserSuffix
	if upstreamUsername == "" {
		upstreamUsername = session.Username
	}

	switch proxy.NormalizeDisconnectMode(up.DisconnectMode) {
	case domain.UpstreamDisconnectRADIUS:
		relayUpstreamAcctStop(appCtx, up, upstreamUsername, session)
	default:
		relayUpstreamDM(appCtx, up, upstreamUsername, session)
	}
}

// relayUpstreamDM persists an RFC 5176 Disconnect-Request intent. Delivery
// occurs in the shared durable outbox worker; the task contains session
// selectors and an upstream reference, never a shared secret.
func relayUpstreamDM(appCtx interface{ DB() *gorm.DB }, up *domain.RadiusUpstream, upstreamUsername string, session *domain.RadiusOnline) {
	task := radiusd.NewUpstreamDMTaskFromOnline(up, upstreamUsername, session)
	manager := radiusd.NewUpstreamDMTaskManager(appCtx.DB())
	if err := manager.Enqueue(context.Background(), task); err != nil {
		zap.L().Error("enqueue upstream Disconnect relay failed",
			zap.String("namespace", "proxy"),
			zap.String("upstream", up.Name),
			zap.String("username", upstreamUsername),
			zap.String("acct_session_id", session.AcctSessionId),
			zap.Error(err),
		)
		return
	}
	zap.L().Info("upstream Disconnect relay queued",
		zap.String("namespace", "proxy"),
		zap.String("upstream", up.Name),
		zap.String("username", upstreamUsername),
		zap.String("mode", domain.UpstreamDisconnectCoA),
		zap.String("acct_session_id", session.AcctSessionId),
	)
}

// relayUpstreamAcctStop persists an RFC 2866 Accounting-Stop intent.
// Delivery is performed by the shared durable outbox worker, not inline with
// the admin request. Database uniqueness replaces the process-local dedup map.
func relayUpstreamAcctStop(appCtx interface{ DB() *gorm.DB }, up *domain.RadiusUpstream, upstreamUsername string, session *domain.RadiusOnline) {
	manager := radiusd.NewUpstreamStopTaskManager(appCtx.DB())
	task := radiusd.NewUpstreamStopTaskFromOnline(up, upstreamUsername, session)
	if err := manager.Enqueue(context.Background(), task); err != nil {
		zap.L().Error("enqueue upstream accounting stop relay failed",
			zap.String("namespace", "proxy"),
			zap.String("upstream", up.Name),
			zap.String("username", upstreamUsername),
			zap.String("acct_session_id", session.AcctSessionId),
			zap.Error(err),
		)
		return
	}
	zap.L().Info("upstream accounting stop queued",
		zap.String("namespace", "proxy"),
		zap.String("upstream", up.Name),
		zap.String("username", upstreamUsername),
		zap.String("mode", domain.UpstreamDisconnectRADIUS),
		zap.String("acct_session_id", session.AcctSessionId),
	)
}
