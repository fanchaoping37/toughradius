package app

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/license"
)

// VerifyInstalledLicense re-verifies the active license on demand. It never
// caches a "valid" decision: every call re-checks signature, expiry and
// revocation so an expired or revoked license cannot keep a running process
// unrestricted after midnight or after an admin revokes it.
func (a *Application) VerifyInstalledLicense(feature string) error {
	key := licenseKeyFromEnv()
	if strings.TrimSpace(key) == "" {
		return license.ErrNoSignKey
	}
	var row domain.License
	if err := a.gormDB.Where("status = ?", "active").Order("id DESC").First(&row).Error; err != nil {
		return license.ErrMissing
	}
	var nodes int64
	_ = a.gormDB.Model(&domain.NetNode{}).Count(&nodes).Error
	var p license.Payload
	var err error
	if feature == "" {
		p, err = license.Validate(key, row.PayloadJSON, row.Signature, row.Status, int(nodes), time.Now())
	} else {
		p, err = license.RequireFeature(key, row.PayloadJSON, row.Signature, row.Status, int(nodes), time.Now(), feature)
	}
	if err != nil {
		return err
	}
	_ = a.gormDB.Model(&row).Update("last_check", time.Now()).Error
	_ = p
	return nil
}

// EnforceLicenseAtStartup implements the strict commercial gate. It is opt-in
// via TOUGHRADIUS_LICENSE_REQUIRED=true so development and upgrades without a
// license key are not bricked; when enabled, any missing/invalid/expired
// license fails startup (fail-closed).
func (a *Application) EnforceLicenseAtStartup() error {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("TOUGHRADIUS_LICENSE_REQUIRED")), "true") {
		return nil
	}
	if err := a.VerifyInstalledLicense(""); err != nil {
		return fmt.Errorf("license enforcement failed: %w", err)
	}
	return nil
}

func licenseKeyFromEnv() string {
	if v := strings.TrimSpace(os.Getenv("TOUGHRADIUS_LICENSE_KEY")); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv("TOUGHRADIUS_LICENSE_SIGNING_KEY"))
}
