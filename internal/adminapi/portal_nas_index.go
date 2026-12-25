package adminapi

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portal"
	"github.com/talkincode/toughradius/v9/internal/portalweb"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"gorm.io/gorm"
)

var portalIndexPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// portalNASIndexPayload configures one public path index for one Portal NAS.
type portalNASIndexPayload struct {
	Index       string `json:"index" validate:"required,min=1,max=64"`
	PortalNasID int64  `json:"portal_nas_id,string" validate:"required,gt=0"`
	Status      string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	Remark      string `json:"remark" validate:"omitempty,max=500"`
}

// portalNASIndexUpdatePayload updates an existing public path index mapping.
type portalNASIndexUpdatePayload struct {
	Index       string `json:"index" validate:"omitempty,min=1,max=64"`
	PortalNasID *int64 `json:"portal_nas_id,string" validate:"omitempty,gt=0"`
	Status      string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	Remark      string `json:"remark" validate:"omitempty,max=500"`
}

// ListPortalNASIndexes lists the server-side Auth Portal path-to-NAS mappings.
func ListPortalNASIndexes(c echo.Context) error {
	var items []domain.PortalNasIndex
	query := GetDB(c).Model(&domain.PortalNasIndex{})
	if status := strings.TrimSpace(c.QueryParam("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询 Portal NAS 路径映射失败", nil)
	}
	if err := query.Order("id DESC").Find(&items).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询 Portal NAS 路径映射失败", nil)
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"data": items, "total": total})
}

// CreatePortalNASIndex creates a globally unique path index for a registered NAS.
func CreatePortalNASIndex(c echo.Context) error {
	var payload portalNASIndexPayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	payload.Index = strings.TrimSpace(payload.Index)
	if !portalIndexPattern.MatchString(payload.Index) {
		return fail(c, http.StatusBadRequest, "INVALID_INDEX", "路径索引仅允许字母、数字、下划线和连字符", nil)
	}
	var nas domain.PortalNas
	if err := GetDB(c).First(&nas, payload.PortalNasID).Error; err != nil {
		return fail(c, http.StatusNotFound, "PORTAL_NAS_NOT_FOUND", "Portal NAS 不存在", nil)
	}
	nasIP := net.ParseIP(strings.TrimSpace(nas.Addr))
	if nasIP == nil || nasIP.To4() == nil {
		return fail(c, http.StatusBadRequest, "INVALID_PORTAL_NAS_IP", "Auth Portal 路径映射要求 Portal NAS 配置有效 IPv4 地址", nil)
	}
	status := payload.Status
	if status == "" {
		status = "enabled"
	}
	item := domain.PortalNasIndex{
		Index: payload.Index, PortalNasID: payload.PortalNasID,
		Status: status, Remark: payload.Remark,
	}
	if err := GetDB(c).Create(&item).Error; err != nil {
		return fail(c, http.StatusConflict, "PORTAL_INDEX_CONFLICT", "路径索引已存在或无法创建", nil)
	}
	return ok(c, item)
}

// UpdatePortalNASIndex changes an existing path-to-NAS mapping.
func UpdatePortalNASIndex(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "路径映射 ID 无效", nil)
	}
	var item domain.PortalNasIndex
	if err := GetDB(c).First(&item, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Portal NAS 路径映射不存在", nil)
	}
	var payload portalNASIndexUpdatePayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	if payload.Index != "" {
		payload.Index = strings.TrimSpace(payload.Index)
		if !portalIndexPattern.MatchString(payload.Index) {
			return fail(c, http.StatusBadRequest, "INVALID_INDEX", "路径索引仅允许字母、数字、下划线和连字符", nil)
		}
		item.Index = payload.Index
	}
	if payload.PortalNasID != nil {
		var nas domain.PortalNas
		if err := GetDB(c).First(&nas, *payload.PortalNasID).Error; err != nil {
			return fail(c, http.StatusNotFound, "PORTAL_NAS_NOT_FOUND", "Portal NAS 不存在", nil)
		}
		nasIP := net.ParseIP(strings.TrimSpace(nas.Addr))
		if nasIP == nil || nasIP.To4() == nil {
			return fail(c, http.StatusBadRequest, "INVALID_PORTAL_NAS_IP", "Auth Portal 路径映射要求 Portal NAS 配置有效 IPv4 地址", nil)
		}
		item.PortalNasID = *payload.PortalNasID
	}
	if payload.Status != "" {
		item.Status = payload.Status
	}
	if payload.Remark != "" {
		item.Remark = payload.Remark
	}
	if err := GetDB(c).Save(&item).Error; err != nil {
		return fail(c, http.StatusConflict, "PORTAL_INDEX_CONFLICT", "路径索引已存在或无法更新", nil)
	}
	return ok(c, item)
}

