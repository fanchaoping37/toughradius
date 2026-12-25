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
	"github.com/talkincode/toughradius/v9/internal/credential"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portal"
	"github.com/talkincode/toughradius/v9/internal/portalweb"
	"github.com/talkincode/toughradius/v9/internal/radiusd"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
)

// The hosted Portal Web page is served by ToughRADIUS; the NAS only redirects
// the browser to /portal and executes the Portal V2 exchange with the NAS.
// Bootstrap is an unauthenticated, rate-limited status probe; Login requires a
// short-lived terminal binding token; Session and Logout require a signed token
// bound to one exact RADIUS Accounting online row. These routes are outside the
// management JWT group and never expose other sessions owned by the same account.

var (
	portalWebManager *portalweb.Manager
	portalWebLimiter = portalweb.NewRateLimiter(60, time.Minute)
)

var errPortalWebManagerUnavailable = errors.New("Portal Web 签名密钥未配置或仍为开发占位值")

func initPortalWeb(appCtx app.AppContext) {
	cfg := appCtx.Config()
	secret := strings.TrimSpace(cfg.Web.Secret)
	if secret == "" || secret == appconfig.DefaultWebSecret {
		portalWebManager = nil
		return
	}
	portalWebManager = portalweb.NewManager(secret, time.Duration(cfg.Portal.WebSessionHours)*time.Hour)
}

func portalWeb() *portalweb.Manager {
	return portalWebManager
}

func portalWebClientIP(c echo.Context) (string, error) {
	cfg := GetAppContext(c).Config()
	return portalweb.ResolveClientIPv4(
		c.Request().RemoteAddr,
		strings.Join(c.Request().Header.Values("X-Forwarded-For"), ","),
		cfg.Web.TrustedProxies,
	)
}

func portalWebAllow(c echo.Context, action string) bool {
	ip, err := portalWebClientIP(c)
	if err != nil {
		ip, _ = portalweb.RemoteIPv4(c.Request().RemoteAddr)
	}
	if ip == "" {
		ip = "unresolved:" + c.Request().RemoteAddr
	}
	return portalWebLimiter.Allow(ip + ":" + action)
}

func portalWebRateLimited(c echo.Context) error {
	return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试", nil)
}

func portalWebAudit(c echo.Context, username, action, description string) {
	db := GetDB(c)
	if db == nil {
		return
	}
	operatorIP := c.Request().RemoteAddr
	if clientIP, err := portalWebClientIP(c); err == nil {
		operatorIP = clientIP
	}
	_ = db.Create(&domain.SysOprLog{
		ID: common.UUIDint64(), OprName: "portal_web:" + username, OprIp: operatorIP,
		OptAction: action, OptDesc: description, OptTime: time.Now().UTC(),
	}).Error
}

var (
	errPortalWebNASAmbiguous = errors.New("无法唯一确定当前接入设备，请联系管理员检查 Portal 页面映射")
	errPortalWebNASNotFound  = errors.New("当前接入设备未登记或 Portal 页面映射不存在")
)

func portalNASHost(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// resolvePortalWebNAS resolves the target only from the registered Portal NAS
// allowlist and the configured login-path mapping. It never returns a device
// list to the browser and never asks the subscriber to select a NAS.
func resolvePortalWebNAS(c echo.Context, params *portalweb.RedirectParams) (string, error) {
	var items []domain.PortalNas
	if err := GetDB(c).Where("status = ?", "enabled").Order("id ASC").Find(&items).Error; err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", errPortalWebNASNotFound
	}

	if params.Pushed && params.NASAddr != "" {
		want := portalNASHost(params.NASAddr)
		for _, item := range items {
			if portalNASHost(item.Addr) == want {
				return item.Addr, nil
			}
		}
		return "", errPortalWebNASNotFound
	}

	profile := strings.TrimSpace(params.Profile)
	if profile == "" {
		profile = strings.TrimSpace(GetAppContext(c).Config().Portal.DefaultProfile)
	}
	if profile != "" {
		if !strings.HasPrefix(profile, "/") {
			profile = "/" + profile
		}
		var matched string
		count := 0
		for _, item := range items {
			configured := strings.TrimSpace(item.LoginPath)
			if configured != "" && !strings.HasPrefix(configured, "/") {
				configured = "/" + configured
			}
			if configured == profile {
				matched = item.Addr
				count++
			}
		}
		if count == 1 {
			return matched, nil
		}
		if count > 1 {
			return "", errPortalWebNASAmbiguous
		}
		return "", errPortalWebNASNotFound
	}

	if len(items) == 1 {
		return items[0].Addr, nil
	}
	return "", errPortalWebNASAmbiguous
}

