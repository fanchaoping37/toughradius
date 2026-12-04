package adminapi

import (
	"net/http"
	"encoding/json"
	"strings"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/app"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/webserver"
)

// Config release API: governed draft/publish/rollback over system settings.
// The AppContext is widened via a local interface so the adminapi package does
// not depend on a concrete *app.Application.

type releaseOps interface {
	SnapshotConfig(remark, operator string) (*domain.ConfigRelease, error)
	PublishConfig(version int64, operator string) error
	RollbackConfig(version int64, operator string) error
}

func releaseOperator(c echo.Context) string {
	if v := c.QueryParam("operator"); v != "" {
		return v
	}
	return "admin"
}

// redactConfigRelease hides SecretVault references from management API responses.
// The stored release payload remains intact for the server-side publish/rollback path.
func redactConfigRelease(row *domain.ConfigRelease) {
	if row == nil || row.PayloadJSON == "" {
		return
	}
	var entries []struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if json.Unmarshal([]byte(row.PayloadJSON), &entries) != nil {
		row.PayloadJSON = ""
		return
	}
	changed := false
	for i := range entries {
		if (entries[i].Type == "ldap" && entries[i].Name == "SearchBindPassword") ||
			strings.HasPrefix(strings.TrimSpace(entries[i].Value), "secret://") {
			entries[i].Value = ""
			changed = true
		}
	}
	if changed {
		encoded, err := json.Marshal(entries)
		if err != nil {
			row.PayloadJSON = ""
			return
		}
		row.PayloadJSON = string(encoded)
	}
}

func ListConfigReleases(c echo.Context) error {
	page, size := pageParams(c)
	db := GetDB(c)
	var total int64
	if err := db.Model(&domain.ConfigRelease{}).Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count releases", err.Error())
	}
	var rows []domain.ConfigRelease
	if err := db.Order("version DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list releases", err.Error())
	}
	for i := range rows {
		redactConfigRelease(&rows[i])
	}
	return paged(c, rows, total, page, size)
}

func GetConfigRelease(c echo.Context) error {
	version, err := strconv.ParseInt(c.Param("version"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_VERSION", "version must be an integer", nil)
	}
	var row domain.ConfigRelease
	if err := GetDB(c).Where("version = ?", version).First(&row).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Release not found", nil)
	}
	redactConfigRelease(&row)
	return ok(c, row)
}

func CreateConfigRelease(c echo.Context) error {
	ops, okOps := GetAppContext(c).(releaseOps)
	if !okOps {
		return fail(c, http.StatusInternalServerError, "UNSUPPORTED", "config releases not available", nil)
	}
	var req struct {
		Remark   string `json:"remark"`
		Operator string `json:"operator"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	operator := req.Operator
	if operator == "" {
		operator = "admin"
	}
	row, err := ops.SnapshotConfig(req.Remark, operator)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SNAPSHOT_FAILED", "Failed to snapshot config", err.Error())
	}
	redactConfigRelease(row)
	return ok(c, row)
}

func PublishConfigRelease(c echo.Context) error {
	ops, okOps := GetAppContext(c).(releaseOps)
	if !okOps {
		return fail(c, http.StatusInternalServerError, "UNSUPPORTED", "config releases not available", nil)
	}
	version, err := strconv.ParseInt(c.Param("version"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_VERSION", "version must be an integer", nil)
	}
	if err := ops.PublishConfig(version, releaseOperator(c)); err != nil {
		return fail(c, http.StatusBadRequest, "PUBLISH_FAILED", "Failed to publish release", err.Error())
	}
	return ok(c, map[string]interface{}{"version": version, "status": "published"})
}

func RollbackConfigRelease(c echo.Context) error {
	ops, okOps := GetAppContext(c).(releaseOps)
	if !okOps {
		return fail(c, http.StatusInternalServerError, "UNSUPPORTED", "config releases not available", nil)
	}
	version, err := strconv.ParseInt(c.Param("version"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_VERSION", "version must be an integer", nil)
	}
	if err := ops.RollbackConfig(version, releaseOperator(c)); err != nil {
		return fail(c, http.StatusBadRequest, "ROLLBACK_FAILED", "Failed to rollback release", err.Error())
	}
	return ok(c, map[string]interface{}{"rolled_back_to": version})
}

func registerConfigReleaseRoutes() {
	webserver.ApiGET("/system/config/releases", ListConfigReleases, requireAdmin())
	webserver.ApiGET("/system/config/releases/:version", GetConfigRelease, requireAdmin())
	webserver.ApiPOST("/system/config/releases", CreateConfigRelease, requireAdmin())
	webserver.ApiPOST("/system/config/releases/:version/publish", PublishConfigRelease, requireAdmin())
	webserver.ApiPOST("/system/config/releases/:version/rollback", RollbackConfigRelease, requireAdmin())
}

// Compile-time guard: Application must satisfy the release operations.
var _ releaseOps = (*app.Application)(nil)
