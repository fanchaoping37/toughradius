// Package credential owns reversible subscriber credential storage.
package credential

import (
	"context"
		"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
)

var ErrCredentialUnavailable = errors.New("subscriber credential is unavailable")

type Manager struct {
	db *gorm.DB
	vault *secretvault.Provider
}

type PasswordRecord struct { SecretRef string }

func New(db *gorm.DB) (*Manager, error) {
	vault, err := secretvault.New(db)
	if err != nil { return nil, err }
	return &Manager{db: db, vault: vault}, nil
}

// SetPassword stores subscriber credentials as SM4-GCM ciphertext. RADIUS
// PAP/CHAP/MS-CHAP validators resolve this value only inside the auth pipeline.
func (m *Manager) SetPassword(ctx context.Context, userID int64, password, actor, sourceIP string) (PasswordRecord, error) {
	return m.SetPasswordWithRef(ctx, userID, "", password, actor, sourceIP)
}

// SetPasswordWithRef rotates an existing subscriber credential in place when
// a current reference is supplied; SecretVault retires its previous version.
func (m *Manager) SetPasswordWithRef(ctx context.Context, userID int64, currentRef, password, actor, sourceIP string) (PasswordRecord, error) {
	if m == nil || m.db == nil || m.vault == nil || userID <= 0 || password == "" {
		return PasswordRecord{}, ErrCredentialUnavailable
	}
	ref := currentRef
	if ref == "" {
		ref = "radius-user-" + strconv.FormatInt(userID, 10) + "-" + strconv.FormatInt(common.UUIDint64(), 10)
	} else if _, err := secretvault.Reference(domain.SecretTypeRadiusUserPassword, ref); err != nil {
		return PasswordRecord{}, err
	}
	if _, _, err := m.vault.Store(ctx, domain.SecretTypeRadiusUserPassword, ref, password, actor, sourceIP); err != nil {
		return PasswordRecord{}, err
	}
	return PasswordRecord{SecretRef: ref}, nil
}

func (m *Manager) ResolvePassword(ctx context.Context, user *domain.RadiusUser) (string, error) {
	if user == nil { return "", ErrCredentialUnavailable }
	if user.PasswordSecretRef == "" || m == nil || m.vault == nil {
		// Legacy plaintext is accepted only by the startup migration. Runtime
		// authentication must never fall back to a database password column.
		return "", ErrCredentialUnavailable
	}
	value, _, err := m.vault.Resolve(ctx, domain.SecretTypeRadiusUserPassword, user.PasswordSecretRef)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrCredentialUnavailable, err)
	}
	return value, nil
}

func (m *Manager) VerifyPassword(ctx context.Context, user *domain.RadiusUser, candidate string) bool {
	if candidate == "" { return false }
	stored, err := m.ResolvePassword(ctx, user)
	return err == nil && common.ConstantTimeEquals(candidate, stored)
}