// portalWebCurrentOnline returns at most two candidate sessions for the
// server-resolved terminal IP across all NAS devices. More than one candidate
// is deliberately ambiguous; selecting the newest row could expose or
// disconnect another terminal behind NAT/shared addressing.
func portalWebCurrentOnline(db *gorm.DB, userIP string) ([]domain.RadiusOnline, error) {
	var rows []domain.RadiusOnline
	err := db.Where("framed_ipaddr = ?", userIP).Order("id DESC").Limit(2).Find(&rows).Error
	return rows, err
}

func portalWebOnlineSessionView(row *domain.RadiusOnline) map[string]interface{} {
	view := map[string]interface{}{
		"username": row.Username,
		"terminal_ip": row.FramedIpaddr,
		"acct_start_time": row.AcctStartTime,
		"acct_session_time": row.AcctSessionTime,
		"acct_input_total": strconv.FormatInt(row.AcctInputTotal, 10),
		"acct_output_total": strconv.FormatInt(row.AcctOutputTotal, 10),
	}
	if mac := portal.NormalizeMACAddress(row.MacAddr); mac != "" {
		view["mac"] = mac
	}
	return view
}

// PortalWebBootstrap checks the current terminal's RADIUS Accounting state before
// deciding whether the browser may see the login form.
func PortalWebBootstrap(c echo.Context) error {
	if !portalWebAllow(c, "bootstrap") {
		return portalWebRateLimited(c)
	}
	if portalWeb() == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_WEB_UNAVAILABLE", errPortalWebManagerUnavailable.Error(), nil)
	}
	clientIP, err := portalWebClientIP(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "CLIENT_IDENTITY_UNRESOLVED", "无法可靠识别当前终端地址", nil)
	}
	params, err := portalweb.ParseRedirect(c.QueryParams(), net.JoinHostPort(clientIP, "0"), portalweb.ParseOptions{})
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REDIRECT", "登录入口参数无效", nil)
	}
	// The terminal IP always comes from the server-observed request source.
	// URL hints such as wlanuserip / uaddress are never authoritative.
	rows, err := portalWebCurrentOnline(GetDB(c), params.UserIP)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询当前终端在线状态失败", nil)
	}
	if len(rows) > 1 {
		return ok(c, map[string]interface{}{
			"state": "ambiguous",
			"message": "当前网络地址对应多个在线终端，无法安全确定当前会话",
		})
	}
	if len(rows) == 1 {
		row := &rows[0]
		token, err := portalWeb().IssueTerminalSession(
			row.Username, row.FramedIpaddr, row.NasAddr, row.MacAddr, row.ID, row.AcctSessionId,
		)
		if err != nil {
			return fail(c, http.StatusInternalServerError, "TOKEN_ERROR", "无法生成当前终端会话令牌", nil)
		}
		return ok(c, map[string]interface{}{
			"state": "online",
			"terminal_token": token,
			"expires_in": int(portalWeb().SessionTTL().Seconds()),
			"session": portalWebOnlineSessionView(row),
		})
	}

	nasAddr, err := resolvePortalWebNAS(c, params)
	if err != nil {
		if errors.Is(err, errPortalWebNASAmbiguous) {
			return fail(c, http.StatusConflict, "NAS_AMBIGUOUS", err.Error(), nil)
		}
		if errors.Is(err, errPortalWebNASNotFound) {
			return fail(c, http.StatusNotFound, "NAS_NOT_FOUND", err.Error(), nil)
		}
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "解析接入设备失败", nil)
	}
	if portal.GetActiveService() == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 登录服务暂不可用", nil)
	}
	bindingToken, err := portalWeb().IssueBinding(portalweb.Binding{
		UserIP: params.UserIP, NASAddr: nasAddr,
		Profile: params.Profile, Pushed: params.Pushed,
	})
	if err != nil {
		return fail(c, http.StatusInternalServerError, "TOKEN_ERROR", "无法生成终端登录绑定令牌", nil)
	}
	return ok(c, map[string]interface{}{
		"state": "offline",
		"binding_token": bindingToken,
		"expires_in": 600,
	})
}

