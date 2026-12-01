package radiusd

import (
	"context"
	"fmt"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"gorm.io/gorm"
)

// NewUpstreamSecretResolver resolves an upstream credential by its immutable
// database identity and always passes it through the managed secret vault.
func NewUpstreamSecretResolver(db *gorm.DB) func(context.Context, int64) (*domain.RadiusUpstream, string, error) {
	return func(ctx context.Context, id int64) (*domain.RadiusUpstream, string, error) {
		var upstream domain.RadiusUpstream
		if err := db.WithContext(ctx).First(&upstream, id).Error; err != nil {
			return nil, "", fmt.Errorf("upstream %d not found: %w", id, err)
		}
		vault, err := secretvault.New(db)
		if err != nil {
			return nil, "", err
		}
		secret, err := secretvault.ResolveConfigured(ctx, vault, upstream.Secret, domain.SecretTypeUpstreamRADIUS)
		if err != nil {
			return nil, "", err
		}
		return &upstream, secret, nil
	}
}
