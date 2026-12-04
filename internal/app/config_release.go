package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"context"
	"strings"
	"fmt"
	"sort"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Config release turns the previous "save takes effect immediately" model into
// a governed workflow: draft captures a validated snapshot, publish applies
// every key in one DB transaction and reloads, rollback re-applies an earlier
// published snapshot. Existing CRUD endpoints are unchanged, so upgrades do
// not break operators that still edit settings directly.

type configEntry struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// validateManagedConfigEntries prevents release import/publish/rollback from
// bypassing the dedicated credential write path. LDAP bind values must already
// be typed SecretVault references and must resolve before any settings change.
func validateManagedConfigEntries(db *gorm.DB, entries []configEntry) error {
	var vault *secretvault.Provider
	for _, entry := range entries {
		if entry.Type != "ldap" || entry.Name != "SearchBindPassword" || strings.TrimSpace(entry.Value) == "" {
			continue
		}
		secretType, ref, ok := secretvault.ParseReference(entry.Value)
		if !ok {
			return secretvault.ErrPlaintextDisabled
		}
		if secretType != domain.SecretTypeLDAPBindPassword {
			return secretvault.ErrInvalidType
		}
		if vault == nil {
			var err error
			vault, err = secretvault.New(db)
			if err != nil {
				return err
			}
		}
		if _, _, err := vault.Resolve(context.Background(), secretType, ref); err != nil {
			return fmt.Errorf("LDAP Search Bind SecretVault reference is unavailable: %w", err)
		}
	}
	return nil
}

