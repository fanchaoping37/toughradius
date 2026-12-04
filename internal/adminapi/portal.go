package adminapi

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/portal"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
)

// Portal subsystem management API and the HTTP bridge for external login
// pages. The login page itself lives outside ToughRADIUS; these endpoints
// drive the Portal V2 UDP exchange with registered NAS devices.

// loginPathPattern only accepts the hosted login page paths. A page path is
// the NAS discriminator for direct visits (index / indexv1 / indexv2 / ...),
// so free-form paths must not be allowed.
var loginPathPattern = regexp.MustCompile(`^/index(v[0-9]{1,3})?$`)

func validLoginPath(value string) bool {
	if value == "" {
		return true
	}
	return loginPathPattern.MatchString(value)
}

type portalNasPayload struct {
	NodeId    int64  `json:"node_id,string" validate:"gte=0"`
	Name      string `json:"name" validate:"required,min=1,max=100"`
	Addr      string `json:"addr" validate:"required,min=1,max=100"`
	Port      *int   `json:"port" validate:"omitempty,port"`
	LoginPath string `json:"login_path" validate:"omitempty,max=64"`
	Status    string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	Remark    string `json:"remark" validate:"omitempty,max=500"`
}

type portalNasUpdatePayload struct {
	NodeId    int64  `json:"node_id,string" validate:"omitempty,gte=0"`
	Name      string `json:"name" validate:"omitempty,min=1,max=100"`
	Addr      string `json:"addr" validate:"omitempty,min=1,max=100"`
	Port      *int   `json:"port" validate:"omitempty,port"`
	LoginPath string `json:"login_path" validate:"omitempty,max=64"`
	Status    string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	Remark    string `json:"remark" validate:"omitempty,max=500"`
}

func portalServiceUnavailable(c echo.Context) error {
	return fail(c, http.StatusServiceUnavailable, "PORTAL_DISABLED",
		"Portal protocol server is not enabled", nil)
}

// ListPortalNASES handles GET /api/v1/portal-nases.
func ListPortalNASES(c echo.Context) error {
	db := GetDB(c)
	page, _ := strconv.Atoi(c.QueryParam("page"))
	perPage, _ := strconv.Atoi(c.QueryParam("perPage"))
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 100 {
		perPage = 20
	}
	var total int64
	var items []domain.PortalNas
	query := db.Model(&domain.PortalNas{})
	if status := strings.TrimSpace(c.QueryParam("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	query.Count(&total)
	query.Order("id DESC").Limit(perPage).Offset((page - 1) * perPage).Find(&items)
	return c.JSON(http.StatusOK, map[string]interface{}{"data": items, "total": total})
}

// GetPortalNAS handles GET /api/v1/portal-nases/:id.
func GetPortalNAS(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid Portal NAS ID", nil)
	}
	var item domain.PortalNas
	if err := GetDB(c).First(&item, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Portal NAS not found", nil)
	}
	return ok(c, item)
}

// CreatePortalNAS handles POST /api/v1/portal-nases.
func CreatePortalNAS(c echo.Context) error {
	var payload portalNasPayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request parameters", err.Error())
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	loginPath := strings.TrimSpace(payload.LoginPath)
	if !validLoginPath(loginPath) {
		return fail(c, http.StatusBadRequest, "INVALID_LOGIN_PATH",
			"登录页路径仅支持 /index 或 /indexv1 ~ /indexv999", nil)
	}
	status := payload.Status
	if status == "" {
		status = "enabled"
	}
	item := domain.PortalNas{
		NodeId: payload.NodeId, Name: payload.Name, Addr: payload.Addr,
		Port: intOrDefault(payload.Port, 2000),
		LoginPath: loginPath, Status: status, Remark: payload.Remark,
	}
	if err := GetDB(c).Create(&item).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "CREATE_FAILED", "Failed to create Portal NAS", err.Error())
	}
	if item.Status == "enabled" {
		if svc := portal.GetActiveService(); svc != nil {
			_ = svc.Server.RegisterNAS(&portal.NAS{Addr: item.Addr})
		}
	}
	return ok(c, item)
}

