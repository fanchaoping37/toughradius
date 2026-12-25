// Package subscriberauth exposes the user system's server-side subscriber
// authentication boundary. Callers receive identity metadata, never credentials.
package subscriberauth

import (
	"context"
	"errors"
	"strings"

	"github.com/talkincode/toughradius/v9/internal/credential"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
)

var (
	// ErrInvalidCredentials is returned for unknown, disabled, or password-mismatched subscribers.
	ErrInvalidCredentials = errors.New("subscriber credentials are invalid")
	// ErrUnavailable indicates that the user system cannot verify credentials.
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
