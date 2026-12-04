// Package credential owns subscriber password hashing and reversible storage
// required by RADIUS challenge/response methods.
package credential

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
)

var ErrCredentialUnavailable = errors.New("subscriber credential is unavailable")

type Manager struct {
	db    *gorm.DB
	vault *secretvault.Provider
}

type PasswordRecord struct {
	Hash      string
	SecretRef string
}

func New(db *gorm.DB) (*Manager, error) {
	vault, err := secretvault.New(db)
	if err != nil {
		return nil, err
	}
	return &Manager{db: db, vault: vault}, nil
}

// SetPassword creates a bcrypt verifier for PAP and an AES-GCM protected
// recoverable copy for CHAP/MS-CHAP. The secret reference is immutable per
// password version, so a failed DB update cannot invalidate the previous one.
func (m *Manager) SetPassword(ctx context.Context, userID int64, password, actor, sourceIP string) (PasswordRecord, error) {
	if m == nil || m.db == nil || m.vault == nil || userID <= 0 || password == "" {
		return PasswordRecord{}, ErrCredentialUnavailable
	}
	hash, err := common.HashPassword(password)
	if err != nil {
		return PasswordRecord{}, err
	}
	sum := sha256.Sum256([]byte(hash))
	ref := "radius-user-" + strconv.FormatInt(userID, 10) + "-" + hex.EncodeToString(sum[:8])
	if _, _, err := m.vault.Store(ctx, domain.SecretTypeRadiusUserPassword, ref, password, actor, sourceIP); err != nil {
		return PasswordRecord{}, err
	}
	return PasswordRecord{Hash: hash, SecretRef: ref}, nil
}

// ResolvePassword returns the clear credential only to protocol validators
// that mathematically require it (CHAP/MS-CHAP). Callers must never log it.
func (m *Manager) ResolvePassword(ctx context.Context, user *domain.RadiusUser) (string, error) {
	if user == nil {
		return "", ErrCredentialUnavailable
	}
	if user.PasswordHash == "" {
		if user.Password != "" { // read-only compatibility during rolling migration
			return user.Password, nil
		}
		return "", ErrCredentialUnavailable
	}
	if user.PasswordSecretRef == "" || m == nil || m.vault == nil {
		return "", ErrCredentialUnavailable
	}
	value, _, err := m.vault.Resolve(ctx, domain.SecretTypeRadiusUserPassword, user.PasswordSecretRef)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrCredentialUnavailable, err)
	}
	return value, nil
}

// VerifyPassword verifies PAP and Portal password-change requests without
// decrypting the recoverable CHAP credential.
func (m *Manager) VerifyPassword(user *domain.RadiusUser, candidate string) bool {
	if user == nil || candidate == "" {
		return false
	}
	if user.PasswordHash != "" {
		return common.VerifyPassword(candidate, user.PasswordHash)
	}
	return user.Password != "" && common.ConstantTimeEquals(candidate, user.Password)
}

// MigrateLegacyPasswords converts all legacy cleartext subscriber credentials.
// The caller must run this after schema migration and before serving requests.
// It intentionally fails startup when legacy credentials exist but the
// encryption master key is unavailable; it never silently keeps plaintext.
func MigrateLegacyPasswords(ctx context.Context, db *gorm.DB) error {
	var inconsistent int64
	if err := db.WithContext(ctx).Model(&domain.RadiusUser{}).
		Where("(password_hash <> '' AND password_secret_ref = '') OR (password_hash = '' AND password_secret_ref <> '')").
		Count(&inconsistent).Error; err != nil {
		return err
	}
	if inconsistent > 0 {
		return fmt.Errorf("found %d subscriber credentials with incomplete hash/vault metadata", inconsistent)
	}
	var count int64
	if err := db.WithContext(ctx).Model(&domain.RadiusUser{}).Where("password <> ''").Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	manager, err := New(db)
	if err != nil {
		return err
	}
	if !manager.vault.Available() {
		return secretvault.ErrNoMasterKey
	}
	var users []domain.RadiusUser
	return db.WithContext(ctx).Where("password <> ''").FindInBatches(&users, 100, func(tx *gorm.DB, batch int) error {
		for i := range users {
			user := &users[i]
			record, err := manager.SetPassword(ctx, user.ID, user.Password, "system:credential-migration", "")
			if err != nil {
				return fmt.Errorf("migrate subscriber credential id=%d: %w", user.ID, err)
			}
			result := db.WithContext(ctx).Model(&domain.RadiusUser{}).
				Where("id = ? AND password = ?", user.ID, user.Password).
				Updates(map[string]interface{}{
					"password_hash": record.Hash, "password_secret_ref": record.SecretRef,
					"password": "", "updated_at": time.Now().UTC(),
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("migrate subscriber credential id=%d: concurrent update", user.ID)
			}
		}
		return nil
	}).Error
}