// UpdatePortalNAS handles PUT /api/v1/portal-nases/:id.
func UpdatePortalNAS(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid Portal NAS ID", nil)
	}
	var item domain.PortalNas
	if err := GetDB(c).First(&item, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Portal NAS not found", nil)
	}
	var payload portalNasUpdatePayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request parameters", err.Error())
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	if payload.Name != "" {
		item.Name = payload.Name
	}
	if payload.Addr != "" {
		item.Addr = payload.Addr
	}
	if payload.Port != nil {
		item.Port = *payload.Port
	}
	if payload.LoginPath != "" {
		loginPath := strings.TrimSpace(payload.LoginPath)
		if !validLoginPath(loginPath) {
			return fail(c, http.StatusBadRequest, "INVALID_LOGIN_PATH",
				"登录页路径仅支持 /index 或 /indexv1 ~ /indexv999", nil)
		}
		item.LoginPath = loginPath
	}
	if payload.Status != "" {
		item.Status = payload.Status
	}
	if payload.Remark != "" {
		item.Remark = payload.Remark
	}
	if err := GetDB(c).Save(&item).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "UPDATE_FAILED", "Failed to update Portal NAS", err.Error())
	}
	if svc := portal.GetActiveService(); svc != nil {
		if item.Status == "enabled" {
			_ = svc.Server.RegisterNAS(&portal.NAS{Addr: item.Addr})
		} else {
			svc.Server.UnregisterNAS(item.Addr)
		}
	}
	return ok(c, item)
}

// DeletePortalNAS handles DELETE /api/v1/portal-nases/:id.
func DeletePortalNAS(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid Portal NAS ID", nil)
	}
	var item domain.PortalNas
	if err := GetDB(c).First(&item, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Portal NAS not found", nil)
	}
	if err := GetDB(c).Delete(&item).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DELETE_FAILED", "Failed to delete Portal NAS", err.Error())
	}
	if svc := portal.GetActiveService(); svc != nil {
		svc.Server.UnregisterNAS(item.Addr)
	}
	return ok(c, map[string]interface{}{"message": "Deletion successful"})
}

// PortalChallenge handles POST /api/v1/portal/challenge.
func PortalChallenge(c echo.Context) error {
	svc := portal.GetActiveService()
	if svc == nil {
		return portalServiceUnavailable(c)
	}
	var req portal.ChallengeRequest
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request parameters", err.Error())
	}
	result, err := svc.Challenge(req)
	if err != nil {
		return fail(c, http.StatusBadRequest, "PORTAL_CHALLENGE_FAILED", "Portal challenge failed", err.Error())
	}
	return ok(c, result)
}

// PortalAuthenticate handles POST /api/v1/portal/auth.
func PortalAuthenticate(c echo.Context) error {
	svc := portal.GetActiveService()
	if svc == nil {
		return portalServiceUnavailable(c)
	}
	var req portal.AuthRequest
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request parameters", err.Error())
	}
	result, err := svc.Authenticate(req)
	if err != nil {
		return fail(c, http.StatusBadRequest, "PORTAL_AUTH_FAILED", "Portal authentication failed", err.Error())
	}
	return ok(c, result)
}

// PortalLogout handles POST /api/v1/portal/logout.
func PortalLogout(c echo.Context) error {
	svc := portal.GetActiveService()
	if svc == nil {
		return portalServiceUnavailable(c)
	}
	var req portal.LogoutRequest
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request parameters", err.Error())
	}
	if err := svc.Logout(req); err != nil {
		return fail(c, http.StatusBadRequest, "PORTAL_LOGOUT_FAILED", "Portal logout failed", err.Error())
	}
	return ok(c, map[string]interface{}{"message": "Logout successful"})
}

// PortalSession handles GET /api/v1/portal/session?user_ip=...
func PortalSession(c echo.Context) error {
	svc := portal.GetActiveService()
	if svc == nil {
		return portalServiceUnavailable(c)
	}
	session, found := svc.SessionStatus(c.QueryParam("user_ip"))
	if !found {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "No active Portal session", nil)
	}
	return ok(c, session)
}

