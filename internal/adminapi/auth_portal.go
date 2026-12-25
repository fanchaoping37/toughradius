package adminapi

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portal"
	"github.com/talkincode/toughradius/v9/internal/portalweb"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"gorm.io/gorm"
)

const authPortalRateLimitNamespace = "auth-portal"

var authPortalLoginLimiter = portalweb.NewRateLimiter(10, time.Minute)
var authPortalReadLimiter = portalweb.NewRateLimiter(60, time.Minute)

func registerAuthPortalRoutes() {
	webserver.ApiPOST("/auth-portal/:index/login", authPortalLogin)
	webserver.ApiGET("/auth-portal/:index/session", authPortalStatus)
	webserver.ApiGET("/auth-portal/:index/status", authPortalStatus)
	webserver.ApiPOST("/auth-portal/:index/logout", authPortalLogout)
}

func authPortalClientIP(c echo.Context) (string, error) {
	cfg := GetAppContext(c).Config()
	return portalweb.ResolveClientIP(
		c.Request().RemoteAddr,
		strings.Join(c.Request().Header.Values("X-Forwarded-For"), ","),
		cfg.Web.TrustedProxies,
	)
}

func resolveAuthPortalTarget(c echo.Context) (domain.PortalNas, string, error) {
	index := strings.TrimSpace(c.Param("index"))
	if index == "" || len(index) > 64 {
		return domain.PortalNas{}, "", errors.New("invalid portal path index")
	}

	var mapping domain.PortalNasIndex
	if err := GetDB(c).Where("\"index\" = ? AND status = ?", index, "enabled").First(&mapping).Error; err != nil {
		return domain.PortalNas{}, "", err
	}

	var nas domain.PortalNas
	if err := GetDB(c).Where("id = ? AND status = ?", mapping.NASID, "enabled").First(&nas).Error; err != nil {
		return domain.PortalNas{}, "", err
	}
	ip := net.ParseIP(nas.Addr)
	if ip == nil || ip.To4() == nil {
		return domain.PortalNas{}, "", errors.New("mapped Portal NAS address must be IPv4")
	}
	return nas, ip.To4().String(), nil
}

func authPortalUserIP(c echo.Context) (string, error) {
	ip, err := authPortalClientIP(c)
	if err != nil {
		return "", err
	}
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() == nil {
		return "", errors.New("Auth Portal currently requires a trusted IPv4 terminal address")
	}
	return parsed.To4().String(), nil
}

func authPortalNasAddress(nas domain.PortalNas, nasIP string) string {
	port := nas.Port
	if port <= 0 {
		port = 2000
	}
	return net.JoinHostPort(nasIP, strconv.Itoa(port))
}

func authPortalLogin(c echo.Context) error {
	clientIP, err := authPortalClientIP(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "CLIENT_IP_UNAVAILABLE", "无法从可信连接信息确定终端 IP", nil)
	}
	if !authPortalLoginLimiter.Allow(authPortalRateLimitNamespace + ":login:" + clientIP) {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "登录请求过于频繁，请稍后重试", nil)
	}

	svc := portal.GetActiveService()
	if svc == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 协议服务未启用", nil)
	}
	nas, nasIP, err := resolveAuthPortalTarget(c)
	if err != nil {
		return fail(c, http.StatusNotFound, "PORTAL_INDEX_NOT_FOUND", "认证入口不存在或未启用", nil)
	}
	userIP, err := authPortalUserIP(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "CLIENT_IP_UNAVAILABLE", "无法从可信连接信息确定终端 IPv4 地址", nil)
	}

	var payload struct {
		Username string `json:"username" validate:"required,min=1,max=128"`
		Password string `json:"password" validate:"required,min=1,max=128"`
	}
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}

	nasAddr := authPortalNasAddress(nas, nasIP)
	username := strings.TrimSpace(payload.Username)
	challenge, err := svc.Challenge(portal.ChallengeRequest{
		NASAddr: nasAddr,
		Username: username,
		UserIP: userIP,
	})
	if err != nil {
		if errors.Is(err, portal.ErrRequestTimeout) {
			return c.JSON(http.StatusAccepted, map[string]interface{}{"data": map[string]interface{}{
				"state": "unknown",
				"message": "NAS 暂无响应，认证结果未知，请刷新状态，不要重复提交",
			}})
		}
		if errors.Is(err, portal.ErrNASRejected) {
			return fail(c, http.StatusUnauthorized, "PORTAL_REJECTED", "NAS 未接受本次认证交互", nil)
		}
		return fail(c, http.StatusBadGateway, "PORTAL_CHALLENGE_FAILED", "Portal Challenge 交互失败", nil)
	}

	result, err := svc.Authenticate(portal.AuthRequest{
		NASAddr: nasAddr,
		Username: username,
		Password: payload.Password,
		UserIP: userIP,
		AuthMode: "chap",
		Ticket: challenge.Ticket,
	})
	if err != nil {
		if errors.Is(err, portal.ErrRequestTimeout) {
			return c.JSON(http.StatusAccepted, map[string]interface{}{"data": map[string]interface{}{
				"state": "unknown",
				"message": "NAS 暂无响应，认证结果未知，请刷新状态，不要重复提交",
			}})
		}
		return fail(c, http.StatusBadGateway, "PORTAL_AUTH_FAILED", "Portal Auth 交互失败", nil)
	}
	if !result.Authenticated {
		return ok(c, map[string]interface{}{
			"state": "rejected",
			"message": result.Message,
			"portal_err_code": result.ErrCode,
		})
	}
	return ok(c, map[string]interface{}{
		"state": "portal_accepted",
		"message": "NAS 已接受 Portal 认证交互，正在等待 RADIUS Accounting 在线事实确认",
		"portal_err_code": result.ErrCode,
	})
}