// PortalWebLogin performs the fixed default Portal CHAP flow. An accepted
// Portal ACK is not treated as an online session; the browser must wait for
// the corresponding RADIUS Accounting row to appear.
func PortalWebLogin(c echo.Context) error {
	if !portalWebAllow(c, "login") {
		return portalWebRateLimited(c)
	}
	if portalWeb() == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_WEB_UNAVAILABLE", errPortalWebManagerUnavailable.Error(), nil)
	}
	svc := portal.GetActiveService()
	if svc == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 登录服务暂不可用", nil)
	}
	var payload struct {
		Username     string `json:"username" validate:"required,min=1,max=128"`
		Password     string `json:"password" validate:"required,min=1,max=128"`
		BindingToken string `json:"binding_token" validate:"required"`
	}
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	binding, err := portalWeb().VerifyBinding(payload.BindingToken)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BINDING", "终端登录绑定已失效，请刷新页面", nil)
	}
	clientIP, err := portalWebClientIP(c)
	if err != nil || clientIP != binding.UserIP {
		return fail(c, http.StatusForbidden, "CLIENT_IDENTITY_CHANGED", "当前终端地址已变化，请刷新页面", nil)
	}
	rows, err := portalWebCurrentOnline(GetDB(c), binding.UserIP)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "复查当前终端在线状态失败", nil)
	}
	if len(rows) > 1 {
		return fail(c, http.StatusConflict, "CURRENT_TERMINAL_AMBIGUOUS", "当前终端无法唯一识别，已停止登录", nil)
	}
	if len(rows) == 1 {
		return fail(c, http.StatusConflict, "ALREADY_ONLINE", "当前终端已经在线，请刷新页面查看状态", nil)
	}

	username := strings.TrimSpace(payload.Username)
	challenge, err := svc.Challenge(portal.ChallengeRequest{
		NASAddr: binding.NASAddr, Username: username, UserIP: binding.UserIP,
	})
	if err != nil {
		return fail(c, http.StatusBadGateway, "PORTAL_CHALLENGE_FAILED", "登录挑战请求失败，请稍后重试", nil)
	}
	result, err := svc.Authenticate(portal.AuthRequest{
		NASAddr: binding.NASAddr, Username: username, Password: payload.Password,
		UserIP: binding.UserIP, Ticket: challenge.Ticket,
	})
	if err != nil {
		return fail(c, http.StatusBadGateway, "PORTAL_AUTH_FAILED", "登录认证请求失败，请稍后重试", nil)
	}
	if !result.Authenticated {
		portalWebAudit(c, username, "portal_web:login", "status=rejected err_code="+strconv.Itoa(int(result.ErrCode)))
		return ok(c, map[string]interface{}{
			"authenticated": false, "state": "offline",
			"message": result.Message, "err_code": result.ErrCode,
		})
	}
	portalWebAudit(c, username, "portal_web:login", "status=portal_accepted nas="+binding.NASAddr+" ip="+binding.UserIP)
	return ok(c, map[string]interface{}{
		"authenticated": true,
		"state": "pending_accounting",
		"message": "认证请求已接受，正在等待网络上线确认",
	})
}