// MigrateLegacyPasswords converts both cleartext rows and the incomplete
// bcrypt/AES intermediate format from the first migration attempt. All rows
// are rewritten to SM4-GCM references and the legacy DB password is erased.
func MigrateLegacyPasswords(ctx context.Context, db *gorm.DB) error {
	var users []domain.RadiusUser
	if err := db.WithContext(ctx).
		Where("password <> '' OR password_hash <> '' OR password_secret_ref <> ''").
		Order("id ASC").Find(&users).Error; err != nil { return err }
	var routes []domain.RadiusRealmRoute
	if err := db.WithContext(ctx).Where("mapped_password <> ''").Order("id ASC").Find(&routes).Error; err != nil { return err }
	if len(users) == 0 && len(routes) == 0 { return nil }

	manager, err := New(db)
	if err != nil { return err }
	if !manager.vault.Available() { return secretvault.ErrNoMasterKey }

	for i := range users {
		user := &users[i]
		plaintext := user.Password
		needsMigration := plaintext != ""
		if plaintext == "" && user.PasswordHash != "" && user.PasswordSecretRef == "" {
			return fmt.Errorf("subscriber credential id=%d has a one-way verifier but no recoverable SM4 secret; reset password before startup", user.ID)
		}
		if plaintext == "" && user.PasswordSecretRef != "" {
			var secret domain.CredentialSecret
			if err := db.WithContext(ctx).Where("type = ? AND ref = ? AND status = ?", domain.SecretTypeRadiusUserPassword, user.PasswordSecretRef, secretvault.StatusActive).First(&secret).Error; err != nil {
				return fmt.Errorf("load subscriber credential metadata id=%d: %w", user.ID, err)
			}
			plaintext, _, err = manager.vault.Resolve(ctx, domain.SecretTypeRadiusUserPassword, user.PasswordSecretRef)
			if err != nil { return fmt.Errorf("resolve existing subscriber credential id=%d: %w", user.ID, err) }
			needsMigration = secret.Algorithm != secretvault.AlgorithmSM4GCM || user.PasswordHash != ""
		}
		if !needsMigration { continue }
		if plaintext == "" {
			return fmt.Errorf("subscriber credential id=%d has hash metadata but no recoverable credential; reset password before startup", user.ID)
		}
		record, err := manager.SetPasswordWithRef(ctx, user.ID, user.PasswordSecretRef, plaintext, "system:credential-migration", "")
		if err != nil { return fmt.Errorf("migrate subscriber credential id=%d: %w", user.ID, err) }
		result := db.WithContext(ctx).Model(&domain.RadiusUser{}).Where("id = ?", user.ID).
			Updates(map[string]interface{}{
				"password": "", "password_hash": "", "password_secret_ref": record.SecretRef,
				"updated_at": time.Now().UTC(),
			})
		if result.Error != nil { return result.Error }
		if result.RowsAffected != 1 { return fmt.Errorf("migrate subscriber credential id=%d: row not updated", user.ID) }
	}

	for i := range routes {
		route := &routes[i]
		if strings.HasPrefix(route.MappedPassword, secretvault.ReferencePrefix) {
			typ, ref, ok := secretvault.ParseReference(route.MappedPassword)
			if !ok || typ != domain.SecretTypePPPoEPassword {
				return fmt.Errorf("realm route id=%d has an invalid or unexpected managed secret reference", route.ID)
			}
			plaintext, _, err := manager.vault.Resolve(ctx, typ, ref)
			if err != nil {
				return fmt.Errorf("resolve realm route credential id=%d: %w", route.ID, err)
			}
			var active domain.CredentialSecret
			if err := db.WithContext(ctx).Where("type = ? AND ref = ? AND status = ?", typ, ref, secretvault.StatusActive).First(&active).Error; err != nil {
				return fmt.Errorf("load realm route credential metadata id=%d: %w", route.ID, err)
			}
			if active.Algorithm != secretvault.AlgorithmSM4GCM {
				if _, _, err := manager.vault.Store(ctx, typ, ref, plaintext, "system:legacy-secret-upgrade", ""); err != nil {
					return fmt.Errorf("upgrade realm route credential id=%d: %w", route.ID, err)
				}
			}
			continue
		}
		ref := "realm-route-pppoe-" + strconv.FormatInt(route.ID, 10) + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if _, _, err := manager.vault.Store(ctx, domain.SecretTypePPPoEPassword, ref, route.MappedPassword, "system:credential-migration", ""); err != nil {
			return fmt.Errorf("migrate PPPoE account credential route_id=%d: %w", route.ID, err)
		}
		managedRef, err := secretvault.Reference(domain.SecretTypePPPoEPassword, ref)
		if err != nil { return err }
		result := db.WithContext(ctx).Model(&domain.RadiusRealmRoute{}).Where("id = ?", route.ID).
			Update("mapped_password", managedRef)
		if result.Error != nil { return result.Error }
		if result.RowsAffected != 1 { return fmt.Errorf("migrate PPPoE account credential route_id=%d: row not updated", route.ID) }
	}
	return nil
}
