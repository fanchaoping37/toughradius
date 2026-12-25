// Package subscriberauth exposes the user system's server-side subscriber
// authentication boundary. Callers receive identity metadata, never credentials.
package subscriberauth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/talkincode/toughradius/v9/internal/credential"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
)

var (
	// ErrInvalidCredentials is returned for unknown, disabled, or password-mismatched subscribers.
	ErrInvalidCredentials = errors.New("subscriber credentials are invalid")
	// ErrPasswordMismatch indicates that the current subscriber password did not match.
	ErrPasswordMismatch = errors.New("subscriber current password does not match")
	// ErrPasswordUnchanged indicates that the requested new password equals the current password.
	ErrPasswordUnchanged = errors.New("subscriber password is unchanged")
	// ErrConcurrentPasswordChange indicates that another request changed the password first.
	ErrConcurrentPasswordChange = errors.New("subscriber password changed concurrently")
	// ErrUnavailable indicates that the user system cannot verify or update credentials.
	ErrUnavailable = errors.New("subscriber authentication service is unavailable")
)

// Identity is the minimum subscriber identity returned after successful verification.
type Identity struct {
	UserID   int64  `json:"user_id,string"`
	Username string `json:"username"`
	Status   string `json:"status"`
}

// Service verifies subscriber credentials using the user system's managed credential store.
type Service struct {
	db          *gorm.DB
	credentials *credential.Manager
}

// New creates a subscriber authentication service backed by the user system database.
func New(db *gorm.DB) (*Service, error) {
	if db == nil {
		return nil, ErrUnavailable
	}
	manager, err := credential.New(db)
	if err != nil {
		return nil, ErrUnavailable
	}
	return &Service{db: db, credentials: manager}, nil
}

// VerifyPassword verifies a subscriber without exposing password storage to its caller.
// Unknown users, disabled users, and password mismatches share one public error.
func (s *Service) VerifyPassword(ctx context.Context, username, password string) (Identity, error) {
	username = strings.TrimSpace(username)
	if s == nil || s.db == nil || s.credentials == nil {
		return Identity{}, ErrUnavailable
	}
	if username == "" || password == "" {
		return Identity{}, ErrInvalidCredentials
	}

	var user domain.RadiusUser
	err := s.db.WithContext(ctx).
		Select("id", "username", "status", "password_secret_ref").
		Where("username = ?", username).
		First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Identity{}, ErrInvalidCredentials
	}
	if err != nil {
		return Identity{}, ErrUnavailable
	}
	if user.Status != "enabled" || !s.credentials.VerifyPassword(ctx, &user, password) {
		return Identity{}, ErrInvalidCredentials
	}
	return Identity{UserID: user.ID, Username: user.Username, Status: user.Status}, nil
}

// ChangePassword verifies the current password and updates the managed subscriber
// credential within the user system. Authorization is anchored to a stable user ID.
func (s *Service) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword, actor, sourceIP string) error {
	if s == nil || s.db == nil || userID <= 0 || currentPassword == "" || newPassword == "" {
		return ErrUnavailable
	}
	if currentPassword == newPassword {
		return ErrPasswordUnchanged
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user domain.RadiusUser
		if err := tx.Where("id = ?", userID).First(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) { return ErrInvalidCredentials }
			return ErrUnavailable
		}
		if user.Status != "enabled" { return ErrInvalidCredentials }
		manager, err := credential.New(tx)
		if err != nil { return ErrUnavailable }
		if !manager.VerifyPassword(ctx, &user, currentPassword) { return ErrPasswordMismatch }
		record, err := manager.SetPasswordWithRef(ctx, user.ID, user.PasswordSecretRef, newPassword, actor, sourceIP)
		if err != nil { return ErrUnavailable }
		result := tx.Model(&domain.RadiusUser{}).
			Where("id = ? AND password = ? AND password_secret_ref = ?", user.ID, user.Password, user.PasswordSecretRef).
			Updates(map[string]interface{}{
				"password_hash": "", "password_secret_ref": record.SecretRef,
				"password": "", "updated_at": time.Now().UTC(),
			})
		if result.Error != nil { return ErrUnavailable }
		if result.RowsAffected != 1 { return ErrConcurrentPasswordChange }
		return nil
	})
}
