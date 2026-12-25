package adminapi

import (
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/webserver"
)

var portalIndexPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type portalNasIndexPayload struct {
	Index  string `json:"index" validate:"required,min=1,max=64"`
	NASID  int64  `json:"nas_id,string" validate:"required,gt=0"`
	Status string `json:"status" validate:"omitempty,oneof=enabled disabled"`
	Remark string `json:"remark" validate:"omitempty,max=500"`
}

// ListPortalNasIndexes lists the administrator-managed Auth Portal path mappings.
func ListPortalNasIndexes(c echo.Context) error {
	var items []domain.PortalNasIndex
	if err := GetDB(c).Order("id DESC").Find(&items).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "查询 Portal 入口映射失败", nil)
	}
	return ok(c, items)
}

// CreatePortalNasIndex creates a globally unique browser path index mapped to one enabled NAS.
func CreatePortalNasIndex(c echo.Context) error {
	var payload portalNasIndexPayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	payload.Index = strings.TrimSpace(payload.Index)
	if !portalIndexPattern.MatchString(payload.Index) {
		return fail(c, http.StatusBadRequest, "INVALID_INDEX", "入口索引只允许字母、数字、下划线和连字符", nil)
	}

	var nas domain.PortalNas
	if err := GetDB(c).Where("id = ? AND status = ?", payload.NASID, "enabled").First(&nas).Error; err != nil {
		return fail(c, http.StatusBadRequest, "NAS_NOT_AVAILABLE", "目标 Portal NAS 不存在或未启用", nil)
	}
	if ip := net.ParseIP(nas.Addr); ip == nil || ip.To4() == nil {
		return fail(c, http.StatusBadRequest, "NAS_IP_INVALID", "Auth Portal 映射要求 Portal NAS 配置有效的 IPv4 地址", nil)
	}

	status := payload.Status
	if status == "" {
		status = "enabled"
	}
	item := domain.PortalNasIndex{
		Index: payload.Index,
		NASID: payload.NASID,
		Status: status,
		Remark: payload.Remark,
	}
	if err := GetDB(c).Create(&item).Error; err != nil {
		return fail(c, http.StatusConflict, "PORTAL_INDEX_CONFLICT", "入口索引已存在或无法保存", nil)
	}
	return ok(c, item)
}

// UpdatePortalNasIndex changes the target NAS or status of an existing path mapping.
func UpdatePortalNasIndex(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "入口映射编号无效", nil)
	}

	var item domain.PortalNasIndex
	if err := GetDB(c).First(&item, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "入口映射不存在", nil)
	}
	var payload portalNasIndexPayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无法解析", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	payload.Index = strings.TrimSpace(payload.Index)
	if !portalIndexPattern.MatchString(payload.Index) {
		return fail(c, http.StatusBadRequest, "INVALID_INDEX", "入口索引只允许字母、数字、下划线和连字符", nil)
	}

	var nas domain.PortalNas
	if err := GetDB(c).Where("id = ? AND status = ?", payload.NASID, "enabled").First(&nas).Error; err != nil {
		return fail(c, http.StatusBadRequest, "NAS_NOT_AVAILABLE", "目标 Portal NAS 不存在或未启用", nil)
	}
	if ip := net.ParseIP(nas.Addr); ip == nil || ip.To4() == nil {
		return fail(c, http.StatusBadRequest, "NAS_IP_INVALID", "Auth Portal 映射要求 Portal NAS 配置有效的 IPv4 地址", nil)
	}

	item.Index = payload.Index
	item.NASID = payload.NASID
	item.Remark = payload.Remark
	item.UpdatedAt = time.Now().UTC()
	if payload.Status != "" {
		item.Status = payload.Status
	}
	if err := GetDB(c).Save(&item).Error; err != nil {
		return fail(c, http.StatusConflict, "PORTAL_INDEX_CONFLICT", "入口索引已存在或无法保存", nil)
	}
	return ok(c, item)
}

// DeletePortalNasIndex removes only the browser path mapping, not the NAS device.
func DeletePortalNasIndex(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "入口映射编号无效", nil)
	}
	result := GetDB(c).Delete(&domain.PortalNasIndex{}, id)
	if result.Error != nil {
		return fail(c, http.StatusInternalServerError, "DELETE_FAILED", "删除入口映射失败", nil)
	}
	if result.RowsAffected == 0 {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "入口映射不存在", nil)
	}
	return ok(c, map[string]interface{}{"message": "入口映射已删除"})
}

func registerPortalNasIndexRoutes() {
	webserver.ApiGET("/portal-nas-indexes", ListPortalNasIndexes, requireAdmin())
	webserver.ApiPOST("/portal-nas-indexes", CreatePortalNasIndex, requireAdmin())
	webserver.ApiPUT("/portal-nas-indexes/:id", UpdatePortalNasIndex, requireAdmin())
	webserver.ApiDELETE("/portal-nas-indexes/:id", DeletePortalNasIndex, requireAdmin())
}