func requirePortalWebSession(c echo.Context) (*portalweb.Session, string, error) {
	if portalWeb() == nil {
		return nil, "", errPortalWebManagerUnavailable
	}
	header := c.Request().Header.Get(echo.HeaderAuthorization)
	if !strings.HasPrefix(header, "Bearer ") {
		return nil, "", errors.New("缺少自助服务会话令牌")
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	session, err := portalWeb().VerifySession(token)
	if err != nil {
		return nil, "", err
	}
	clientIP, err := portalWebClientIP(c)
	if err != nil || clientIP != session.UserIP {
		return nil, "", errors.New("会话与当前终端地址不匹配")
	}
	return session, token, nil
}

// requirePortalWebTerminalSession accepts only a token bound to one exact
// RadiusOnline row and the same server-observed terminal IP.
func requirePortalWebTerminalSession(c echo.Context) (*portalweb.Session, string, error) {
	session, token, err := requirePortalWebSession(c)
	if err != nil {
		return nil, "", err
	}
	if session.OnlineID <= 0 || session.AcctSessionID == "" {
		return nil, "", errors.New("终端会话令牌未绑定精确 Accounting 会话")
	}
	return session, token, nil
}

func portalSessionError(c echo.Context, err error) error {
	if errors.Is(err, errPortalWebManagerUnavailable) {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_WEB_UNAVAILABLE", err.Error(), nil)
	}
	return fail(c, http.StatusUnauthorized, "PORTAL_SESSION_REQUIRED", err.Error(), nil)
}

func portalAccountSummary(c echo.Context, username string) map[string]interface{} {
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

// PortalWebSession returns only the exact current terminal session bound to the
// signed terminal token. It never lists other sessions owned by the account.
func PortalWebSession(c echo.Context) error {
	if !portalWebAllow(c, "session") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebTerminalSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	rows, err := portalWebCurrentOnline(GetDB(c), session.UserIP)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询当前终端在线状态失败", nil)
	}
	if len(rows) > 1 {
		return ok(c, map[string]interface{}{"state": "ambiguous", "message": "当前终端无法唯一识别"})
	}
	if len(rows) == 0 {
		return ok(c, map[string]interface{}{"state": "offline"})
	}
	row := &rows[0]
	if row.ID != session.OnlineID || row.AcctSessionId != session.AcctSessionID ||
		row.Username != session.Username || portalNASHost(row.NasAddr) != portalNASHost(session.NASAddr) {
		return ok(c, map[string]interface{}{"state": "offline"})
	}
	return ok(c, map[string]interface{}{
		"state": "online",
		"session": portalWebOnlineSessionView(row),
	})
}

// PortalWebLogout sends a RADIUS Disconnect-Request for the exact current
// terminal Accounting session. The local online row remains until Accounting-Stop.
func PortalWebLogout(c echo.Context) error {
	if !portalWebAllow(c, "logout") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebTerminalSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	rows, err := portalWebCurrentOnline(GetDB(c), session.UserIP)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询当前终端在线状态失败", nil)
	}
	if len(rows) > 1 {
		return fail(c, http.StatusConflict, "CURRENT_TERMINAL_AMBIGUOUS", "当前终端无法唯一识别，拒绝下线操作", nil)
	}
	if len(rows) == 0 {
		return ok(c, map[string]interface{}{"state": "offline", "success": true, "message": "当前终端已离线"})
	}
	online := &rows[0]
	if online.ID != session.OnlineID || online.AcctSessionId != session.AcctSessionID ||
		online.Username != session.Username || portalNASHost(online.NasAddr) != portalNASHost(session.NASAddr) {
		return ok(c, map[string]interface{}{"state": "offline", "success": true, "message": "当前终端会话已变化"})
	}

	var nas domain.NetNas
	if err := GetDB(c).Where("ipaddr = ?", online.NasAddr).First(&nas).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fail(c, http.StatusUnprocessableEntity, "NAS_NOT_FOUND", "当前会话所属 NAS 未配置，无法下线", nil)
		}
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "读取 NAS 配置失败", nil)
	}
	target := radiusd.CoATargetFromNas(&nas)
	identity := radiusd.SessionIdentityFromOnline(online)
	task, taskErr := startCoATask(c, online.ID, identity, target, "disconnect", "", 0)
	if taskErr != nil {
		// Match the existing operator path: retain the exchange outcome even if
		// durable task creation fails, while logging the persistence gap.
		portalWebAudit(c, session.Username, "portal_web:logout", "status=task_persist_failed")
	}
	result, err := sessionCoAService().Disconnect(c.Request().Context(), target, identity)
	if taskErr == nil {
		if finishErr := finishCoATask(c, task, result, err); finishErr != nil {
			portalWebAudit(c, session.Username, "portal_web:logout", "status=task_finish_failed")
		}
	}
	if err != nil {
		return fail(c, http.StatusUnprocessableEntity, "COA_REQUEST_FAILED", "无法构造或发送 RADIUS Disconnect 请求", nil)
	}
	go relayDisconnectUpstream(c, online)
	logSessionAction(c, result)
	if err := persistSessionActionAudit(c, online.ID, identity, result); err != nil {
		return fail(c, http.StatusInternalServerError, "AUDIT_PERSIST_FAILED", "下线请求已发送，但审计记录写入失败", nil)
	}
	state := "disconnect_unconfirmed"
	errorCode := ""
	message := "NAS 尚未确认下线，请稍后刷新状态"
	if result.Success {
		state = "disconnect_ack"
		message = "NAS 已确认下线请求，正在等待 Accounting-Stop"
	} else {
		switch {
		case result.TimedOut:
			errorCode = "DISCONNECT_TIMEOUT"
		case result.Unknown:
			errorCode = "DISCONNECT_UNKNOWN"
		default:
			errorCode = "DISCONNECT_NAK"
		}
	}
	portalWebAudit(c, session.Username, "portal_web:logout", "state="+state+" acct_session_id="+session.AcctSessionID)
	return ok(c, map[string]interface{}{
		"state": state, "success": result.Success, "error_code": errorCode,
		"response_code": result.ResponseCode, "error_cause": result.ErrorCause,
		"attempts": result.Attempts, "timed_out": result.TimedOut,
		"unknown": result.Unknown, "message": message,
	})
}

