package adminapi

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	appconfig "github.com/talkincode/toughradius/v9/config"
	"github.com/talkincode/toughradius/v9/internal/app"
	"github.com/talkincode/toughradius/v9/internal/billing"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portalweb"
	"github.com/talkincode/toughradius/v9/internal/subscriberauth"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
)

// Self-Service Portal handlers own browser-facing subscriber self-service APIs only.
// Login and password changes cross the dedicated user-system API boundary.
// These handlers must never be called by Auth Portal or invoke Portal V2 / NAS operations.

const selfServiceRateLimitNamespace = "self-service"

var (
	selfServiceManager *portalweb.Manager
	selfServiceLimiter = portalweb.NewRateLimiter(60, time.Minute)
)

var errSelfServiceManagerUnavailable = errors.New("Self-Service Portal 签名密钥未配置或仍为开发占位值")

func initSelfServicePortal(appCtx app.AppContext) {
	cfg := appCtx.Config()
	secret := strings.TrimSpace(cfg.Web.Secret)
	if secret == "" || secret == appconfig.DefaultWebSecret {
		selfServiceManager = nil
		return
	}
	selfServiceManager = portalweb.NewManager(secret, time.Duration(cfg.Web.SessionHours)*time.Hour)
}

func selfService() *portalweb.Manager {
	return selfServiceManager
}

func selfServiceClientIP(c echo.Context) (string, error) {
	cfg := GetAppContext(c).Config()
	return portalweb.ResolveClientIP(
		c.Request().RemoteAddr,
		strings.Join(c.Request().Header.Values("X-Forwarded-For"), ","),
		cfg.Web.TrustedProxies,
	)
}

func selfServiceAllow(c echo.Context, action string) bool {
	ip, err := selfServiceClientIP(c)
	if err != nil {
		ip, _ = portalweb.RemoteIP(c.Request().RemoteAddr)
	}
	if ip == "" {
		ip = "unresolved:" + c.Request().RemoteAddr
	}
	return selfServiceLimiter.Allow(selfServiceRateLimitNamespace + ":" + ip + ":" + action)
}

func selfServiceRateLimited(c echo.Context) error {
	return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试", nil)
}

func selfServiceAudit(c echo.Context, username, action, description string) {
	db := GetDB(c)
	if db == nil {
		return
	}
	operatorIP, peerErr := portalweb.RemoteIP(c.Request().RemoteAddr)
	if peerErr != nil {
		operatorIP = "unresolved"
	}
	if clientIP, err := selfServiceClientIP(c); err == nil {
		operatorIP = clientIP
	}
	_ = db.Create(&domain.SysOprLog{
		ID: common.UUIDint64(), OprName: "self_service:" + username, OprIp: operatorIP,
		OptAction: action, OptDesc: description, OptTime: time.Now().UTC(),
	}).Error
}

func selfServiceAuthAPIClient(c echo.Context) (*subscriberauth.APIClient, error) {
	cfg := GetAppContext(c).Config().Web
	host := strings.TrimSpace(cfg.Host)
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		if ip.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
	}
	if cfg.Port <= 0 {
		return nil, errors.New("Self-Service Portal user authentication API port is unavailable")
	}
	baseURL := "http://" + net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	return subscriberauth.NewAPIClient(baseURL, cfg.PortalServiceSecret)
}

// SelfServiceLogin verifies credentials through the user-system API before issuing a Self-Service session.
func SelfServiceLogin(c echo.Context) error {
	if !selfServiceAllow(c, "login") {
		return selfServiceRateLimited(c)
	}
	if selfService() == nil {
		return fail(c, http.StatusServiceUnavailable, "SELF_SERVICE_UNAVAILABLE", errSelfServiceManagerUnavailable.Error(), nil)
	}
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, 8192)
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
	username := strings.TrimSpace(payload.Username)
	client, err := selfServiceAuthAPIClient(c)
	if err != nil {
		return fail(c, http.StatusServiceUnavailable, "SUBSCRIBER_AUTH_UNAVAILABLE", "用户认证服务暂不可用，请稍后重试", nil)
	}
	identity, err := client.VerifyPassword(c.Request().Context(), username, payload.Password)
	if errors.Is(err, subscriberauth.ErrInvalidCredentials) {
		selfServiceAudit(c, username, "self_service:login", "status=rejected")
		return fail(c, http.StatusUnauthorized, "LOGIN_FAILED", "用户名或密码不正确，或账号不可用", nil)
	}
	if errors.Is(err, subscriberauth.ErrRateLimited) {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "登录请求过于频繁，请稍后重试", nil)
	}
	if err != nil {
		return fail(c, http.StatusServiceUnavailable, "SUBSCRIBER_AUTH_UNAVAILABLE", "用户认证服务暂不可用，请稍后重试", nil)
	}

	token, err := selfService().IssueIdentitySession(identity.UserID, identity.Username)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "TOKEN_ERROR", "无法建立 Web 登录会话", nil)
	}
	selfServiceAudit(c, identity.Username, "self_service:login", "status=success")
	account := selfServiceAccountSummary(c, identity.Username)
	return ok(c, map[string]interface{}{
		"authenticated": true, "token": token,
		"expires_in": int(selfService().SessionTTL().Seconds()),
		"profile": account["profile"], "account": account,
	})
}

