package adminapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"github.com/talkincode/toughradius/v9/internal/webhook"
	"github.com/talkincode/toughradius/v9/internal/webserver"
)

// ---- Webhook subscriptions and deliveries ----

func ListWebhookSubscriptions(c echo.Context) error {
	page, size := pageParams(c)
	db := GetDB(c)
	var total int64
	if err := db.Model(&domain.WebhookSubscription{}).Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count subscriptions", err.Error())
	}
	var rows []domain.WebhookSubscription
	if err := db.Order("id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list subscriptions", err.Error())
	}
	for i := range rows {
		rows[i].SecretConfigured = rows[i].Secret != ""
		rows[i].Secret = ""
	}
	return paged(c, rows, total, page, size)
}

func CreateWebhookSubscription(c echo.Context) error {
	var req struct {
		Name    string `json:"name"`
		URL     string `json:"url"`
		Events  string `json:"events"`
		Secret  string `json:"secret"`
		Enabled bool   `json:"enabled"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	if req.Name == "" || req.URL == "" || req.Secret == "" {
		return fail(c, http.StatusBadRequest, "MISSING_FIELDS", "name, url and secret are required", nil)
	}
	if req.Events == "" {
		req.Events = "*"
	}
	row := &domain.WebhookSubscription{
		Name: req.Name, URL: req.URL, Events: req.Events,
		Enabled: req.Enabled, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := GetDB(c).Create(row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to create subscription", err.Error())
	}
	secretRef, err := storeManagedSecret(c, domain.SecretTypeWebhookHMAC,
		"webhook-"+strconv.FormatInt(row.ID, 10)+"-"+strconv.FormatInt(common.UUIDint64(), 10), req.Secret)
	if err != nil {
		_ = GetDB(c).Delete(row).Error
		return fail(c, http.StatusInternalServerError, "CREDENTIAL_STORE_FAILED", "Failed to secure webhook signing credential", nil)
	}
	row.Secret = secretRef
	if err := GetDB(c).Model(&domain.WebhookSubscription{}).Where("id = ?", row.ID).Update("secret", secretRef).Error; err != nil {
		_ = GetDB(c).Delete(row).Error
		return fail(c, http.StatusInternalServerError, "CREDENTIAL_STORE_FAILED", "Failed to attach webhook signing credential", nil)
	}
	row.SecretConfigured = true
	row.Secret = ""
	return ok(c, row)
}

func UpdateWebhookSubscription(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "id must be an integer", nil)
	}
	var row domain.WebhookSubscription
	if err := GetDB(c).First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Subscription not found", nil)
	}
	var req struct {
		Name    *string `json:"name"`
		URL     *string `json:"url"`
		Events  *string `json:"events"`
		Secret  *string `json:"secret"`
		Enabled *bool   `json:"enabled"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	if req.Name != nil {
		row.Name = *req.Name
	}
	if req.URL != nil {
		row.URL = *req.URL
	}
	if req.Events != nil {
		row.Events = *req.Events
	}
	if req.Secret != nil && *req.Secret != "" {
		secretRef, storeErr := rotateManagedSecret(c, domain.SecretTypeWebhookHMAC, row.Secret,
			"webhook-"+strconv.FormatInt(row.ID, 10)+"-"+strconv.FormatInt(common.UUIDint64(), 10), *req.Secret)
		if storeErr != nil {
			return fail(c, http.StatusInternalServerError, "CREDENTIAL_STORE_FAILED", "Failed to rotate webhook signing credential", nil)
		}
		row.Secret = secretRef
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	row.UpdatedAt = time.Now()
	if err := GetDB(c).Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to update subscription", err.Error())
	}
	row.SecretConfigured = row.Secret != ""
	row.Secret = ""
	return ok(c, row)
}

func DeleteWebhookSubscription(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "id must be an integer", nil)
	}
	if err := GetDB(c).Delete(&domain.WebhookSubscription{}, id).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to delete subscription", err.Error())
	}
	return ok(c, map[string]interface{}{"id": id})
}

func ListWebhookDeliveries(c echo.Context) error {
	page, size := pageParams(c)
	db := GetDB(c).Model(&domain.WebhookDelivery{})
	if v := c.QueryParam("status"); v != "" {
		db = db.Where("status = ?", v)
	}
	if v := c.QueryParam("event"); v != "" {
		db = db.Where("event = ?", v)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count deliveries", err.Error())
	}
	var rows []domain.WebhookDelivery
	if err := db.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list deliveries", err.Error())
	}
	return paged(c, rows, total, page, size)
}

func RetryWebhookDeliveries(c echo.Context) error {
	d := webhook.New(GetDB(c), nil)
	sent, err := d.RetryFailed(50)
	if err != nil {
		return fail(c, http.StatusInternalServerError, "RETRY_FAILED", "Failed to retry deliveries", err.Error())
	}
	return ok(c, map[string]interface{}{"retried": sent})
}

