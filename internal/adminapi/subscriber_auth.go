package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portalweb"
	"github.com/talkincode/toughradius/v9/internal/subscriberauth"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
)

const subscriberAuthVerifyPath = subscriberauth.VerifyPath

// Internal callers share the local listener IP; use separate service-wide and per-subscriber buckets.
var (
	subscriberAuthIPLimiter       = portalweb.NewRateLimiter(600, time.Minute)
	subscriberAuthUsernameLimiter = portalweb.NewRateLimiter(30, time.Minute)
)

type subscriberAuthVerifyRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// registerSubscriberAuthRoutes registers the private user-system authentication API.
func registerSubscriberAuthRoutes() {
	webserver.ApiPOST(subscriberauth.VerifyRoute, verifySubscriberCredentials)
}

// verifySubscriberCredentials authenticates a subscriber for trusted server-side callers.
// It returns only minimal identity metadata and never exposes credential material.
func verifySubscriberCredentials(c echo.Context) error {
	clientIP := subscriberAuthClientIP(c)
	if !subscriberAuthIPLimiter.Allow("ip:" + clientIP) {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试", nil)
	}

	secret := strings.TrimSpace(GetAppContext(c).Config().Web.PortalServiceSecret)
	if len([]byte(secret)) < 32 {
		return fail(c, http.StatusServiceUnavailable, "SUBSCRIBER_AUTH_API_DISABLED", "用户认证服务接口未配置", nil)
	}

	body, err := io.ReadAll(io.LimitReader(c.Request().Body, 8193))
	if err != nil || len(body) > 8192 {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	timestamp := c.Request().Header.Get("X-TR-Service-Timestamp")
	signature := c.Request().Header.Get("X-TR-Service-Signature")
	if err := subscriberauth.VerifyRequest(secret, http.MethodPost, subscriberAuthVerifyPath, timestamp, signature, body, time.Now()); err != nil {
		return fail(c, http.StatusUnauthorized, "SERVICE_AUTH_FAILED", "服务身份验证失败", nil)
	}

	var payload subscriberAuthVerifyRequest
	if err := json.Unmarshal(body, &payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	payload.Username = strings.TrimSpace(payload.Username)
	if payload.Username == "" || payload.Password == "" || len(payload.Username) > 128 || len(payload.Password) > 128 {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "账号或密码格式无效", nil)
	}
	if !subscriberAuthUsernameLimiter.Allow("username:" + strings.ToLower(payload.Username)) {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试", nil)
	}

	service, err := subscriberauth.New(GetDB(c))
	if err != nil {
		return fail(c, http.StatusServiceUnavailable, "SUBSCRIBER_AUTH_UNAVAILABLE", "用户认证服务暂不可用", nil)
	}
	identity, err := service.VerifyPassword(c.Request().Context(), payload.Username, payload.Password)
	if errors.Is(err, subscriberauth.ErrInvalidCredentials) {
		subscriberAuthAudit(c, payload.Username, "rejected")
		return fail(c, http.StatusUnauthorized, "LOGIN_FAILED", "用户名或密码不正确，或账号不可用", nil)
	}
	if err != nil {
		return fail(c, http.StatusServiceUnavailable, "SUBSCRIBER_AUTH_UNAVAILABLE", "用户认证服务暂不可用", nil)
	}

	subscriberAuthAudit(c, identity.Username, "success")
	return ok(c, map[string]interface{}{
		"authenticated": true,
		"subject": map[string]interface{}{
			"user_id":  strconv.FormatInt(identity.UserID, 10),
			"username": identity.Username,
			"status":   identity.Status,
		},
	})
}

// subscriberAuthAudit records only the outcome and request source; credentials are never logged.
func subscriberAuthAudit(c echo.Context, username, status string) {
	db := GetDB(c)
	if db == nil {
		return
	}
	clientIP := subscriberAuthClientIP(c)
	_ = db.Create(&domain.SysOprLog{
		ID: common.UUIDint64(), OprName: "subscriber_auth_api:" + username, OprIp: clientIP,
		OptAction: "subscriber_auth_api:verify", OptDesc: "status=" + status, OptTime: time.Now().UTC(),
	}).Error
}

func subscriberAuthClientIP(c echo.Context) string {
	clientIP, err := portalweb.ResolveClientIP(
		c.Request().RemoteAddr,
		strings.Join(c.Request().Header.Values("X-Forwarded-For"), ","),
		GetAppContext(c).Config().Web.TrustedProxies,
	)
	if err != nil {
		clientIP, _ = portalweb.RemoteIP(c.Request().RemoteAddr)
	}
	if clientIP == "" {
		return "unresolved"
	}
	return clientIP
}
