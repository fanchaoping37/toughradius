package adminapi

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/webserver"
)

// registerAuthPortalRoutes reserves the independent browser API namespace.
// Portal V2 orchestration is implemented in the next M19 milestone; until then,
// requests fail explicitly rather than simulating a NAS or RADIUS result.
func registerAuthPortalRoutes() {
	webserver.ApiPOST("/auth-portal/login", authPortalNotReady)
	webserver.ApiGET("/auth-portal/session", authPortalNotReady)
	webserver.ApiGET("/auth-portal/status", authPortalNotReady)
	webserver.ApiPOST("/auth-portal/logout", authPortalNotReady)
}

func authPortalNotReady(c echo.Context) error {
	return fail(
		c,
		http.StatusServiceUnavailable,
		"AUTH_PORTAL_NOT_READY",
		"上网认证 Portal 后端尚未接入 Portal V2 服务",
		nil,
	)
}