// DeletePortalNASIndex removes a public path index mapping.
func DeletePortalNASIndex(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "路径映射 ID 无效", nil)
	}
	result := GetDB(c).Delete(&domain.PortalNasIndex{}, id)
	if result.Error != nil {
		return fail(c, http.StatusInternalServerError, "DELETE_FAILED", "删除 Portal NAS 路径映射失败", nil)
	}
	if result.RowsAffected == 0 {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Portal NAS 路径映射不存在", nil)
	}
	return ok(c, map[string]interface{}{"success": true})
}

func registerPortalNASIndexRoutes() {
	webserver.ApiGET("/portal-nas-indexes", ListPortalNASIndexes)
	webserver.ApiPOST("/portal-nas-indexes", CreatePortalNASIndex, requireAdmin())
	webserver.ApiPUT("/portal-nas-indexes/:id", UpdatePortalNASIndex, requireAdmin())
	webserver.ApiDELETE("/portal-nas-indexes/:id", DeletePortalNASIndex, requireAdmin())
}

type authPortalResolved struct {
	Index string
	NAS   domain.PortalNas
	IP    net.IP
}

func resolveAuthPortalRequest(c echo.Context) (*authPortalResolved, error) {
	index := strings.TrimSpace(c.Param("index"))
	if !portalIndexPattern.MatchString(index) {
		return nil, errors.New("Auth Portal 路径索引无效")
	}
	var mapping domain.PortalNasIndex
	if err := GetDB(c).Where("path_index = ? AND status = ?", index, "enabled").First(&mapping).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("Auth Portal 路径索引不存在或已停用")
		}
		return nil, fmt.Errorf("读取 Auth Portal 路径映射失败: %w", err)
	}
	var nas domain.PortalNas
	if err := GetDB(c).Where("id = ? AND status = ?", mapping.PortalNasID, "enabled").First(&nas).Error; err != nil {
		return nil, errors.New("路径索引对应的 NAS 不存在或已停用")
	}
	nasIP := net.ParseIP(strings.TrimSpace(nas.Addr))
	if nasIP == nil || nasIP.To4() == nil {
		return nil, errors.New("路径索引对应的 NAS 地址不是有效 IPv4 地址")
	}
	cfg := GetAppContext(c).Config()
	clientIP, err := portalweb.ResolveClientIP(
		c.Request().RemoteAddr,
		strings.Join(c.Request().Header.Values("X-Forwarded-For"), ","),
		cfg.Web.TrustedProxies,
	)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(clientIP)
	if ip == nil || ip.To4() == nil {
		return nil, errors.New("终端地址必须是可信来源解析出的 IPv4 地址")
	}
	return &authPortalResolved{Index: index, NAS: nas, IP: ip.To4()}, nil
}

func authPortalNASAddress(nas domain.PortalNas) string {
	port := nas.Port
	if port <= 0 {
		port = 2000
	}
	return net.JoinHostPort(strings.TrimSpace(nas.Addr), strconv.Itoa(port))
}

type authPortalState struct {
	State     string
	StartedAt time.Time
	UpdatedAt time.Time
	ExpiresAt time.Time
}

var (
	authPortalLimiter = portalweb.NewRateLimiter(30, time.Minute)
	authPortalStateMu sync.Mutex
	authPortalStates  = make(map[string]authPortalState)
)

func authPortalStateKey(resolved *authPortalResolved) string {
	return resolved.Index + "|" + resolved.NAS.Addr + "|" + resolved.IP.String()
}

func setAuthPortalState(resolved *authPortalResolved, state string) {
	now := time.Now()
	key := authPortalStateKey(resolved)
	authPortalStateMu.Lock()
	for existingKey, existing := range authPortalStates {
		if now.After(existing.ExpiresAt) {
			delete(authPortalStates, existingKey)
		}
	}
	startedAt := now
	if previous, ok := authPortalStates[key]; ok && now.Before(previous.ExpiresAt) && state != "processing" {
		startedAt = previous.StartedAt
	}
	authPortalStates[key] = authPortalState{
		State: state, StartedAt: startedAt, UpdatedAt: now, ExpiresAt: now.Add(10 * time.Minute),
	}
	authPortalStateMu.Unlock()
}

