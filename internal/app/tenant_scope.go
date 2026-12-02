package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// schemaVersion is bumped whenever domain.Tables gains a model or changes a
// column. It is recorded in sys_schema_migration so an operator can tell which
// generation a deployment is on without reading source control.
const schemaVersion int64 = 1

func (a *Application) recordSchemaMigration() error {
	var count int64
	if err := a.gormDB.Model(&domain.SchemaMigration{}).Where("version = ?", schemaVersion).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("v%d:%d", schemaVersion, len(domain.Tables))))
	return a.gormDB.Create(&domain.SchemaMigration{
		Version: schemaVersion, Name: fmt.Sprintf("schema-v%d", schemaVersion),
		Checksum: hex.EncodeToString(digest[:]), AppliedAt: time.Now(),
	}).Error
}

// TenantScope returns a GORM scope that restricts a query to one tenant.
// Applying it is the caller's responsibility: the current data plane has not
// been fully converted, so this helper is the building block for the gradual
// rollout of mandatory isolation rather than a claim that isolation is active.
func TenantScope(tenantID int64) func(*gorm.DB) *gorm.DB {
	if tenantID <= 0 {
		tenantID = 1
	}
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("tenant_id = ?", tenantID)
	}
}

// EnsureDefaultTenant creates the reserved default tenant (ID=1) so existing
// installations, whose rows carry tenant_id=0/1, keep resolving to a single
// tenant. It is idempotent and runs after schema migration.
func (a *Application) EnsureDefaultTenant() error {
	var count int64
	if err := a.gormDB.Model(&domain.Tenant{}).Where("id = ?", 1).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	row := &domain.Tenant{
		ID: 1, Code: "default", Name: "Default Tenant", Status: "active",
		Remark:    "reserved tenant for existing installations",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := a.gormDB.Create(row).Error; err != nil {
		return err
	}
	zap.L().Info("default tenant created")
	return nil
}