func requireSelfServiceSession(c echo.Context) (*portalweb.Session, string, error) {
	if selfService() == nil { return nil, "", errSelfServiceManagerUnavailable }
	header := c.Request().Header.Get(echo.HeaderAuthorization)
	if !strings.HasPrefix(header, "Bearer ") { return nil, "", errors.New("缺少 Self-Service Portal 会话令牌") }
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	session, err := selfService().VerifySession(token)
	if err != nil { return nil, "", err }
	var subscriber domain.RadiusUser
	query := GetDB(c).Select("id", "username", "status")
	if session.UserID > 0 {
		query = query.Where("id = ?", session.UserID)
	} else {
		// Accept already-issued username-only tokens during the rolling migration window.
		query = query.Where("username = ?", session.Username)
	}
	if err := query.First(&subscriber).Error; err != nil || subscriber.Status != "enabled" {
		return nil, "", errors.New("订户账号不可用")
	}
	// Resolve the current canonical username and stable ID from the user-system record.
	session.UserID = subscriber.ID
	session.Username = subscriber.Username
	return session, token, nil
}

func selfServiceSessionError(c echo.Context, err error) error {
	if errors.Is(err, errSelfServiceManagerUnavailable) {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_WEB_UNAVAILABLE", err.Error(), nil)
	}
	return fail(c, http.StatusUnauthorized, "PORTAL_SESSION_REQUIRED", err.Error(), nil)
}

func selfServiceAccountSummary(c echo.Context, username string) map[string]interface{} {
	var profile map[string]interface{}
	var user domain.RadiusUser
	if err := GetDB(c).Select("username", "realname", "email", "mobile", "status", "expire_time").
		Where("username = ?", username).First(&user).Error; err == nil {
		profile = map[string]interface{}{
			"username": user.Username, "realname": user.Realname, "email": user.Email,
			"mobile": user.Mobile, "status": user.Status, "expire_time": user.ExpireTime,
		}
	}
	account, err := billingEngine(c).GetAccount(c.Request().Context(), username)
	if errors.Is(err, billing.ErrNotFound) || account == nil {
		return map[string]interface{}{
			"status": "unbound", "cash_fen": "0", "time_seconds": "0",
			"gift_time_seconds": "0", "bytes_quota": "0", "gift_bytes": "0",
			"profile": profile,
		}
	}
	if err != nil {
		return map[string]interface{}{"status": "error"}
	}
	return map[string]interface{}{
		"status": account.Status, "cash_fen": account.CashFen,
		"time_seconds": account.TimeSeconds, "gift_time_seconds": account.GiftTimeSeconds,
		"bytes_quota": account.BytesQuota, "gift_bytes": account.GiftBytes,
		"expire_at": account.ExpireAt, "profile": profile,
	}
}

// SelfServiceSession restores the current browser's Web login and self-service context.
func SelfServiceSession(c echo.Context) error {
	if !selfServiceAllow(c, "session") { return selfServiceRateLimited(c) }
	session, _, err := requireSelfServiceSession(c)
	if err != nil { return selfServiceSessionError(c, err) }
	account := selfServiceAccountSummary(c, session.Username)
	return ok(c, map[string]interface{}{"authenticated": true, "profile": account["profile"], "account": account})
}

// SelfServiceLogout revokes only the current browser's Web session.
func SelfServiceLogout(c echo.Context) error {
	if !selfServiceAllow(c, "logout") { return selfServiceRateLimited(c) }
	session, token, err := requireSelfServiceSession(c)
	if err != nil { return selfServiceSessionError(c, err) }
	selfService().Revoke(token)
	selfServiceAudit(c, session.Username, "self_service:logout", "status=success")
	return ok(c, map[string]interface{}{"success": true, "message": "已退出用户自助服务"})
}

