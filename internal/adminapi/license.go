package adminapi

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/license"
	"github.com/talkincode/toughradius/v9/internal/webserver"
)

// License API stores only signed license metadata. The signing key is read
// from the deployment environment and never returned by any endpoint.

func licenseKey() string {
	if v := strings.TrimSpace(os.Getenv("TOUGHRADIUS_LICENSE_KEY")); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("TOUGHRADIUS_LICENSE_SIGNING_KEY"))
}

func currentLicense(c echo.Context) (*domain.License, error) {
	var row domain.License
	err := GetDB(c).Where("status = ?", "active").Order("id DESC").First(&row).Error
	return &row, err
}

// GetLicense returns license status plus a live validation result. Signature,
// features and expiry are re-verified on every read so a revoked or expired
// license cannot be hidden by a cached "active" row.
func GetLicense(c echo.Context) error {
	row, err := currentLicense(c)
	if err != nil {
		return fail(c, http.StatusNotFound, "NO_LICENSE", "No license installed", nil)
	}
	var payload license.Payload
	status := "invalid"
	validated := false
	p, vErr := license.Validate(licenseKey(), payloadJSONOf(row), row.Signature, row.Status, 0, time.Now())
	if vErr == nil {
		payload = p
		status = "valid"
		validated = true
	}
	return ok(c, map[string]interface{}{
		"id": row.ID, "license_key": row.LicenseKey, "customer": row.Customer,
		"features": payload.Features, "max_nodes": payload.MaxNodes,
		"issued_at": row.IssuedAt, "expires_at": row.ExpiresAt,
		"status": row.Status, "validation": status, "validated": validated,
	})
}

func payloadJSONOf(row *domain.License) string {
	// The canonical signed payload is persisted separately so validation can
	// rebuild the exact bytes the vendor tool signed.
	return row.PayloadJSON
}

func InstallLicense(c echo.Context) error {
	var req struct {
		LicenseKey string `json:"license_key"`
		Customer   string `json:"customer"`
		Payload    string `json:"payload"`
		Features   string `json:"features"`
		MaxNodes   int    `json:"max_nodes"`
		IssuedAt   int64  `json:"issued_at"`
		ExpiresAt  int64  `json:"expires_at"`
		Signature  string `json:"signature"`
	}
	if err := c.Bind(&req); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", err.Error())
	}
	payload := strings.TrimSpace(req.Payload)
	if payload == "" {
		// Fall back to reconstructing the canonical payload from discrete fields.
		p := license.Payload{
			Customer: req.Customer, MaxNodes: req.MaxNodes,
			IssuedAt: req.IssuedAt, ExpiresAt: req.ExpiresAt,
		}
		for _, f := range strings.Split(req.Features, ",") {
			if f = strings.TrimSpace(f); f != "" {
				p.Features = append(p.Features, f)
			}
		}
		b, err := license.PayloadJSON(p)
		if err != nil {
			return fail(c, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid payload", err.Error())
		}
		payload = b
	}
	p, err := license.Validate(licenseKey(), payload, strings.TrimSpace(req.Signature), "active", 0, time.Now())
	if err != nil {
		return fail(c, http.StatusBadRequest, "LICENSE_REJECTED", "License validation failed", err.Error())
	}
	if req.LicenseKey == "" {
		return fail(c, http.StatusBadRequest, "INVALID_LICENSE_KEY", "license_key is required", nil)
	}
	features, _ := license.PayloadJSON(p)
	row := &domain.License{
		LicenseKey: req.LicenseKey, Customer: p.Customer, Features: features,
		MaxNodes: p.MaxNodes, Signature: req.Signature, Status: "active",
		IssuedAt: time.Unix(p.IssuedAt, 0), ExpiresAt: time.Unix(p.ExpiresAt, 0),
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	// Persist the canonical signed payload so validation can rebuild the exact
	// bytes originally signed by the vendor tool.
	row.PayloadJSON = payload
	if err := GetDB(c).Create(row).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to store license", err.Error())
	}
	return ok(c, map[string]interface{}{"id": row.ID, "customer": p.Customer, "status": "valid"})
}

func RevokeLicense(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "id must be an integer", nil)
	}
	if err := GetDB(c).Model(&domain.License{}).Where("id = ?", id).Update("status", "revoked").Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to revoke license", err.Error())
	}
	return ok(c, map[string]interface{}{"id": id, "status": "revoked"})
}

func ListLicenses(c echo.Context) error {
	var rows []domain.License
	if err := GetDB(c).Order("id DESC").Limit(50).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list licenses", err.Error())
	}
	for i := range rows {
		rows[i].Signature = ""
	}
	return ok(c, rows)
}

func registerLicenseRoutes() {
	webserver.ApiGET("/system/license", GetLicense, requireAdmin())
	webserver.ApiGET("/system/licenses", ListLicenses, requireAdmin())
	webserver.ApiPOST("/system/license", InstallLicense, requireAdmin())
	webserver.ApiPOST("/system/licenses/:id/revoke", RevokeLicense, requireAdmin())
}
