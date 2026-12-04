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

	"github.com/talkincode/toughradius/v9/internal/app"
	"github.com/talkincode/toughradius/v9/internal/billing"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/credential"
	"github.com/talkincode/toughradius/v9/internal/portal"
	"github.com/talkincode/toughradius/v9/internal/portalweb"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
)

// The hosted Portal Web page is served by ToughRADIUS; the NAS only redirects
// the browser to /portal and executes the Portal V2 / RADIUS exchange. These
// endpoints are intentionally outside the management JWT group, but every
// call is protected by either a short-lived NAS redirect binding token or a
// signed subscriber session token issued after a successful NAS auth.

var (
	portalWebManager *portalweb.Manager
	portalWebLimiter = portalweb.NewRateLimiter(60, time.Minute)
)

func initPortalWeb(appCtx app.AppContext) {
	cfg := appCtx.Config()
	portalWebManager = portalweb.NewManager(cfg.Web.Secret, time.Duration(cfg.Portal.WebSessionHours)*time.Hour)
}

func portalWeb() *portalweb.Manager {
	if portalWebManager == nil {
		portalWebManager = portalweb.NewManager("portal-web-default", 12*time.Hour)
	}
	return portalWebManager
}

func portalWebAllow(c echo.Context, action string) bool {
	ip, err := portalweb.RemoteIPv4(c.Request().RemoteAddr)
	if err != nil {
		ip = c.RealIP()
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
	_ = db.Create(&domain.SysOprLog{
		ID: common.UUIDint64(), OprName: "portal_web:" + username, OprIp: c.RealIP(),
		OptAction: action, OptDesc: description, OptTime: time.Now().UTC(),
	}).Error
}

// portalWebNASOption is one selectable access device on the login page. The
// profile is the page path configured on that NAS (e.g. /indexv1).
type portalWebNASOption struct {
	Profile string `json:"profile"`
	Name    string `json:"name"`
	Addr    string `json:"addr"`
}

func portalNASHost(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// resolvePortalWebNAS determines which NAS the Portal exchange must be sent
// to. This is the key requirement for multi-NAS deployments: when a user
// types /index themselves there is no nasip parameter, so the target is
// identified by the login page path (profile); when the NAS pushed the page,
// the pushed nasip is authoritative but MUST match a registered device.
//
// Priority:
//  1. NAS-pushed nasip -> exact allowlist match against enabled PortalNas.
//  2. profile (page path / explicit page selection / default_profile) ->
//     portal_nas.login_path match.
//  3. Exactly one enabled NAS -> implicit fallback.
//  4. Otherwise return an error plus the selectable options; the page lets
//     the user pick the correct device (they may have typed a mismatched
//     indexvN URL).
func resolvePortalWebNAS(c echo.Context, params *portalweb.RedirectParams) (string, []portalWebNASOption, error) {
	svc := portal.GetActiveService()
	if svc == nil {
		return "", nil, errors.New("Portal 协议服务未启用")
	}
	var items []domain.PortalNas
	if err := GetDB(c).Where("status = ?", "enabled").Order("id ASC").Find(&items).Error; err != nil {
		return "", nil, err
	}
	options := make([]portalWebNASOption, 0, len(items))
	for _, item := range items {
		p := strings.TrimSpace(item.LoginPath)
		if p == "" {
			continue
		}
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		options = append(options, portalWebNASOption{Profile: p, Name: item.Name, Addr: item.Addr})
	}
	cfg := GetAppContext(c).Config()

	// 1. NAS-pushed nasip is authoritative and allowlisted.
	if params.Pushed && params.NASAddr != "" {
		want := portalNASHost(params.NASAddr)
		for _, item := range items {
			if portalNASHost(item.Addr) == want {
				if _, err := svc.Server.ResolveNAS(item.Addr); err == nil {
					return item.Addr, options, nil
				}
			}
		}
		return "", options, errors.New("重定向 URL 中的 nasip 未匹配已启用的 Portal 设备")
	}

	// 2. Page path / explicit selection / configured default profile.
	profile := params.Profile
	if profile == "" {
		profile = strings.TrimSpace(cfg.Portal.DefaultProfile)
		if profile != "" && !strings.HasPrefix(profile, "/") {
			profile = "/" + profile
		}
	}
	if profile != "" {
		for _, item := range items {
			p := strings.TrimSpace(item.LoginPath)
			if p == "" {
				continue
			}
			if !strings.HasPrefix(p, "/") {
				p = "/" + p
			}
			if p == profile {
				if _, err := svc.Server.ResolveNAS(item.Addr); err == nil {
					return item.Addr, options, nil
				}
			}
		}
		return "", options, errors.New("登录页 " + profile + " 未匹配已启用的 Portal 设备，请在页面选择接入设备")
	}

	// 3. Single-device fallback.
	if len(items) == 1 {
		if _, err := svc.Server.ResolveNAS(items[0].Addr); err == nil {
			return items[0].Addr, options, nil
		}
	}
	return "", options, errors.New("存在多个 Portal 设备且无法确定目标，请在页面选择接入设备")
}

// upsertPortalMacBinding records recent Portal Web login context for the
// Portal MAC administration view. Type 48 lookups do not read this table;
// RadiusUser.MacAddr remains the single authoritative binding source.
func upsertPortalMacBinding(c echo.Context, b *portalweb.Binding, username string) {
	cfg := GetAppContext(c).Config()
	if !cfg.Portal.MacAuthEnabled || b == nil || b.MAC == "" {
		return
	}
	ttl := time.Duration(cfg.Portal.MacBindingTTLHours) * time.Hour
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	now := time.Now().UTC()
	db := GetDB(c)
	var existing domain.PortalMacBinding
	err := db.Where("mac = ?", b.MAC).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		_ = db.Create(&domain.PortalMacBinding{
			MAC: b.MAC, Username: username, SSID: b.SSID,
			UserIP: b.UserIP, NASAddr: b.NASAddr,
			ExpiresAt: now.Add(ttl), Status: "enabled",
		}).Error
		return
	}
	if err != nil {
		return
	}
	_ = db.Model(&domain.PortalMacBinding{}).Where("id = ?", existing.ID).
		Updates(map[string]interface{}{
			"username": username, "ssid": b.SSID, "user_ip": b.UserIP,
			"nas_addr": b.NASAddr, "expires_at": now.Add(ttl),
			"status": "enabled", "updated_at": now,
		}).Error
}

// PortalWebBootstrap signs the redirect context observed by the server. The
// browser receives this token and must echo it on login so it cannot change
// the NAS address or client IP between page load and authentication.
func PortalWebBootstrap(c echo.Context) error {
	if !portalWebAllow(c, "bootstrap") {
		return portalWebRateLimited(c)
	}
	if portal.GetActiveService() == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 协议服务未启用", nil)
	}
	cfg := GetAppContext(c).Config()
	params, err := portalweb.ParseRedirect(c.QueryParams(), c.Request().RemoteAddr, portalweb.ParseOptions{
		TrustHint:           cfg.Portal.TrustClientIPHint,
		TrustRedirectUserIP: cfg.Portal.TrustRedirectUserIP,
	})
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REDIRECT", err.Error(), nil)
	}
	nasAddr, options, err := resolvePortalWebNAS(c, params)
	if err != nil {
		// With several NAS devices and no usable hint, let the page ask the
		// user which device they are connected to instead of hard-failing.
		if len(options) > 0 {
			return ok(c, map[string]interface{}{
				"need_selection": true, "message": err.Error(),
				"nas_options": options, "user_ip": params.UserIP,
				"profile": params.Profile, "pushed": params.Pushed,
				"ip_from_url": params.IPFromURL, "mac": params.MAC,
				"ssid": params.SSID, "return_url": params.ReturnURL,
				"binding_token": "", "expires_in": 0,
				"payment_enabled": cfg.Payment.Enabled,
			})
		}
		return fail(c, http.StatusBadRequest, "NAS_NOT_FOUND", err.Error(), nil)
	}
	boundUsername := ""
	if cfg.Portal.MacAuthEnabled && params.MAC != "" {
		macBinding, lookupErr := portal.LookupRadiusUserMACBinding(GetDB(c), params.MAC)
		if lookupErr != nil {
			return fail(c, http.StatusInternalServerError, "MAC_BINDING_LOOKUP_FAILED", "查询终端 MAC 绑定账号失败", nil)
		}
		if macBinding.Matched {
			boundUsername = macBinding.Username
		}
	}
	token, err := portalWeb().IssueBinding(portalweb.Binding{
		UserIP: params.UserIP, NASAddr: nasAddr, MAC: params.MAC,
		BoundUsername: boundUsername,
		SSID: params.SSID, ReturnURL: params.ReturnURL,
		Profile: params.Profile, Pushed: params.Pushed, IPFromURL: params.IPFromURL,
	})
	if err != nil {
		return fail(c, http.StatusInternalServerError, "TOKEN_ERROR", "无法生成接入绑定令牌", nil)
	}
	return ok(c, map[string]interface{}{
		"user_ip": params.UserIP, "nas_addr": nasAddr, "mac": params.MAC,
		"ssid": params.SSID, "return_url": params.ReturnURL,
		"binding_token": token, "expires_in": 600,
		"payment_enabled": cfg.Payment.Enabled,
		"profile":         params.Profile, "pushed": params.Pushed,
		"ip_from_url": params.IPFromURL, "nas_options": options,
		"mac_auth_enabled": cfg.Portal.MacAuthEnabled,
		"bound_username":   boundUsername,
	})
}