// SelfServiceAccount returns only the calling subscriber's billing account.
func SelfServiceAccount(c echo.Context) error {
	if !selfServiceAllow(c, "account") {
		return selfServiceRateLimited(c)
	}
	session, _, err := requireSelfServiceSession(c)
	if err != nil {
		return selfServiceSessionError(c, err)
	}
	return ok(c, selfServiceAccountSummary(c, session.Username))
}

// SelfServiceUsage returns recent asset flows and bills for the calling account
// only. Account IDs are resolved from the bearer token, never from the request.
func SelfServiceUsage(c echo.Context) error {
	if !selfServiceAllow(c, "usage") {
		return selfServiceRateLimited(c)
	}
	session, _, err := requireSelfServiceSession(c)
	if err != nil {
		return selfServiceSessionError(c, err)
	}
	var account domain.BillingAccount
	if err := GetDB(c).Where("username = ?", session.Username).First(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ok(c, map[string]interface{}{
				"flows": []interface{}{}, "charges": []interface{}{}, "orders": []interface{}{},
				"payments": []interface{}{}, "sessions": []interface{}{}, "accounting": []interface{}{},
				"account": selfServiceAccountSummary(c, session.Username),
			})
		}
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询账户失败", nil)
	}
	var flows []domain.BillingAssetFlow
	if err := GetDB(c).Where("account_id = ?", account.ID).Order("id DESC").Limit(20).Find(&flows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询流水失败", nil)
	}
	var charges []domain.BillingCharge
	if err := GetDB(c).Where("account_id = ?", account.ID).Order("id DESC").Limit(20).Find(&charges).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询账单失败", nil)
	}
	var orders []domain.BillingOrder
	if err := GetDB(c).Where("account_id = ?", account.ID).Order("created_at DESC").Limit(20).Find(&orders).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询订单失败", nil)
	}
	var payments []domain.BillingPayment
	if err := GetDB(c).Model(&domain.BillingPayment{}).
		Select("payment_no", "order_no", "channel", "amount_fen", "sign_verified", "status", "notified_at", "created_at").
		Where("order_no IN (?)", GetDB(c).Model(&domain.BillingOrder{}).Select("order_no").Where("account_id = ?", account.ID)).
		Order("created_at DESC").Limit(20).Find(&payments).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询支付记录失败", nil)
	}
	var sessions []domain.RadiusOnline
	if err := GetDB(c).Model(&domain.RadiusOnline{}).
		Select("id", "username", "nas_id", "nas_addr", "framed_ipaddr", "mac_addr", "acct_session_id", "acct_session_time", "acct_input_total", "acct_output_total", "acct_start_time", "last_update").
		Where("username = ?", session.Username).Order("acct_start_time DESC").Limit(20).Find(&sessions).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询在线会话失败", nil)
	}
	var accounting []domain.RadiusAccounting
	if err := GetDB(c).Model(&domain.RadiusAccounting{}).
		Select("id", "username", "acct_session_id", "nas_id", "nas_addr", "framed_ipaddr", "mac_addr", "acct_session_time", "acct_input_total", "acct_output_total", "acct_start_time", "acct_stop_time", "last_update").
		Where("username = ?", session.Username).Order("acct_stop_time DESC").Limit(20).Find(&accounting).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询上网记录失败", nil)
	}
	return ok(c, map[string]interface{}{
		"flows": flows, "charges": charges, "orders": orders, "payments": payments,
		"sessions": sessions, "accounting": accounting,
		"account": selfServiceAccountSummary(c, session.Username),
	})
}

// SelfServicePlans lists only enabled plans; pricing rules are not exposed.
func SelfServicePlans(c echo.Context) error {
	if !selfServiceAllow(c, "plans") {
		return selfServiceRateLimited(c)
	}
	if _, _, err := requireSelfServiceSession(c); err != nil {
		return selfServiceSessionError(c, err)
	}
	var plans []domain.BillingPlan
	if err := GetDB(c).Where("status = ?", "enabled").Order("id DESC").Limit(50).Find(&plans).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询套餐失败", nil)
	}
	return ok(c, map[string]interface{}{"plans": plans})
}