// portalWebVerifiedSessionMAC cross-checks the terminal token's Accounting MAC
// against the NAS-reported RADIUS Accounting online row. Redirect URL MAC
// parameters alone are not treated as proof of the physical terminal identity.
func portalWebVerifiedSessionMAC(db *gorm.DB, session *portalweb.Session) (string, bool, error) {
	if db == nil || session == nil {
		return "", false, errors.New("当前会话信息不可用")
	}
	sessionMAC := portal.NormalizeMACAddress(session.MAC)
	if sessionMAC == "" {
		return "", false, nil
	}
	var online []domain.RadiusOnline
	err := db.Where("username = ? AND framed_ipaddr = ? AND nas_addr = ?",
		session.Username, session.UserIP, portalNASHost(session.NASAddr)).
		Order("id DESC").Limit(10).Find(&online).Error
	if err != nil {
		return "", false, err
	}
	for _, item := range online {
		reportedMAC := portal.NormalizeMACAddress(item.MacAddr)
		if reportedMAC != "" && reportedMAC == sessionMAC {
			return reportedMAC, true, nil
		}
	}
	return "", false, nil
}

// PortalWebDevice returns the authoritative MAC binding for the account in the
// signed subscriber session. The browser never supplies a username or target MAC.
func PortalWebDevice(c echo.Context) error {
	if !portalWebAllow(c, "device") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	var user domain.RadiusUser
	if err := GetDB(c).Where("username = ?", session.Username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fail(c, http.StatusNotFound, "USER_NOT_FOUND", "用户不存在", nil)
		}
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询设备绑定失败", nil)
	}
	boundMAC := portal.NormalizeMACAddress(user.MacAddr)
	sessionMAC := portal.NormalizeMACAddress(session.MAC)
	nasSessionMAC, sessionVerified, err := portalWebVerifiedSessionMAC(GetDB(c), session)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SESSION_LOOKUP_FAILED", "核验当前 NAS 会话 MAC 失败", nil)
	}
	isBound := user.BindMac > 0 && boundMAC != ""
	var registry []domain.PortalMacBinding
	if err := GetDB(c).Where("username = ?", session.Username).Order("updated_at DESC").Limit(100).Find(&registry).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DEVICE_LIST_FAILED", "查询设备列表失败", nil)
	}
	var onlineRows []domain.RadiusOnline
	if err := GetDB(c).Where("username = ?", session.Username).Order("id DESC").Limit(100).Find(&onlineRows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DEVICE_LIST_FAILED", "查询在线设备失败", nil)
	}
	type portalDeviceView struct {
		MAC string `json:"mac"`
		SSID string `json:"ssid"`
		UserIP string `json:"user_ip"`
		NASAddr string `json:"nas_addr"`
		Status string `json:"status"`
		Online bool `json:"online"`
		LastSeen time.Time `json:"last_seen"`
		Current bool `json:"current"`
		CanUnbind bool `json:"can_unbind"`
	}
	devicesByMAC := make(map[string]*portalDeviceView)
	for _, item := range registry {
		mac := portal.NormalizeMACAddress(item.MAC)
		if mac == "" { continue }
		dev := devicesByMAC[mac]
		if dev == nil {
			dev = &portalDeviceView{MAC: mac, SSID: item.SSID, UserIP: item.UserIP, NASAddr: item.NASAddr, Status: item.Status, LastSeen: item.UpdatedAt}
			devicesByMAC[mac] = dev
		}
		if item.UpdatedAt.After(dev.LastSeen) {
			dev.LastSeen, dev.SSID, dev.UserIP, dev.NASAddr, dev.Status = item.UpdatedAt, item.SSID, item.UserIP, item.NASAddr, item.Status
		}
	}
	for _, item := range onlineRows {
		mac := portal.NormalizeMACAddress(item.MacAddr)
		if mac == "" { continue }
		dev := devicesByMAC[mac]
		if dev == nil {
			dev = &portalDeviceView{MAC: mac, Status: "unknown"}
			devicesByMAC[mac] = dev
		}
		dev.Online = true
		dev.UserIP, dev.NASAddr = item.FramedIpaddr, item.NasAddr
		if item.LastUpdate.After(dev.LastSeen) { dev.LastSeen = item.LastUpdate }
	}
	if sessionMAC != "" && devicesByMAC[sessionMAC] == nil {
		devicesByMAC[sessionMAC] = &portalDeviceView{
			MAC: sessionMAC, Status: "current_session", UserIP: session.UserIP, NASAddr: session.NASAddr,
		}
	}
	devices := make([]portalDeviceView, 0, len(devicesByMAC))
	for _, dev := range devicesByMAC {
		dev.Current = sessionMAC != "" && dev.MAC == sessionMAC
		dev.CanUnbind = dev.Current && isBound && dev.MAC == boundMAC && sessionVerified
		devices = append(devices, *dev)
	}
	return ok(c, map[string]interface{}{
		"username": session.Username,
		"mac_addr": boundMAC,
		"current_session_mac": sessionMAC,
		"nas_session_mac": nasSessionMAC,
		"session_mac_verified": sessionVerified,
		"bound": isBound,
		"can_unbind": isBound && sessionMAC != "" && sessionMAC == boundMAC && sessionVerified,
		"devices": devices,
	})
}