// PortalWebLogin drives Challenge → Auth against the NAS and reports the
// final NAS decision. A successful attempt issues a signed self-service
// bearer token; a rejected attempt returns authenticated=false without one.
func PortalWebLogin(c echo.Context) error {
	if !portalWebAllow(c, "login") {
		return portalWebRateLimited(c)
	}
	svc := portal.GetActiveService()
	if svc == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 协议服务未启用", nil)
	}
	var payload struct {
		Username     string `json:"username" validate:"required,min=1,max=128"`
		Password     string `json:"password" validate:"required,min=1,max=128"`
		BindingToken string `json:"binding_token" validate:"required"`
		AuthMode     string `json:"auth_mode" validate:"omitempty,oneof=chap pap"`
	}
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	binding, err := portalWeb().VerifyBinding(payload.BindingToken)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BINDING", "接入绑定已失效，请刷新页面", nil)
	}
	username := strings.TrimSpace(payload.Username)
	if binding.BoundUsername != "" {
		if username != binding.BoundUsername {
			return fail(c, http.StatusForbidden, "PORTAL_BOUND_ACCOUNT_MISMATCH", "当前终端 MAC 已绑定账号，请使用绑定账号登录", nil)
		}
		username = binding.BoundUsername
	}
	// Only a trusted NAS-pushed URL may supply a terminal IP that differs
	// from the TCP source address (binding.IPFromURL). A direct visit always
	// uses the TCP source IP, which is re-checked here against the binding.
	if !binding.IPFromURL {
		clientIP, err := portalweb.RemoteIPv4(c.Request().RemoteAddr)
		if err != nil || clientIP != binding.UserIP {
			return fail(c, http.StatusForbidden, "CLIENT_IP_MISMATCH", "终端 IP 与登录页绑定不一致", nil)
		}
	}

	challenge, err := svc.Challenge(portal.ChallengeRequest{
		NASAddr: binding.NASAddr, Username: username,
		UserIP: binding.UserIP, MAC: binding.MAC,
	})
	if err != nil {
		return fail(c, http.StatusBadGateway, "PORTAL_CHALLENGE_FAILED", "接入设备挑战失败："+err.Error(), nil)
	}
	result, err := svc.Authenticate(portal.AuthRequest{
		NASAddr: binding.NASAddr, Username: username, Password: payload.Password,
		UserIP: binding.UserIP, MAC: binding.MAC, AuthMode: payload.AuthMode,
		Ticket: challenge.Ticket,
	})
	if err != nil {
		return fail(c, http.StatusBadGateway, "PORTAL_AUTH_FAILED", "接入设备认证失败："+err.Error(), nil)
	}
	if !result.Authenticated {
		portalWebAudit(c, username, "portal_web:login", "status=rejected err_code="+strconv.Itoa(int(result.ErrCode)))
		return ok(c, map[string]interface{}{
			"authenticated": false, "message": result.Message,
			"nas_info": result.NASInfo, "err_code": result.ErrCode,
		})
	}

	token, err := portalWeb().IssueSession(username, binding.UserIP, binding.NASAddr, binding.MAC, binding.IPFromURL)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "TOKEN_ERROR", "无法生成会话令牌", nil)
	}
	// Keep a Portal Web terminal-registration record for the administration view.
	// Type 48 binding lookup reads RadiusUser.MacAddr and never this table.
	upsertPortalMacBinding(c, binding, username)
	portalWebAudit(c, username, "portal_web:login", "status=accepted nas="+binding.NASAddr+" ip="+binding.UserIP)
	return ok(c, map[string]interface{}{
		"authenticated": true,
		"token":         token,
		"expires_in":    int(portalWeb().SessionTTL().Seconds()),
		"username":      username,
		"message":       result.Message,
		"account":       portalAccountSummary(c, username),
	})
}

