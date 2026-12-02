package adminapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
)

// Managed northbound API credentials. AppSecrets are written to the secret
// vault (type OPEN_API, ref=AppKey); this API only ever returns metadata.
// Environment credentials continue to work and take precedence at auth time.

func ListOpenAPICredentials(c echo.Context) error {
	var rows []domain.OpenAPICredential
	if err := GetDB(c).Order("id DESC").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list credentials", err.Error())
	}
	return ok(c, rows)
}

func CreateOpenAPICredential(c echo.Context) error {
	var req struct {
		AppKey   string `json:"app_key"`
		Secret   string `json:"secret"`
		Remark   string `json:"remark"`
		Operator string `json:"operator"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	req.AppKey = strings.TrimSpace(req.AppKey)
	if req.AppKey == "" || req.Secret == "" {
		return fail(c, http.StatusBadRequest, "MISSING_FIELDS", "app_key and secret are required", nil)
	}
	if strings.Contains(req.AppKey, "/") {
		return fail(c, http.StatusBadRequest, "INVALID_APP_KEY", "app_key must not contain '/'", nil)
	}
	provider, err := secretvault.New(GetDB(c))
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_PROVIDER_FAILED", "Failed to init secret provider", err.Error())
	}
	actor := req.Operator
	if actor == "" {
		actor = "admin"
	}
	if _, _, err := provider.Store(c.Request().Context(), domain.SecretTypeOpenAPI, req.AppKey, req.Secret, actor, c.RealIP()); err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_STORE_FAILED", "Failed to store AppSecret", nil)
	}
	row := &domain.OpenAPICredential{
		ID: common.UUIDint64(), AppKey: req.AppKey, SecretRef: req.AppKey,
		Status: "active", Remark: req.Remark,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := GetDB(c).Create(row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to create credential", err.Error())
	}
	return ok(c, row)
}

func UpdateOpenAPICredential(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "id must be an integer", nil)
	}
	var req struct {
		Status *string `json:"status"`
		Remark *string `json:"remark"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	var row domain.OpenAPICredential
	if err := GetDB(c).First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Credential not found", nil)
	}
	if req.Status != nil {
		status := strings.TrimSpace(*req.Status)
		if status != "active" && status != "disabled" {
			return fail(c, http.StatusBadRequest, "INVALID_STATUS", "status must be active or disabled", nil)
		}
		row.Status = status
	}
	if req.Remark != nil {
		row.Remark = *req.Remark
	}
	row.UpdatedAt = time.Now().UTC()
	if err := GetDB(c).Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "UPDATE_FAILED", "Failed to update credential", err.Error())
	}
	return ok(c, row)
}

func RotateOpenAPICredential(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "id must be an integer", nil)
	}
	var req struct {
		Secret   string `json:"secret"`
		Operator string `json:"operator"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	if req.Secret == "" {
		return fail(c, http.StatusBadRequest, "MISSING_SECRET", "secret is required", nil)
	}
	var row domain.OpenAPICredential
	if err := GetDB(c).First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Credential not found", nil)
	}
	provider, err := secretvault.New(GetDB(c))
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_PROVIDER_FAILED", "Failed to init secret provider", err.Error())
	}
	actor := req.Operator
	if actor == "" {
		actor = "admin"
	}
	version, fingerprint, err := provider.Store(c.Request().Context(), domain.SecretTypeOpenAPI, row.AppKey, req.Secret, actor, c.RealIP())
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SECRET_STORE_FAILED", "Failed to rotate AppSecret", nil)
	}
	row.UpdatedAt = time.Now().UTC()
	_ = GetDB(c).Save(&row).Error
	return ok(c, map[string]interface{}{
		"id": row.ID, "app_key": row.AppKey, "version": version, "fingerprint": fingerprint,
	})
}

func registerOpenAPICredentialRoutes() {
	webserver.ApiGET("/system/openapi/credentials", ListOpenAPICredentials, requireAdmin())
	webserver.ApiPOST("/system/openapi/credentials", CreateOpenAPICredential, requireAdmin())
	webserver.ApiPUT("/system/openapi/credentials/:id", UpdateOpenAPICredential, requireAdmin())
	webserver.ApiPOST("/system/openapi/credentials/:id/rotate", RotateOpenAPICredential, requireAdmin())
}