// EmitTestWebhook sends a probe event to all matching subscriptions so an
// operator can verify signatures and network reachability without waiting for
// a real business event.
func EmitTestWebhook(c echo.Context) error {
	d := webhook.New(GetDB(c), nil)
	event := webhook.Event{
		ID:   "probe-" + strconv.FormatInt(time.Now().UnixNano(), 10),
		Type: "system.probe", OccurredAt: time.Now().UTC(),
		Data: map[string]interface{}{"message": "webhook connectivity test"},
	}
	if err := d.Emit(event); err != nil {
		return fail(c, http.StatusInternalServerError, "EMIT_FAILED", "Failed to emit probe event", err.Error())
	}
	return ok(c, map[string]interface{}{"event_id": event.ID})
}

// ---- Tenants ----

func ListTenants(c echo.Context) error {
	page, size := pageParams(c)
	db := GetDB(c)
	var total int64
	if err := db.Model(&domain.Tenant{}).Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count tenants", err.Error())
	}
	var rows []domain.Tenant
	if err := db.Order("id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list tenants", err.Error())
	}
	return paged(c, rows, total, page, size)
}

func CreateTenant(c echo.Context) error {
	var row domain.Tenant
	if err := c.Bind(&row); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	if row.Code == "" || row.Name == "" {
		return fail(c, http.StatusBadRequest, "MISSING_FIELDS", "code and name are required", nil)
	}
	if row.Status == "" {
		row.Status = "active"
	}
	row.ID = 0
	row.CreatedAt = time.Now()
	row.UpdatedAt = time.Now()
	if err := GetDB(c).Create(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to create tenant", err.Error())
	}
	return ok(c, row)
}

func UpdateTenant(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "id must be an integer", nil)
	}
	if id == 1 {
		return fail(c, http.StatusBadRequest, "DEFAULT_TENANT_IMMUTABLE", "default tenant cannot be modified", nil)
	}
	var row domain.Tenant
	if err := GetDB(c).First(&row, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Tenant not found", nil)
	}
	var req struct {
		Name   *string `json:"name"`
		Status *string `json:"status"`
		Remark *string `json:"remark"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	if req.Name != nil {
		row.Name = *req.Name
	}
	if req.Status != nil {
		row.Status = *req.Status
	}
	if req.Remark != nil {
		row.Remark = *req.Remark
	}
	row.UpdatedAt = time.Now()
	if err := GetDB(c).Save(&row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to update tenant", err.Error())
	}
	return ok(c, row)
}

// ---- Schema migration status ----

func GetMigrationStatus(c echo.Context) error {
	var rows []domain.SchemaMigration
	if err := GetDB(c).Order("version ASC").Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list migrations", err.Error())
	}
	var maxVersion int64
	_ = GetDB(c).Model(&domain.SchemaMigration{}).Select("COALESCE(MAX(version),0)").Scan(&maxVersion).Error
	return ok(c, map[string]interface{}{
		"applied": rows, "current_version": maxVersion,
		"migration_mode": "auto_migrate",
	})
}

// ---- Audit log query ----

func ListOperationLogs(c echo.Context) error {
	page, size := pageParams(c)
	db := GetDB(c).Model(&domain.SysOprLog{})
	if v := c.QueryParam("opr_name"); v != "" {
		db = db.Where("opr_name LIKE ?", "%"+v+"%")
	}
	if v := c.QueryParam("action"); v != "" {
		db = db.Where("opt_action LIKE ?", "%"+v+"%")
	}
	if v := c.QueryParam("from"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			db = db.Where("opt_time >= ?", t.UTC())
		}
	}
	if v := c.QueryParam("to"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			db = db.Where("opt_time < ?", t.UTC())
		}
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count logs", err.Error())
	}
	var rows []domain.SysOprLog
	if err := db.Order("opt_time DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list logs", err.Error())
	}
	return paged(c, rows, total, page, size)
}

func registerOpsRoutes() {
	webserver.ApiGET("/system/webhooks", ListWebhookSubscriptions, requireAdmin())
	webserver.ApiPOST("/system/webhooks", CreateWebhookSubscription, requireAdmin())
	webserver.ApiPUT("/system/webhooks/:id", UpdateWebhookSubscription, requireAdmin())
	webserver.ApiDELETE("/system/webhooks/:id", DeleteWebhookSubscription, requireAdmin())
	webserver.ApiGET("/system/webhook-deliveries", ListWebhookDeliveries, requireAdmin())
	webserver.ApiPOST("/system/webhook-deliveries/retry", RetryWebhookDeliveries, requireAdmin())
	webserver.ApiPOST("/system/webhooks/probe", EmitTestWebhook, requireAdmin())

	webserver.ApiGET("/system/tenants", ListTenants, requireAdmin())
	webserver.ApiPOST("/system/tenants", CreateTenant, requireAdmin())
	webserver.ApiPUT("/system/tenants/:id", UpdateTenant, requireAdmin())

	webserver.ApiGET("/system/migrations", GetMigrationStatus, requireAdmin())
	webserver.ApiGET("/system/operation-logs", ListOperationLogs, requireAdmin())
}