func getAuthPortalStateRecord(resolved *authPortalResolved) (authPortalState, bool) {
	key := authPortalStateKey(resolved)
	authPortalStateMu.Lock()
	defer authPortalStateMu.Unlock()
	state, ok := authPortalStates[key]
	if !ok {
		return authPortalState{}, false
	}
	if time.Now().After(state.ExpiresAt) {
		delete(authPortalStates, key)
		return authPortalState{}, false
	}
	return state, true
}

func authPortalStatusResponse(c echo.Context, resolved *authPortalResolved) (map[string]interface{}, error) {
	var online domain.RadiusOnline
	err := GetDB(c).Where("nas_addr = ? AND framed_ipaddr = ?", resolved.NAS.Addr, resolved.IP.String()).
		Order("acct_start_time DESC").First(&online).Error
	if err == nil {
		return map[string]interface{}{
			"state": "online", "network_state": "online",
			"message": "网络已连接（已收到 RADIUS Accounting 在线会话记录）",
			"username": online.Username, "acct_start_time": online.AcctStartTime,
		}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	stateRecord, stateFound := getAuthPortalStateRecord(resolved)
	state := stateRecord.State
	if state == "" {
		svc := portal.GetActiveService()
		if svc != nil {
			if session, found := svc.Server.SessionByNASIP(resolved.NAS.Addr, resolved.IP.String()); found {
				state = session.AuthState
			}
		}
	}
	if (state == "portal_accepted" || state == "logout_pending") && stateFound {
		var stopped domain.RadiusAccounting
		stopErr := GetDB(c).Where(
			"nas_addr = ? AND framed_ipaddr = ? AND acct_status_type = ?",
			resolved.NAS.Addr, resolved.IP.String(), 2,
		).Order("acct_stop_time DESC").First(&stopped).Error
		if stopErr == nil && !stopped.AcctStopTime.Before(stateRecord.StartedAt) {
			return map[string]interface{}{
				"state": "offline", "network_state": "offline",
				"message": "已收到该终端的 RADIUS Accounting Stop，网络已离线",
			}, nil
		}
		if stopErr != nil && !errors.Is(stopErr, gorm.ErrRecordNotFound) {
			return nil, stopErr
		}
	}
	switch state {
	case "processing", "challenge_ready":
		return map[string]interface{}{
			"state": "processing", "network_state": "pending",
			"message": "正在进行 Portal 认证交互",
		}, nil
	case "portal_accepted":
		return map[string]interface{}{
			"state": "portal_accepted", "network_state": "pending",
			"message": "Portal 交互已完成，正在等待 NAS 的 RADIUS Accounting 在线会话确认",
		}, nil
	case "unknown":
		return map[string]interface{}{
			"state": "unknown", "network_state": "unknown",
			"message": "Portal 请求结果暂时未知，请稍后刷新状态",
		}, nil
	case "rejected":
		return map[string]interface{}{
			"state": "rejected", "network_state": "offline",
			"message": "NAS 拒绝了 Portal 认证请求",
		}, nil
	case "logout_pending":
		return map[string]interface{}{
			"state": "logout_pending", "network_state": "pending",
			"message": "NAS 已确认 Portal Logout 请求，正在等待 RADIUS Accounting Stop",
		}, nil
	default:
		return map[string]interface{}{
			"state": "offline", "network_state": "offline", "message": "当前没有可确认的在线网络会话",
		}, nil
	}
}

func authPortalLogin(c echo.Context) error {
	resolved, err := resolveAuthPortalRequest(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "AUTH_PORTAL_CONTEXT_INVALID", err.Error(), nil)
	}
	if !authPortalLimiter.Allow(resolved.IP.String() + ":login") {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试", nil)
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
	username := strings.TrimSpace(payload.Username)
	svc := portal.GetActiveService()
	if svc == nil {
		setAuthPortalState(resolved, "unknown")
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal UDP 服务未启用", nil)
	}
	setAuthPortalState(resolved, "processing")
	nasAddr := authPortalNASAddress(resolved.NAS)
	result, err := svc.AuthenticateCredential(nasAddr, resolved.IP.String(), username, payload.Password)
	if err != nil {
		if errors.Is(err, portal.ErrRequestTimeout) {
			setAuthPortalState(resolved, "unknown")
			return c.JSON(http.StatusAccepted, Response{Data: map[string]interface{}{
				"state": "unknown", "message": "Portal 请求已发送但 NAS 响应超时，结果暂时未知",
			}})
		}
		if errors.Is(err, portal.ErrNASNotFound) {
			setAuthPortalState(resolved, "unknown")
			return fail(c, http.StatusServiceUnavailable, "PORTAL_NAS_UNAVAILABLE", "路径映射对应的 NAS 未注册到 Portal 服务", nil)
		}
		if errors.Is(err, portal.ErrNASRejected) || errors.Is(err, portal.ErrNoChallenge) {
			setAuthPortalState(resolved, "rejected")
			return ok(c, map[string]interface{}{
				"state": "rejected", "portal_state": "rejected",
				"message": "NAS 未能完成 Portal Challenge",
			})
		}
		setAuthPortalState(resolved, "unknown")
		return fail(c, http.StatusBadGateway, "PORTAL_AUTH_UNKNOWN", "Portal Auth 交互结果暂时无法确认", nil)
	}
	if !result.Authenticated {
		setAuthPortalState(resolved, "rejected")
		return ok(c, map[string]interface{}{
			"state": "rejected", "portal_state": "rejected",
			"message": "NAS 拒绝了 Portal 认证请求：" + result.NASInfo,
		})
	}
	setAuthPortalState(resolved, "portal_accepted")
	return c.JSON(http.StatusAccepted, Response{Data: map[string]interface{}{
		"state": "portal_accepted", "portal_state": "accepted", "network_state": "pending",
		"message": "Portal 交互已完成，正在等待 NAS 的 RADIUS Accounting 在线会话确认",
	}})
}

func authPortalSession(c echo.Context) error { return authPortalStatus(c) }
func authPortalStatus(c echo.Context) error {
	resolved, err := resolveAuthPortalRequest(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "AUTH_PORTAL_CONTEXT_INVALID", err.Error(), nil)
	}
	if !authPortalLimiter.Allow(resolved.IP.String() + ":status") {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试", nil)
	}
	data, err := authPortalStatusResponse(c, resolved)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询网络会话状态失败", nil)
	}
	return ok(c, data)
}