// PortalWebUnbindDevice only clears the current session's own MAC binding.
// The account identity and candidate MAC both come from the signed bearer
// session; the database update is conditional to prevent stale-token races.
func PortalWebUnbindDevice(c echo.Context) error {
	if !portalWebAllow(c, "device_unbind") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	sessionMAC := portal.NormalizeMACAddress(session.MAC)
	if sessionMAC == "" {
		portalWebAudit(c, session.Username, "portal_web:device_unbind", "status=rejected reason=session_mac_missing")
		return fail(c, http.StatusForbidden, "SESSION_MAC_MISSING", "当前登录会话未携带有效设备 MAC，不能解绑", nil)
	}

	db := GetDB(c)
	now := time.Now().UTC()
	err = db.Transaction(func(tx *gorm.DB) error {
		var user domain.RadiusUser
		if err := tx.Where("username = ?", session.Username).First(&user).Error; err != nil {
			return err
		}
		boundMAC := portal.NormalizeMACAddress(user.MacAddr)
		if user.BindMac <= 0 || boundMAC == "" {
			return gorm.ErrRecordNotFound
		}
		if boundMAC != sessionMAC {
			return errors.New("当前会话 MAC 与账号实际绑定 MAC 不一致")
		}
		if _, verified, verifyErr := portalWebVerifiedSessionMAC(tx, session); verifyErr != nil {
			return verifyErr
		} else if !verified {
			return errors.New("NAS Accounting 尚未确认当前会话 MAC，拒绝解绑")
		}
		compactMAC := strings.ReplaceAll(sessionMAC, ":", "")
		result := tx.Model(&domain.RadiusUser{}).
			Where("id = ? AND username = ? AND bind_mac > ?", user.ID, session.Username, 0).
			Where("UPPER(REPLACE(REPLACE(REPLACE(TRIM(mac_addr), ':', ''), '-', ''), '.', '')) = ?", compactMAC).
			Updates(map[string]interface{}{"mac_addr": "", "bind_mac": 0, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("设备绑定已发生变化，请刷新后重试")
		}
		// Keep the non-authoritative Portal terminal registry consistent for
		// administration views; Type 48 and RADIUS policy do not read this table.
		if err := tx.Model(&domain.PortalMacBinding{}).
			Where("username = ?", session.Username).
			Where("UPPER(REPLACE(REPLACE(REPLACE(TRIM(mac), ':', ''), '-', ''), '.', '')) = ?", compactMAC).
			Updates(map[string]interface{}{"status": "disabled", "updated_at": now}).Error; err != nil {
			return err
		}
		return tx.Create(&domain.SysOprLog{
			ID: common.UUIDint64(), OprName: "portal_web:" + session.Username,
			OprIp: c.RealIP(), OptAction: "portal_web:device_unbind",
			OptDesc: "status=success mac=" + sessionMAC,
			OptTime: now,
		}).Error
	})
	if err != nil {
		portalWebAudit(c, session.Username, "portal_web:device_unbind", "status=rejected reason="+err.Error())
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fail(c, http.StatusConflict, "MAC_NOT_BOUND", "当前账号没有有效的 MAC 绑定", nil)
		}
		if strings.Contains(err.Error(), "MAC 与账号实际绑定") || strings.Contains(err.Error(), "设备绑定已发生变化") || strings.Contains(err.Error(), "NAS Accounting 尚未确认") {
			return fail(c, http.StatusConflict, "MAC_BINDING_MISMATCH", err.Error(), nil)
		}
		return fail(c, http.StatusInternalServerError, "UNBIND_FAILED", "设备解绑失败", nil)
	}
	return ok(c, map[string]interface{}{"message": "当前设备 MAC 已解绑", "mac_addr": sessionMAC})
}