func authPortalAccountingState(c echo.Context, nasIP, userIP string, session *portal.Session) (string, string, error) {
	db := GetDB(c)
	var online domain.RadiusOnline
	err := db.Where("framed_ipaddr = ? AND (nas_addr = ? OR nas_paddr = ?)", userIP, nasIP, nasIP).
		Order("acct_start_time DESC").First(&online).Error
	if err == nil {
		if online.AcctSessionId != "" {
			var stoppedOnline domain.RadiusAccounting
			stopErr := db.Where("acct_session_id = ? AND acct_status_type = 2", online.AcctSessionId).
				First(&stoppedOnline).Error
			if stopErr == nil {
				if session != nil && session.UpdatedAt.After(stoppedOnline.AcctStopTime) {
					return "", "", nil
				}
				return "offline", "当前在线记录对应的 Accounting Stop 已确认离线", nil
			}
			if !errors.Is(stopErr, gorm.ErrRecordNotFound) {
				return "", "", stopErr
			}
		}
		return "online", "已根据 NAS Accounting 在线会话确认网络连接", nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", err
	}

	var stopped domain.RadiusAccounting
	err = db.Where("framed_ipaddr = ? AND (nas_addr = ? OR nas_paddr = ?) AND acct_status_type = 2",
		userIP, nasIP, nasIP).Order("acct_stop_time DESC").First(&stopped).Error
	if err == nil {
		if session != nil && session.UpdatedAt.After(stopped.AcctStopTime) {
			return "", "", nil
		}
		return "offline", "Accounting Stop 已确认网络离线", nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", err
	}
	return "", "", nil
}

func authPortalStatus(c echo.Context) error {
	clientIP, err := authPortalClientIP(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "CLIENT_IP_UNAVAILABLE", "无法从可信连接信息确定终端 IP", nil)
	}
	if !authPortalReadLimiter.Allow(authPortalRateLimitNamespace + ":status:" + clientIP) {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "状态查询过于频繁，请稍后重试", nil)
	}

	svc := portal.GetActiveService()
	if svc == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 协议服务未启用", nil)
	}
	nas, nasIP, err := resolveAuthPortalTarget(c)
	if err != nil {
		return fail(c, http.StatusNotFound, "PORTAL_INDEX_NOT_FOUND", "认证入口不存在或未启用", nil)
	}
	userIP, err := authPortalUserIP(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "CLIENT_IP_UNAVAILABLE", "无法从可信连接信息确定终端 IPv4 地址", nil)
	}

	session, found := svc.Server.SessionByNASIP(authPortalNasAddress(nas, nasIP), userIP)
	var activeSession *portal.Session
	if found {
		activeSession = session
	}
	state, message, accountingErr := authPortalAccountingState(c, nasIP, userIP, activeSession)
	if accountingErr != nil {
		return fail(c, http.StatusServiceUnavailable, "ACCOUNTING_UNAVAILABLE", "暂时无法查询网络 Accounting 状态", nil)
	}
	if state != "" {
		return ok(c, map[string]interface{}{"state": state, "message": message})
	}

	if found {
		if session.AuthCompleted &&
			(session.AuthErrCode == portal.ErrSuccess || session.AuthErrCode == portal.ErrLinkEstablished) {
			return ok(c, map[string]interface{}{
				"state": "portal_accepted",
				"message": "Portal 交互上下文仍有效，等待 Accounting 在线事实确认",
				"username": session.Username,
			})
		}
		if session.AuthCompleted {
			return ok(c, map[string]interface{}{
				"state": "rejected",
				"message": "NAS 已明确拒绝本次 Portal 认证交互",
			})
		}
	}
	return ok(c, map[string]interface{}{
		"state": "unknown",
		"message": "当前没有可确认的 Accounting 在线或离线记录",
	})
}

func authPortalLogout(c echo.Context) error {
	clientIP, err := authPortalClientIP(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "CLIENT_IP_UNAVAILABLE", "无法从可信连接信息确定终端 IP", nil)
	}
	if !authPortalReadLimiter.Allow(authPortalRateLimitNamespace + ":logout:" + clientIP) {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "下线请求过于频繁，请稍后重试", nil)
	}

	svc := portal.GetActiveService()
	if svc == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 协议服务未启用", nil)
	}
	nas, nasIP, err := resolveAuthPortalTarget(c)
	if err != nil {
		return fail(c, http.StatusNotFound, "PORTAL_INDEX_NOT_FOUND", "认证入口不存在或未启用", nil)
	}
	userIP, err := authPortalUserIP(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "CLIENT_IP_UNAVAILABLE", "无法从可信连接信息确定终端 IPv4 地址", nil)
	}

	err = svc.Logout(portal.LogoutRequest{
		NASAddr: authPortalNasAddress(nas, nasIP),
		UserIP: userIP,
	})
	if err != nil {
		if errors.Is(err, portal.ErrRequestTimeout) {
			return c.JSON(http.StatusAccepted, map[string]interface{}{"data": map[string]interface{}{
				"state": "unknown",
				"message": "NAS 未响应，下线结果未知",
			}})
		}
		return fail(c, http.StatusBadGateway, "PORTAL_LOGOUT_FAILED", "Portal Logout 交互失败", nil)
	}
	return ok(c, map[string]interface{}{
		"state": "logout_pending",
		"message": "NAS 已确认 Portal Logout 请求，仍需等待 Accounting Stop 确认离线",
	})
}