func authPortalLogout(c echo.Context) error {
	resolved, err := resolveAuthPortalRequest(c)
	if err != nil {
		return fail(c, http.StatusBadRequest, "AUTH_PORTAL_CONTEXT_INVALID", err.Error(), nil)
	}
	if !authPortalLimiter.Allow(resolved.IP.String() + ":logout") {
		return fail(c, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后再试", nil)
	}
	svc := portal.GetActiveService()
	if svc == nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED", "Portal UDP 服务未启用", nil)
	}
	nas, err := svc.Server.ResolveNAS(authPortalNASAddress(resolved.NAS))
	if err != nil {
		return fail(c, http.StatusServiceUnavailable, "PORTAL_NAS_UNAVAILABLE", "路径映射对应的 NAS 未注册到 Portal 服务", nil)
	}
	if err := svc.Server.Logout(nas, resolved.IP); err != nil {
		if errors.Is(err, portal.ErrRequestTimeout) {
			setAuthPortalState(resolved, "unknown")
			return c.JSON(http.StatusAccepted, Response{Data: map[string]interface{}{
				"state": "unknown", "message": "下线请求响应超时，结果暂时未知",
			}})
		}
		return fail(c, http.StatusBadGateway, "PORTAL_LOGOUT_FAILED", "NAS 未确认 Portal Logout", nil)
	}
	setAuthPortalState(resolved, "logout_pending")
	return c.JSON(http.StatusAccepted, Response{Data: map[string]interface{}{
		"state": "logout_pending", "network_state": "pending",
		"message": "NAS 已确认 Portal Logout 请求，正在等待 Accounting 离线事实",
	}})
}

func registerAuthPortalRoutes() {
	registerPortalNASIndexRoutes()
	webserver.ApiPOST("/auth-portal/:index/login", authPortalLogin)
	webserver.ApiGET("/auth-portal/:index/session", authPortalSession)
	webserver.ApiGET("/auth-portal/:index/status", authPortalStatus)
	webserver.ApiPOST("/auth-portal/:index/logout", authPortalLogout)
}