func requirePortalWebSession(c echo.Context) (*portalweb.Session, string, error) {
	header := c.Request().Header.Get(echo.HeaderAuthorization)
	if !strings.HasPrefix(header, "Bearer ") {
		return nil, "", errors.New("缺少自助服务会话令牌")
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	session, err := portalWeb().VerifySession(token)
	if err != nil {
		return nil, "", err
	}
	if !session.IPFromURL && !GetAppContext(c).Config().Portal.TrustClientIPHint {
		clientIP, err := portalweb.RemoteIPv4(c.Request().RemoteAddr)
		if err != nil || clientIP != session.UserIP {
			return nil, "", errors.New("会话与终端 IP 不匹配")
		}
	}
	return session, token, nil
}

func portalSessionError(c echo.Context, err error) error {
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

// PortalWebSession combines the Portal protocol session, RADIUS online rows
// and billing account summary for the authenticated subscriber.
func PortalWebSession(c echo.Context) error {
	if !portalWebAllow(c, "session") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	var online []domain.RadiusOnline
	if err := GetDB(c).Where("username = ?", session.Username).Order("id DESC").Limit(10).Find(&online).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询在线会话失败", nil)
	}
	// RADIUS Accounting is the authority for network-online state. Portal's
	// in-memory protocol session is supplemental metadata and must not keep an
	// account marked online after the NAS has sent Accounting-Stop.
	portalState := map[string]interface{}{
		"online": len(online) > 0,
		"source": "radius_accounting",
	}
	if svc := portal.GetActiveService(); svc != nil {
		if state, found := svc.SessionStatus(session.UserIP); found {
			portalState["portal_session"] = map[string]interface{}{
				"present": true, "username": state.Username, "serial": state.SerialNo,
				"user_ip": state.UserIP.String(), "updated_at": state.UpdatedAt,
			}
		}
	}
	return ok(c, map[string]interface{}{
		"username":        session.Username,
		"session":         portalState,
		"account":         portalAccountSummary(c, session.Username),
		"online_sessions": online,
	})
}

// PortalWebLogout sends REQ_LOGOUT to the NAS and keeps the self-service token for status polling.
func PortalWebLogout(c echo.Context) error {
	if !portalWebAllow(c, "logout") {
		return portalWebRateLimited(c)
	}
	session, _, err := requirePortalWebSession(c)
	if err != nil {
		return portalSessionError(c, err)
	}
	svc := portal.GetActiveService()
	if svc == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal 协议服务未启用", nil)
	}
	if err := svc.Logout(portal.LogoutRequest{NASAddr: session.NASAddr, UserIP: session.UserIP}); err != nil {
		return fail(c, http.StatusBadGateway, "PORTAL_LOGOUT_FAILED", "下线通知失败："+err.Error(), nil)
	}
	portalWebAudit(c, session.Username, "portal_web:logout", "status=requested ip="+session.UserIP)
	// Keep the self-service token alive so the page can poll RADIUS Accounting
	// until the NAS reports the corresponding Stop. Network logout is not a
	// self-service sign-out.
	return ok(c, map[string]interface{}{"message": "已向 NAS 发送下线请求", "logout_requested": true})
}

// portalWebVerifiedSessionMAC cross-checks the browser session's signed MAC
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
