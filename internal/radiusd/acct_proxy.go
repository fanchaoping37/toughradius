package radiusd

import (
	"context"
	"fmt"
	"time"

	"github.com/talkincode/toughradius/v9/internal/app"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/radiusd/proxy"
	"go.uber.org/zap"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

// Acct proxy/replicate integration.
//
// After local Accounting validation, proxy-side intents are prepared before
// Accounting-Response: PANABIT RADIUS-mode Stop is persisted synchronously to
// the outbox; route forwarding and replication remain asynchronous side-channels.

// acctShouldForward reports whether the route wants this accounting packet
// forwarded upstream. On/Off packets have no username and are never forwarded.
func acctShouldForward(route *domain.RadiusRealmRoute) bool {
	if route == nil {
		return false
	}
	return route.AcctMode == domain.AcctModeForward || route.AcctMode == domain.AcctModeBoth || route.AcctMode == ""
}

// dispatchAcctProxy evaluates forwarding and replication for an accounting
// request. It performs only local outbox persistence synchronously; upstream
// network I/O remains in worker tasks or detached goroutines.
func (s *AcctService) dispatchAcctProxy(r *radius.Request, username string) {
	if s.Proxy == nil {
		return
	}

	// Replication: persist a separate task for every role=replicate target
	// before Accounting-Response is sent. This remains a side channel and does
	// not affect local accounting acceptance.
	if s.AppContext() != nil {
		manager := NewReplicateTaskManager(s.AppContext().DB())
		if _, err := manager.Enqueue(r.Context(), r.Packet, ReplicateRemoteAddr(r.RemoteAddr),
			s.Proxy.ReplicateTargets(), "", true); err != nil {
			zap.L().Error("enqueue RADIUS accounting replicate failed",
				zap.String("namespace", "proxy"),
				zap.String("username", username),
				zap.Error(err))
			app.IncRadiusMetric(app.MetricsRadiusProxyReplicateFail)
		}
	}

	if username == "" {
		return
	}
	route := s.Proxy.MatchRoute(username)
	if !acctShouldForward(route) {
		return
	}

	// Select the upstream once so the ordinary Accounting forwarding and
	// any session-termination follow-up use the same peer.
	pool := s.Proxy.UpstreamsFor(route)
	if len(pool) == 0 {
		return
	}
	up := s.Proxy.Select(route, pool)

	panabitStop := route.DialVendor == proxy.DialVendorPanabit &&
		rfc2866.AcctStatusType_Get(r.Packet) == rfc2866.AcctStatusType_Value_Stop
	radiusStop := panabitStop && proxy.NormalizeDisconnectMode(up.DisconnectMode) == domain.UpstreamDisconnectRADIUS
	if radiusStop {
		// Persist the final Stop intent before acknowledging the NAS.
		manager := NewUpstreamStopTaskManager(s.AppContext().DB())
		task := NewUpstreamStopTaskFromPacket(up, r.Packet)
		_, localPart := proxy.SplitUsername(username)
		task.Username = route.UserPrefix + localPart + route.UserSuffix
		if task.Username == "" {
			task.Username = username
		}
		if err := manager.Enqueue(r.Context(), task); err != nil {
			zap.L().Error("enqueue upstream accounting stop failed",
				zap.String("namespace", "proxy"), zap.String("upstream", up.Name),
				zap.String("username", username), zap.Error(err))
			app.IncRadiusMetric(app.MetricsRadiusProxyDynAuthRelayFail)
		}
	}

	if panabitStop && !radiusStop {
		// PANABIT DM mode is durable too: enqueue before Accounting-Response,
		// rather than launching a best-effort UDP goroutine after the ACK.
		_, localPart := proxy.SplitUsername(username)
		upstreamUsername := route.UserPrefix + localPart + route.UserSuffix
		if upstreamUsername == "" {
			upstreamUsername = username
		}
		task := NewUpstreamDMTaskFromPacket(up, r.Packet, upstreamUsername)
		manager := NewUpstreamDMTaskManager(s.AppContext().DB())
		if err := manager.Enqueue(r.Context(), task); err != nil {
			zap.L().Error("enqueue PANABIT upstream Disconnect failed",
				zap.String("namespace", "proxy"), zap.String("upstream", up.Name),
				zap.String("username", upstreamUsername), zap.Error(err))
			app.IncRadiusMetric(app.MetricsRadiusProxyDynAuthRelayFail)
		}
	}

	s.submitAcctTask(func() {
		ctx := context.Background()
		s.Proxy.ForwardAcctTo(ctx, r, route, up, username)
	}, username)
}

// acctProxyRouteRealm resolves the matched realm for logging.
func (s *AcctService) acctProxyRouteRealm(username string) string {
	if s.Proxy == nil || username == "" {
		return ""
	}
	if route := s.Proxy.MatchRoute(username); route != nil {
		return route.Realm
	}
	return ""
}