// PortalWebAccount returns only the calling subscriber's billing account.
func PortalWebAccount(c echo.Context) error {
	if !portalWebAllow(c, "account") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	return ok(c, portalAccountSummary(c, session.Username))
}

// PortalWebUsage returns recent asset flows and bills for the calling account
// only. Account IDs are resolved from the bearer token, never from the request.
func PortalWebUsage(c echo.Context) error {
	if !portalWebAllow(c, "usage") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	var account domain.BillingAccount
	if err := GetDB(c).Where("username = ?", session.Username).First(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ok(c, map[string]interface{}{"flows": []interface{}{}, "charges": []interface{}{}, "orders": []interface{}{}, "account": portalAccountSummary(c, session.Username)})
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
	return ok(c, map[string]interface{}{"flows": flows, "charges": charges, "orders": orders, "account": portalAccountSummary(c, session.Username)})
}

// PortalWebPlans lists only enabled plans; pricing rules are not exposed.
func PortalWebPlans(c echo.Context) error {
	if !portalWebAllow(c, "plans") {
		return portalWebRateLimited(c)
	}
	if _, _, err := requirePortalWebSession(c); err != nil {
		return portalSessionError(c, err)
	}
	var plans []domain.BillingPlan
	if err := GetDB(c).Where("status = ?", "enabled").Order("id DESC").Limit(50).Find(&plans).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询套餐失败", nil)
	}
	return ok(c, map[string]interface{}{"plans": plans})
}

// PortalWebOrder creates a pending recharge order using the plan's own price.
// The client cannot choose an account or an arbitrary amount.
func PortalWebOrder(c echo.Context) error {
	if !portalWebAllow(c, "order") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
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
	portalWebAudit(c, session.Username, "portal_web:order", "order="+order.OrderNo+" plan="+strconv.FormatInt(plan.ID, 10))
	return ok(c, map[string]interface{}{"order_no": order.OrderNo, "status": order.Status, "amount_fen": order.AmountFen})
}

