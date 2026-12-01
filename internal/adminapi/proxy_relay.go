package adminapi

// Upstream relay intent creation for operator-triggered session termination.
// The task is committed before the local NAS Disconnect is sent so a process
// crash cannot lose the upstream termination intent.

import (
	"fmt"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/radiusd"
	"github.com/talkincode/toughradius/v9/internal/radiusd/proxy"
)

const upstreamRelayTimeout = 5 * time.Second

// enqueueDisconnectUpstream resolves the session's proxy route and durably
// records the matching upstream action. It runs synchronously in the admin
// request path; the outbox worker owns all network delivery.
func enqueueDisconnectUpstream(c echo.Context, session *domain.RadiusOnline) error {
	if session == nil || session.Username == "" || session.AcctSessionId == "" {
		return nil
	}
	appCtx := GetAppContext(c)
	if appCtx == nil || !appCtx.Config().Radiusd.ProxyEnabled {
		return nil
	}

	proxySvc := proxy.NewService(appCtx, upstreamRelayTimeout, 2)
	route := proxySvc.MatchRoute(session.Username)
	if route == nil {
		return nil
	}
	pool := proxySvc.UpstreamsFor(route)
	if len(pool) == 0 {
		return nil
	}
	up := pool[0]

	_, localPart := proxy.SplitUsername(session.Username)
	upstreamUsername := route.UserPrefix + localPart + route.UserSuffix
	if upstreamUsername == "" {
		upstreamUsername = session.Username
	}

	switch proxy.NormalizeDisconnectMode(up.DisconnectMode) {
	case domain.UpstreamDisconnectRADIUS:
		task := radiusd.NewUpstreamStopTaskFromOnline(up, upstreamUsername, session)
		if err := radiusd.NewUpstreamStopTaskManager(appCtx.DB()).Enqueue(c.Request().Context(), task); err != nil {
			return fmt.Errorf("persist upstream Accounting-Stop intent: %w", err)
		}
	default:
		task := radiusd.NewUpstreamDMTaskFromOnline(up, upstreamUsername, session)
		if err := radiusd.NewUpstreamDMTaskManager(appCtx.DB()).Enqueue(c.Request().Context(), task); err != nil {
			return fmt.Errorf("persist upstream Disconnect intent: %w", err)
		}
	}
	return nil
}