// SelfServiceOrder creates a pending recharge order using the plan's own price.
// The client cannot choose an account or an arbitrary amount.
func SelfServiceOrder(c echo.Context) error {
	if !selfServiceAllow(c, "order") {
		return selfServiceRateLimited(c)
	}
	session, _, err := requireSelfServiceSession(c)
	if err != nil {
		return selfServiceSessionError(c, err)
	}
	cfg := GetAppContext(c).Config()
	if !cfg.Payment.Enabled || cfg.Payment.DefaultChannel == "" {
		return fail(c, http.StatusServiceUnavailable, "PAYMENT_DISABLED", "支付渠道尚未配置，无法下单", nil)
	}
	var payload struct {
		PlanID string `json:"plan_id" validate:"required"`
	}
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	planID, err := strconv.ParseInt(payload.PlanID, 10, 64)
	if err != nil || planID <= 0 {
		return fail(c, http.StatusBadRequest, "INVALID_PLAN", "套餐编号无效", nil)
	}
	var plan domain.BillingPlan
	if err := GetDB(c).Where("id = ? AND status = ?", planID, "enabled").First(&plan).Error; err != nil {
		return fail(c, http.StatusNotFound, "PLAN_NOT_FOUND", "套餐不存在或已下架", nil)
	}
	account, err := billingEngine(c).GetAccount(c.Request().Context(), session.Username)
	if err != nil {
		return fail(c, http.StatusNotFound, "ACCOUNT_NOT_FOUND", "账务账户不存在", nil)
	}
	if plan.PriceFen <= 0 {
		return fail(c, http.StatusBadRequest, "INVALID_PLAN", "套餐未配置价格", nil)
	}
	key := c.Request().Header.Get("Idempotency-Key")
	if key == "" {
		return fail(c, http.StatusBadRequest, "IDEMPOTENCY_REQUIRED", "缺少 Idempotency-Key", nil)
	}
	order, err := billingEngine(c).CreateOrder(c.Request().Context(), account.ID, plan.ID,
		plan.PriceFen, cfg.Payment.DefaultChannel, key)
	if err != nil {
		return fail(c, http.StatusBadRequest, "ORDER_FAILED", "订单创建失败："+err.Error(), nil)
	}
	selfServiceAudit(c, session.Username, "self_service:order", "order="+order.OrderNo+" plan="+strconv.FormatInt(plan.ID, 10))
	return ok(c, map[string]interface{}{"order_no": order.OrderNo, "status": order.Status, "amount_fen": order.AmountFen})
}

// SelfServiceCard redeems a prepaid card into the calling subscriber's account.
func SelfServiceCard(c echo.Context) error {
	if !selfServiceAllow(c, "card") {
		return selfServiceRateLimited(c)
	}
	session, _, err := requireSelfServiceSession(c)
	if err != nil {
		return selfServiceSessionError(c, err)
	}
	if !GetAppContext(c).Config().Payment.Enabled {
		return fail(c, http.StatusServiceUnavailable, "PAYMENT_DISABLED", "充值卡功能未启用", nil)
	}
	var payload struct {
		CardNo string `json:"card_no" validate:"required,max=100"`
		Code   string `json:"code" validate:"required,max=200"`
	}
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	var account domain.BillingAccount
	if err := GetDB(c).Where("username = ?", session.Username).First(&account).Error; err != nil {
		return fail(c, http.StatusNotFound, "ACCOUNT_NOT_FOUND", "账务账户不存在", nil)
	}
	if err := billingEngine(c).RedeemCard(c.Request().Context(), payload.CardNo, payload.Code, account.ID); err != nil {
		return fail(c, http.StatusBadRequest, "CARD_REDEEM_FAILED", "充值失败："+err.Error(), nil)
	}
	selfServiceAudit(c, session.Username, "self_service:card", "status=success")
	return ok(c, map[string]interface{}{"message": "充值成功"})
}

