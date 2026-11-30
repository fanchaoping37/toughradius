package secretvault

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
)

func testProvider(t *testing.T) *Provider {
	t.Helper()
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	t.Setenv(EnvMasterKeys, "1:"+key)
	t.Setenv(EnvMasterKey, "")
	t.Setenv(EnvRequireManaged, "false")

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "secrets.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&domain.CredentialSecret{}, &domain.CredentialSecretAudit{}))

	provider, err := New(db)
	require.NoError(t, err)
	return provider
}

func TestSecretVaultStoreResolveRotateAndAudit(t *testing.T) {
	p := testProvider(t)
	ctx := context.Background()

	version, fp, err := p.Store(ctx, domain.SecretTypeNASRADIUS, "campus-nas-1", "first-secret", "tester", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, 1, version)

	var row domain.CredentialSecret
	require.NoError(t, p.db.Where("ref = ? AND status = ?", "campus-nas-1", StatusActive).First(&row).Error)
	assert.NotContains(t, string(row.Ciphertext), "first-secret")
	assert.NotContains(t, row.Fingerprint, "first-secret")

	value, gotVersion, err := p.Resolve(ctx, domain.SecretTypeNASRADIUS, "campus-nas-1")
	require.NoError(t, err)
	assert.Equal(t, "first-secret", value)
	assert.Equal(t, 1, gotVersion)

	version, _, err = p.Store(ctx, domain.SecretTypeNASRADIUS, "campus-nas-1", "second-secret", "tester", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, 2, version)
	value, gotVersion, err = p.Resolve(ctx, domain.SecretTypeNASRADIUS, "campus-nas-1")
	require.NoError(t, err)
	assert.Equal(t, "second-secret", value)
	assert.Equal(t, 2, gotVersion)

	audit, err := p.Audit(ctx, domain.SecretTypeNASRADIUS, "campus-nas-1")
	require.NoError(t, err)
	require.Len(t, audit, 2)
	assert.Equal(t, "ROTATE", audit[0].Action)
	assert.Equal(t, "CREATE", audit[1].Action)
	assert.Equal(t, fp, audit[1].Fingerprint)
}

func TestSecretVaultRejectsTamperingAndCrossTypeReference(t *testing.T) {
	p := testProvider(t)
	ctx := context.Background()
	_, _, err := p.Store(ctx, domain.SecretTypeUpstreamRADIUS, "carrier", "upstream-secret", "tester", "127.0.0.1")
	require.NoError(t, err)

	require.NoError(t, p.db.Model(&domain.CredentialSecret{}).
		Where("ref = ?", "carrier").Update("ciphertext", []byte("tampered")).Error)
	_, _, err = p.Resolve(ctx, domain.SecretTypeUpstreamRADIUS, "carrier")
	assert.ErrorIs(t, err, ErrIntegrityFailed)

	_, err = ResolveConfigured(ctx, p, "secret://PORTAL_NAS/carrier", domain.SecretTypeUpstreamRADIUS)
	assert.ErrorIs(t, err, ErrInvalidType)

	_, err = ResolveConfigured(ctx, p, "secret://RADIUS_UPSTREAM/carrier", domain.SecretTypeUpstreamRADIUS)
	assert.ErrorIs(t, err, ErrIntegrityFailed)
}

func TestSecretVaultRequireManagedRejectsPlaintext(t *testing.T) {
	p := testProvider(t)
	p.requirePlaintext = true
	ctx := context.Background()

	value, err := ResolveConfigured(ctx, p, "plain-secret", domain.SecretTypeWebJWT)
	assert.ErrorIs(t, err, ErrPlaintextDisabled)
	assert.Empty(t, value)

	_, _, err = p.Store(ctx, domain.SecretTypeWebJWT, "web", "managed-secret", "tester", "127.0.0.1")
	require.NoError(t, err)
	value, err = ResolveConfigured(ctx, p, "secret://WEB_JWT/web", domain.SecretTypeWebJWT)
	require.NoError(t, err)
	assert.Equal(t, "managed-secret", value)

	sum := sha256.Sum256([]byte("managed-secret"))
	var gotFingerprint string
	require.NoError(t, p.db.Model(&domain.CredentialSecret{}).
		Where("ref = ?", "web").Pluck("fingerprint", &gotFingerprint).Error)
	assert.Equal(t, hex.EncodeToString(sum[:]), gotFingerprint)
}