func releaseChecksum(entries []configEntry) string {
	h := sha256.New()
	for _, e := range entries {
		_, _ = fmt.Fprintf(h, "%s.%s=%s\n", e.Type, e.Name, e.Value)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SnapshotConfig creates a draft release from the current effective settings.
// Every key is validated against its registered schema before capture.
func (a *Application) SnapshotConfig(remark, operator string) (*domain.ConfigRelease, error) {
	cm := a.ConfigMgr()
	if cm == nil {
		return nil, fmt.Errorf("config manager unavailable")
	}
	rows := []configEntry{}
	var stored []domain.SysConfig
	if err := a.gormDB.Order("type ASC, name ASC").Find(&stored).Error; err != nil {
		return nil, err
	}
	for _, row := range stored {
		if err := cm.ValidateValue(row.Type, row.Name, row.Value); err != nil {
			return nil, fmt.Errorf("invalid stored config %s.%s: %w", row.Type, row.Name, err)
		}
		rows = append(rows, configEntry{Type: row.Type, Name: row.Name, Value: row.Value})
	}
	if err := validateManagedConfigEntries(a.gormDB, rows); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	var maxVersion int64
	_ = a.gormDB.Model(&domain.ConfigRelease{}).Select("COALESCE(MAX(version),0)").Scan(&maxVersion).Error
	release := &domain.ConfigRelease{
		Version:     maxVersion + 1,
		Status:      "draft",
		PayloadJSON: string(payload),
		Checksum:    releaseChecksum(rows),
		Remark:      remark,
		PublishedBy: operator,
		CreatedAt:   time.Now(),
	}
	if err := a.gormDB.Create(release).Error; err != nil {
		return nil, err
	}
	return release, nil
}

// PublishConfig applies a draft snapshot atomically. Validation happens before
// the transaction so a bad draft cannot leave a partially applied state.
func (a *Application) PublishConfig(version int64, operator string) error {
	cm := a.ConfigMgr()
	if cm == nil {
		return fmt.Errorf("config manager unavailable")
	}
	var release domain.ConfigRelease
	if err := a.gormDB.Where("version = ?", version).First(&release).Error; err != nil {
		return err
	}
	if release.Status != "draft" {
		return fmt.Errorf("release %d is %s, only draft can be published", version, release.Status)
	}
	var entries []configEntry
	if err := json.Unmarshal([]byte(release.PayloadJSON), &entries); err != nil {
		return fmt.Errorf("decode release payload: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Type == entries[j].Type {
			return entries[i].Name < entries[j].Name
		}
		return entries[i].Type < entries[j].Type
	})
	if releaseChecksum(entries) != release.Checksum {
		return fmt.Errorf("release checksum mismatch")
	}
	for _, e := range entries {
		if err := cm.ValidateValue(e.Type, e.Name, e.Value); err != nil {
			return fmt.Errorf("invalid config %s.%s: %w", e.Type, e.Name, err)
		}
	}
	if err := validateManagedConfigEntries(a.gormDB, entries); err != nil {
		return err
	}
	err := a.gormDB.Transaction(func(tx *gorm.DB) error {
		for _, e := range entries {
			var row domain.SysConfig
			err := tx.Where("type = ? AND name = ?", e.Type, e.Name).First(&row).Error
			switch {
			case err == nil:
				row.Value = e.Value
				row.UpdatedAt = time.Now()
				if err := tx.Save(&row).Error; err != nil {
					return err
				}
			case err == gorm.ErrRecordNotFound:
				if err := tx.Create(&domain.SysConfig{
					Type: e.Type, Name: e.Name, Value: e.Value, UpdatedAt: time.Now(),
				}).Error; err != nil {
					return err
				}
			default:
				return err
			}
		}
		return tx.Model(&domain.ConfigRelease{}).Where("id = ? AND status = ?", release.ID, "draft").
			Updates(map[string]interface{}{
				"status": "published", "published_by": operator, "published_at": time.Now(),
			}).Error
	})
	if err != nil {
		return err
	}
	cm.ReloadAll()
	zap.L().Info("config release published", zap.Int64("version", version), zap.String("operator", operator))
	return nil
}

// RollbackConfig re-applies the payload of an earlier published release as a
// new published version, keeping the audit trail append-only.
func (a *Application) RollbackConfig(version int64, operator string) error {
	cm := a.ConfigMgr()
	if cm == nil {
		return fmt.Errorf("config manager unavailable")
	}
	var target domain.ConfigRelease
	if err := a.gormDB.Where("version = ? AND status = ?", version, "published").First(&target).Error; err != nil {
		return fmt.Errorf("cannot rollback to version %d: %w", version, err)
	}
	var entries []configEntry
	if err := json.Unmarshal([]byte(target.PayloadJSON), &entries); err != nil {
		return err
	}
	for _, e := range entries {
		if err := cm.ValidateValue(e.Type, e.Name, e.Value); err != nil {
			return fmt.Errorf("invalid config %s.%s: %w", e.Type, e.Name, err)
		}
	}
	if err := validateManagedConfigEntries(a.gormDB, entries); err != nil {
		return err
	}
	var maxVersion int64
	_ = a.gormDB.Model(&domain.ConfigRelease{}).Select("COALESCE(MAX(version),0)").Scan(&maxVersion).Error
	newRelease := &domain.ConfigRelease{
		Version:      maxVersion + 1,
		Status:       "published",
		PayloadJSON:  target.PayloadJSON,
		Checksum:     target.Checksum,
		Remark:       fmt.Sprintf("rollback to v%d", version),
		PublishedBy:  operator,
		PublishedAt:  time.Now(),
		RolledBackTo: version,
		CreatedAt:    time.Now(),
	}
	err := a.gormDB.Transaction(func(tx *gorm.DB) error {
		for _, e := range entries {
			if err := tx.Model(&domain.SysConfig{}).
				Where("type = ? AND name = ?", e.Type, e.Name).
				Updates(map[string]interface{}{"value": e.Value, "updated_at": time.Now()}).Error; err != nil {
				return err
			}
		}
		return tx.Create(newRelease).Error
	})
	if err != nil {
		return err
	}
	// Mark the source release so operators can see it was superseded.
	_ = a.gormDB.Model(&domain.ConfigRelease{}).Where("id = ?", target.ID).
		Update("status", "rolled_back").Error
	cm.ReloadAll()
	zap.L().Info("config rollback applied", zap.Int64("from", version), zap.Int64("to", newRelease.Version))
	return nil
}