// SelfServicePassword delegates credential mutation to the trusted user-system API.
func SelfServicePassword(c echo.Context) error {
	if !selfServiceAllow(c, "password") { return selfServiceRateLimited(c) }
	session, token, err := requireSelfServiceSession(c)
	if err != nil { return selfServiceSessionError(c, err) }
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, 8192)
	var payload struct {
		CurrentPassword string `json:"current_password" validate:"required,min=1,max=128"`
		NewPassword string `json:"new_password" validate:"required,min=6,max=128"`
	}
	if err := c.Bind(&payload); err != nil { return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil) }
	if err := c.Validate(&payload); err != nil { return handleValidationError(c, err) }
	client, err := selfServiceAuthAPIClient(c)
	if err != nil { return fail(c, http.StatusServiceUnavailable, "SUBSCRIBER_AUTH_UNAVAILABLE", "用户认证服务暂不可用，请稍后重试", nil) }
	err = client.ChangePassword(c.Request().Context(), session.UserID, payload.CurrentPassword, payload.NewPassword)
	switch {
	case errors.Is(err, subscriberauth.ErrPasswordMismatch):
		selfServiceAudit(c, session.Username, "self_service:password", "status=rejected reason=current_password_mismatch")
		return fail(c, http.StatusForbidden, "PASSWORD_MISMATCH", "当前密码不正确", nil)
	case errors.Is(err, subscriberauth.ErrPasswordUnchanged):
		return fail(c, http.StatusBadRequest, "PASSWORD_UNCHANGED", "新密码不能与当前密码相同", nil)
	case errors.Is(err, subscriberauth.ErrConcurrentPasswordChange):
		return fail(c, http.StatusConflict, "PASSWORD_CHANGED", "密码状态已变化，请重新登录后重试", nil)
	case errors.Is(err, subscriberauth.ErrRateLimited):
		return selfServiceRateLimited(c)
	case err != nil:
		return fail(c, http.StatusServiceUnavailable, "SUBSCRIBER_AUTH_UNAVAILABLE", "用户认证服务暂不可用，请稍后重试", nil)
	}
	selfService().Revoke(token)
	selfService().RevokeUser(session.UserID)
	selfService().RevokeUsername(session.Username)
	selfServiceAudit(c, session.Username, "self_service:password", "status=changed")
	return ok(c, map[string]interface{}{"message": "密码已修改，请重新登录", "reauth_required": true})
}

// SelfServiceDevices returns only the current subscriber's registered MAC binding.
func SelfServiceDevices(c echo.Context) error {
	if !selfServiceAllow(c, "devices") { return selfServiceRateLimited(c) }
	session, _, err := requireSelfServiceSession(c)
	if err != nil { return selfServiceSessionError(c, err) }
	var user domain.RadiusUser
	if err := GetDB(c).Select("id", "mac_addr", "bind_mac", "status").Where("id = ?", session.UserID).First(&user).Error; err != nil {
		return fail(c, http.StatusNotFound, "USER_NOT_FOUND", "用户不存在", nil)
	}
	devices := []map[string]interface{}{}
	if strings.TrimSpace(user.MacAddr) != "" && user.BindMac > 0 {
		devices = append(devices, map[string]interface{}{"mac": user.MacAddr, "status": "bound"})
	}
	return ok(c, map[string]interface{}{"devices": devices})
}

// SelfServiceUnbindDevice clears only the calling subscriber's own MAC binding.
func SelfServiceUnbindDevice(c echo.Context) error {
	if !selfServiceAllow(c, "device-unbind") { return selfServiceRateLimited(c) }
	session, _, err := requireSelfServiceSession(c)
	if err != nil { return selfServiceSessionError(c, err) }
	result := GetDB(c).Model(&domain.RadiusUser{}).
		Where("id = ? AND status = ? AND mac_addr <> ? AND bind_mac > 0", session.UserID, "enabled", "").
		Updates(map[string]interface{}{"mac_addr": "", "bind_mac": 0, "updated_at": time.Now().UTC()})
	if result.Error != nil { return fail(c, http.StatusInternalServerError, "DEVICE_UNBIND_FAILED", "设备解绑失败", nil) }
	if result.RowsAffected == 0 { return fail(c, http.StatusConflict, "DEVICE_NOT_BOUND", "当前账户没有可解绑的设备", nil) }
	selfServiceAudit(c, session.Username, "self_service:device_unbind", "status=success")
	return ok(c, map[string]interface{}{"success": true, "message": "设备 MAC 绑定已解除"})
}

func registerSelfServiceRoutes() {
	webserver.ApiPOST("/self-service/login", SelfServiceLogin)
	webserver.ApiGET("/self-service/session", SelfServiceSession)
	webserver.ApiPOST("/self-service/logout", SelfServiceLogout)
	webserver.ApiGET("/self-service/account", SelfServiceAccount)
	webserver.ApiGET("/self-service/usage", SelfServiceUsage)
	webserver.ApiGET("/self-service/plans", SelfServicePlans)
	webserver.ApiPOST("/self-service/orders", SelfServiceOrder)
	webserver.ApiPOST("/self-service/card", SelfServiceCard)
	webserver.ApiPOST("/self-service/password", SelfServicePassword)
	webserver.ApiGET("/self-service/devices", SelfServiceDevices)
	webserver.ApiPOST("/self-service/devices/unbind", SelfServiceUnbindDevice)
}
