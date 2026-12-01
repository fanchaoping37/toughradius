package radiusd

import (
	"context"
	"fmt"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"gorm.io/gorm"
)

// NewNASSecretResolver builds the retry-time NAS secret resolver for durable
// CoA tasks. It resolves managed secret:// references through the vault, so a
// restart retry signs with the real secret instead of an empty string. It is
// intentionally fail-closed: an unresolvable secret aborts the retry.
func NewNASSecretResolver(db *gorm.DB) func(context.Context, string, string) (string, error) {
	return func(ctx context.Context, addr, identifier string) (string, error) {
		var nas domain.NetNas
		q := db.WithContext(ctx).Where("ipaddr = ?", addr)
		if identifier != "" {
			q = db.WithContext(ctx).Where("ipaddr = ? OR identifier = ?", addr, identifier)
		}
		if err := q.First(&nas).Error; err != nil {
			return "", fmt.Errorf("nas %s not found: %w", addr, err)
		}
		vault, err := secretvault.New(db)
		if err != nil {
			return "", err
		}
		return secretvault.ResolveConfigured(ctx, vault, nas.Secret, domain.SecretTypeNASRADIUS)
	}
}