// ListPortalMacBindings handles GET /api/v1/portal-mac-bindings. These rows
// back the MAC_QUERY (type 48) cache used by MAC-first authentication.
func ListPortalMacBindings(c echo.Context) error {
	db := GetDB(c)
	page, _ := strconv.Atoi(c.QueryParam("page"))
	perPage, _ := strconv.Atoi(c.QueryParam("perPage"))
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 100 {
		perPage = 20
	}
	query := db.Model(&domain.PortalMacBinding{})
	if mac := strings.TrimSpace(c.QueryParam("mac")); mac != "" {
		query = query.Where("mac = ?", strings.ToUpper(mac))
	}
	if username := strings.TrimSpace(c.QueryParam("username")); username != "" {
		query = query.Where("username = ?", username)
	}
	if status := strings.TrimSpace(c.QueryParam("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	query.Count(&total)
	var items []domain.PortalMacBinding
	query.Order("id DESC").Limit(perPage).Offset((page - 1) * perPage).Find(&items)
	return c.JSON(http.StatusOK, map[string]interface{}{"data": items, "total": total})
}

// UpdatePortalMacBinding allows an operator to disable (unbind) a MAC cache
// entry without deleting the audit trail.
func UpdatePortalMacBinding(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid MAC binding ID", nil)
	}
	var payload struct {
		Status string `json:"status" validate:"required,oneof=enabled disabled"`
	}
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request parameters", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	if payload.Status != "disabled" {
		return fail(c, http.StatusBadRequest, "INVALID_OPERATION", "该接口仅执行 MAC 解绑，不支持重新启用登记记录", nil)
	}
	operator, err := resolveOperatorFromContext(c)
	if err != nil {
		return fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required", nil)
	}
	db := GetDB(c)
	now := time.Now().UTC()
	var authoritativeUnbound bool
	err = db.Transaction(func(tx *gorm.DB) error {
		var binding domain.PortalMacBinding
		if err := tx.First(&binding, id).Error; err != nil {
			return err
		}
		if payload.Status == "disabled" {
			// A disabled cache row alone is not an authoritative unbind. The
			// RadiusUser row is the source used by Type 48 and RADIUS policy.
			var user domain.RadiusUser
			if err := tx.Where("username = ?", binding.Username).First(&user).Error; err != nil {
				return errors.New("找不到该 MAC 绑定对应的 RADIUS 用户，未执行解绑")
			}
			bindingMAC := portal.NormalizeMACAddress(binding.MAC)
			userMAC := portal.NormalizeMACAddress(user.MacAddr)
			if bindingMAC == "" || user.BindMac <= 0 || userMAC != bindingMAC {
				return errors.New("Portal 登记 MAC 与 RADIUS 用户当前权威绑定不一致，未执行解绑")
			}
			compactMAC := strings.ReplaceAll(bindingMAC, ":", "")
			res := tx.Model(&domain.RadiusUser{}).
				Where("id = ? AND username = ? AND bind_mac > ?", user.ID, binding.Username, 0).
				Where("UPPER(REPLACE(REPLACE(REPLACE(TRIM(mac_addr), ':', ''), '-', ''), '.', '')) = ?", compactMAC).
				Updates(map[string]interface{}{"mac_addr": "", "bind_mac": 0, "updated_at": now})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errors.New("RADIUS 用户绑定已变化，请刷新后重试")
			}
			authoritativeUnbound = true
		}
		if err := tx.Model(&domain.PortalMacBinding{}).Where("id = ?", id).
			Updates(map[string]interface{}{"status": payload.Status, "updated_at": now}).Error; err != nil {
			return err
		}
		action := "portal_mac_binding:enable"
		description := "status=" + payload.Status + " mac=" + binding.MAC + " username=" + binding.Username
		if payload.Status == "disabled" {
			action = "portal_mac_binding:unbind"
			description += " radius_user_unbound=true"
		}
		return tx.Create(&domain.SysOprLog{
			ID: common.UUIDint64(), OprName: operator.Username, OprIp: c.RealIP(),
			OptAction: action, OptDesc: description, OptTime: now,
		}).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fail(c, http.StatusNotFound, "NOT_FOUND", "MAC binding not found", nil)
		}
		if strings.Contains(err.Error(), "未执行解绑") || strings.Contains(err.Error(), "绑定已变化") {
			return fail(c, http.StatusConflict, "MAC_UNBIND_CONFLICT", err.Error(), nil)
		}
		return fail(c, http.StatusInternalServerError, "UPDATE_FAILED", "MAC 绑定更新失败", nil)
	}
	return ok(c, map[string]interface{}{
		"message": "MAC binding updated",
		"authoritative_unbound": authoritativeUnbound,
	})
}

// DeletePortalMacBinding deletes only the Portal terminal-registration row; it does not change RadiusUser MAC policy.
func DeletePortalMacBinding(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid MAC binding ID", nil)
	}
	res := GetDB(c).Where("id = ?", id).Delete(&domain.PortalMacBinding{})
	if res.Error != nil || res.RowsAffected == 0 {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "MAC binding not found", nil)
	}
	return ok(c, map[string]interface{}{"message": "MAC binding removed"})
}

// registerPortalRoutes registers the Portal management and HTTP bridge routes.
func registerPortalRoutes() {
	webserver.ApiGET("/portal-nases", ListPortalNASES)
	webserver.ApiGET("/portal-nases/:id", GetPortalNAS)
	webserver.ApiPOST("/portal-nases", CreatePortalNAS, requireAdmin())
	webserver.ApiPUT("/portal-nases/:id", UpdatePortalNAS, requireAdmin())
	webserver.ApiDELETE("/portal-nases/:id", DeletePortalNAS, requireAdmin())
	webserver.ApiGET("/portal-mac-bindings", ListPortalMacBindings)
	webserver.ApiPUT("/portal-mac-bindings/:id", UpdatePortalMacBinding, requireAdmin())
	webserver.ApiDELETE("/portal-mac-bindings/:id", DeletePortalMacBinding, requireAdmin())

	webserver.ApiPOST("/portal/challenge", PortalChallenge)
	webserver.ApiPOST("/portal/auth", PortalAuthenticate)
	webserver.ApiPOST("/portal/logout", PortalLogout)
	webserver.ApiGET("/portal/session", PortalSession)
}