// PortalWebCard redeems a prepaid card into the calling subscriber's account.
func PortalWebCard(c echo.Context) error {
	if !portalWebAllow(c, "card") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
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
	portalWebAudit(c, session.Username, "portal_web:card", "card="+payload.CardNo)
	return ok(c, map[string]interface{}{"message": "充值成功"})
}

// PortalWebPassword changes the subscriber credential after verifying the current password.
// The new value is stored as an SM4-GCM managed secret for PAP/CHAP compatibility.
func PortalWebPassword(c echo.Context) error {
	if !portalWebAllow(c, "password") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	var payload struct {
		CurrentPassword string `json:"current_password" validate:"required"`
		NewPassword     string `json:"new_password" validate:"required,min=6,max=128"`
	}
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	var user domain.RadiusUser
	if err := GetDB(c).Where("username = ?", session.Username).First(&user).Error; err != nil {
		return fail(c, http.StatusNotFound, "USER_NOT_FOUND", "用户不存在", nil)
	}
	manager, err := credential.New(GetDB(c))
	if err != nil {
		return fail(c, http.StatusInternalServerError, "CREDENTIAL_STORE_FAILED", "密码服务暂不可用", nil)
	}
	if !manager.VerifyPassword(c.Request().Context(), &user, payload.CurrentPassword) {
		portalWebAudit(c, session.Username, "portal_web:password", "status=rejected reason=current_password_mismatch")
		return fail(c, http.StatusForbidden, "PASSWORD_MISMATCH", "当前密码不正确", nil)
	}
	if payload.NewPassword == payload.CurrentPassword {
		portalWebAudit(c, session.Username, "portal_web:password", "status=rejected reason=password_unchanged")
		return fail(c, http.StatusBadRequest, "PASSWORD_UNCHANGED", "新密码不能与当前密码相同", nil)
	}
	record, err := manager.SetPasswordWithRef(c.Request().Context(), user.ID, user.PasswordSecretRef, payload.NewPassword, "portal-web:"+session.Username, c.RealIP())
	if err != nil {
		return fail(c, http.StatusInternalServerError, "CREDENTIAL_STORE_FAILED", "密码安全存储失败", nil)
	}
	now := time.Now().UTC()
	res := GetDB(c).Model(&domain.RadiusUser{}).
		Where("id = ? AND password = ? AND password_secret_ref = ?", user.ID, user.Password, user.PasswordSecretRef).
		Updates(map[string]interface{}{"password_hash": "", "password_secret_ref": record.SecretRef, "password": "", "updated_at": now})
	if res.Error != nil {
		return fail(c, http.StatusInternalServerError, "UPDATE_FAILED", "密码修改失败", nil)
	}
	if res.RowsAffected != 1 {
		portalWebAudit(c, session.Username, "portal_web:password", "status=rejected reason=concurrent_password_change")
		return fail(c, http.StatusConflict, "PASSWORD_CHANGED", "密码状态已变化，请重新登录后重试", nil)
	}
	portalWebAudit(c, session.Username, "portal_web:password", "status=changed")
	return ok(c, map[string]interface{}{"message": "密码已修改"})
}

func registerPortalWebRoutes() {
	webserver.ApiGET("/portal/web/bootstrap", PortalWebBootstrap)
	webserver.ApiPOST("/portal/web/login", PortalWebLogin)
	webserver.ApiGET("/portal/web/session", PortalWebSession)
	webserver.ApiGET("/portal/web/device", PortalWebDevice)
	webserver.ApiPOST("/portal/web/device/unbind", PortalWebUnbindDevice)
	webserver.ApiPOST("/portal/web/logout", PortalWebLogout)
	webserver.ApiGET("/portal/web/account", PortalWebAccount)
	webserver.ApiGET("/portal/web/usage", PortalWebUsage)
	webserver.ApiGET("/portal/web/plans", PortalWebPlans)
	webserver.ApiPOST("/portal/web/orders", PortalWebOrder)
	webserver.ApiPOST("/portal/web/card", PortalWebCard)
	webserver.ApiPOST("/portal/web/password", PortalWebPassword)
}
