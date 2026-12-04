// Package secretvault implements managed shared-secret storage with SM4-GCM (and legacy AES-GCM decryption)
// integrity, versioned rotation and an append-only audit ledger.
//
// It intentionally does not pretend to be an external KMS/HSM. The master key
// ring is supplied through the environment; a production deployment can add a
// remote provider without changing the domain tables or API contract.
package secretvault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"github.com/emmansun/gmsm/sm3"
	"github.com/emmansun/gmsm/sm4"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	// EnvMasterKeys accepts "version:base64key,version:base64key".
	EnvMasterKeys = "TOUGHRADIUS_SECRET_MASTER_KEYS"
	// EnvMasterKey is the single-key fallback with version 1.
	EnvMasterKey = "TOUGHRADIUS_SECRET_MASTER_KEY"
	// EnvRequireManaged requires a master key at startup when set to true; runtime resolvers always reject plaintext.
	EnvRequireManaged = "TOUGHRADIUS_REQUIRE_MANAGED_SECRETS"

	AlgorithmSM4GCM     = "SM4-128-GCM"
	AlgorithmAES256GCM = "AES-256-GCM" // legacy decrypt-only
	StatusActive       = "active"
	StatusRetired      = "retired"
	ReferencePrefix    = "secret://"
)

var (
	ErrNoMasterKey       = errors.New("secretvault: no master key configured")
	ErrInvalidMasterKey  = errors.New("secretvault: invalid master key")
	ErrInvalidType       = errors.New("secretvault: invalid secret type")
	ErrInvalidReference  = errors.New("secretvault: invalid secret reference")
	ErrSecretNotFound    = errors.New("secretvault: secret not found")
	ErrPlaintextDisabled = errors.New("secretvault: plaintext secrets are disabled")
	ErrIntegrityFailed   = errors.New("secretvault: ciphertext integrity check failed")
	ErrKeyVersionMissing = errors.New("secretvault: master key version not found")
)

var validTypes = map[string]bool{
	domain.SecretTypeNASRADIUS:        true,
	domain.SecretTypeUpstreamRADIUS:   true,
	domain.SecretTypePortalNAS:        true,
	domain.SecretTypePortalMACTrigger: true,
	domain.SecretTypeWebJWT:           true,
	domain.SecretTypeRadiusUserPassword: true,
	domain.SecretTypePPPoEPassword: true,
	domain.SecretTypeOpenAPI:          true,
	domain.SecretTypeLDAPBindPassword: true,
	domain.SecretTypeWebhookHMAC: true,
}

// Provider stores and resolves managed secrets.
type Provider struct {
	db               *gorm.DB
	keys             map[int][]byte
	requirePlaintext bool
}

// New builds a provider from the environment. A missing key ring is not an
// initialization error by itself, but every managed reference resolution and
// Store call fails closed until the required key version is available. Runtime
// protocol resolvers never accept plaintext fallback.
func New(db *gorm.DB) (*Provider, error) {
	keys, err := loadKeyRing()
	if err != nil {
		return nil, err
	}
	requireManaged := strings.EqualFold(strings.TrimSpace(os.Getenv(EnvRequireManaged)), "true")
	if requireManaged && len(keys) == 0 {
		return nil, ErrNoMasterKey
	}
	return &Provider{
		db:               db,
		keys:             keys,
		requirePlaintext: requireManaged,
	}, nil
}

func loadKeyRing() (map[int][]byte, error) {
	keys := make(map[int][]byte)
	combined := strings.TrimSpace(os.Getenv(EnvMasterKeys))
	if combined != "" {
		for _, item := range strings.Split(combined, ",") {
			parts := strings.SplitN(strings.TrimSpace(item), ":", 2)
			if len(parts) != 2 {
				return nil, fmt.Errorf("%w: malformed key ring entry", ErrInvalidMasterKey)
			}
			version, err := strconv.Atoi(strings.TrimSpace(parts[0]))
			if err != nil || version <= 0 {
				return nil, fmt.Errorf("%w: invalid key version", ErrInvalidMasterKey)
			}
			key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(parts[1]))
			if err != nil || len(key) != 32 {
				return nil, fmt.Errorf("%w: version %d must be base64 of 32 bytes", ErrInvalidMasterKey, version)
			}
			keys[version] = key
		}
	}
	if single := strings.TrimSpace(os.Getenv(EnvMasterKey)); single != "" {
		key, err := base64.StdEncoding.DecodeString(single)
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("%w: %s must be base64 of 32 bytes", ErrInvalidMasterKey, EnvMasterKey)
		}
		if _, exists := keys[1]; !exists {
			keys[1] = key
		}
	}
	return keys, nil
}

// Available reports whether at least one master key is configured.
func (p *Provider) Available() bool {
	return p != nil && len(p.keys) > 0
}

// RequireManaged reports whether startup requires an available master key.
func (p *Provider) RequireManaged() bool {
	return p != nil && p.requirePlaintext
}

func (p *Provider) currentKeyVersion() (int, []byte, error) {
	if p == nil || len(p.keys) == 0 {
		return 0, nil, ErrNoMasterKey
	}
	versions := make([]int, 0, len(p.keys))
	for version := range p.keys {
		versions = append(versions, version)
	}
	sort.Ints(versions)
	latest := versions[len(versions)-1]
	return latest, p.keys[latest], nil
}

func aadFor(secretType, ref string, version int) []byte {
	return []byte(fmt.Sprintf("toughradius/v1/%s/%s/%d", secretType, ref, version))
}

// fingerprint is a keyed SM3-HMAC. A database-only disclosure cannot be
// used to test guessed subscriber or operator passwords offline.
func (p *Provider) fingerprint(secretType string, keyVersion int, plaintext string) string {
	key := p.keys[keyVersion]
	if len(key) == 0 { return "" }
	domain := "ToughRADIUS/secret-fingerprint/" + secretType + "/v1:"
	derived := sm3.Sum(append([]byte(domain+"key:"), key...))
	mac := hmac.New(sm3.New, derived[:])
	_, _ = mac.Write([]byte(domain + "value:"))
	_, _ = mac.Write([]byte(plaintext))
	return hex.EncodeToString(mac.Sum(nil))
}

func legacyFingerprint(secretType string, key []byte, plaintext string) string {
	if secretType == domain.SecretTypeRadiusUserPassword {
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write([]byte(plaintext))
		return hex.EncodeToString(mac.Sum(nil))
	}
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

func (p *Provider) encrypt(secretType, ref string, version int, plaintext string) (nonce, ciphertext []byte, keyVersion int, err error) {
	keyVersion, key, err := p.currentKeyVersion()
	if err != nil {
		return nil, nil, 0, err
	}
	derived := sm3.Sum(append([]byte("ToughRADIUS/SM4-GCM/key/v1:"), key...))
	block, err := sm4.NewCipher(derived[:16])
	if err != nil {
		return nil, nil, 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, 0, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, 0, err
	}
	ciphertext = gcm.Seal(nil, nonce, []byte(plaintext), aadFor(secretType, ref, version))
	return nonce, ciphertext, keyVersion, nil
}

// Store creates or rotates a managed secret and appends an audit entry in the
// same transaction. Only the fingerprint is exposed to callers.
func (p *Provider) Store(ctx context.Context, secretType, ref, plaintext, actor, sourceIP string) (int, string, error) {
	if !validTypes[secretType] {
		return 0, "", ErrInvalidType
	}
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.Contains(ref, "/") {
		return 0, "", ErrInvalidReference
	}
	if plaintext == "" {
		return 0, "", errors.New("secretvault: plaintext must not be empty")
	}
	if p == nil || p.db == nil {
		return 0, "", ErrNoMasterKey
	}

	now := time.Now().UTC()
	version := 1
	action := "CREATE"
	result := domain.CredentialSecret{}
	err := p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current domain.CredentialSecret
		err := tx.Where("type = ? AND ref = ? AND status = ?", secretType, ref, StatusActive).First(&current).Error
		switch {
		case err == nil:
			version = current.Version + 1
			action = "ROTATE"
			if err := tx.Model(&domain.CredentialSecret{}).Where("id = ?", current.ID).
				Update("status", StatusRetired).Error; err != nil {
				return err
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
		default:
			return err
		}

		nonce, ciphertext, keyVersion, err := p.encrypt(secretType, ref, version, plaintext)
		if err != nil {
			return err
		}
		print := p.fingerprint(secretType, keyVersion, plaintext)
		result = domain.CredentialSecret{
			Type:        secretType,
			Ref:         ref,
			Version:     version,
			KeyVersion:  keyVersion,
			Algorithm:   AlgorithmSM4GCM,
			Nonce:       nonce,
			Ciphertext:  ciphertext,
			Fingerprint: print,
			Status:      StatusActive,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		return tx.Create(&domain.CredentialSecretAudit{
			Type:        secretType,
			Ref:         ref,
			Action:      action,
			FromVersion: version - 1,
			ToVersion:   version,
			Fingerprint: print,
			Actor:       actor,
			SourceIP:    sourceIP,
			CreatedAt:   now,
		}).Error
	})
	if err != nil {
		return 0, "", err
	}
	return version, result.Fingerprint, nil
}

// Resolve decrypts the active version of a managed secret.
func (p *Provider) Resolve(ctx context.Context, secretType, ref string) (string, int, error) {
	if !validTypes[secretType] {
		return "", 0, ErrInvalidType
	}
	if p == nil || p.db == nil {
		return "", 0, ErrSecretNotFound
	}
	var row domain.CredentialSecret
	if err := p.db.WithContext(ctx).
		Where("type = ? AND ref = ? AND status = ?", secretType, ref, StatusActive).
		First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", 0, ErrSecretNotFound
		}
		return "", 0, err
	}
	key, ok := p.keys[row.KeyVersion]
	if !ok || len(key) != 32 {
		return "", 0, ErrKeyVersionMissing
	}
	var block cipher.Block
	switch row.Algorithm {
	case AlgorithmSM4GCM:
		derived := sm3.Sum(append([]byte("ToughRADIUS/SM4-GCM/key/v1:"), key...))
		block, err = sm4.NewCipher(derived[:16])
	case AlgorithmAES256GCM: // decrypt records written before the SM4 migration
		block, err = aes.NewCipher(key)
	default:
		return "", 0, fmt.Errorf("secretvault: unsupported algorithm %q", row.Algorithm)
	}
	if err != nil {
		return "", 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", 0, err
	}
	if len(row.Nonce) != gcm.NonceSize() {
		return "", 0, ErrIntegrityFailed
	}
	plaintext, err := gcm.Open(nil, row.Nonce, row.Ciphertext, aadFor(secretType, ref, row.Version))
	if err != nil {
		zap.L().Warn("managed secret integrity failure",
			zap.String("type", secretType),
			zap.String("ref", ref),
			zap.Int("version", row.Version))
		return "", 0, ErrIntegrityFailed
	}
	fingerprint := p.fingerprint(secretType, row.KeyVersion, string(plaintext))
	if !hmac.Equal([]byte(fingerprint), []byte(row.Fingerprint)) {
		// Existing AES-GCM rows used SHA-256 (or HMAC-SHA256 for subscriber
		// passwords). Accept that legacy digest only while decrypting legacy
		// ciphertext; the next write rotates it to SM4-GCM + HMAC-SM3.
		if row.Algorithm != AlgorithmAES256GCM ||
			!hmac.Equal([]byte(legacyFingerprint(secretType, key, string(plaintext))), []byte(row.Fingerprint)) {
			return "", 0, ErrIntegrityFailed
		}
	}
	return string(plaintext), row.Version, nil
}

// ValidateRecord authenticates an encrypted backup record without importing it.
// Restore paths call this before writing ciphertext into the live credential table.
func (p *Provider) ValidateRecord(row domain.CredentialSecret) error {
	if !validTypes[row.Type] || strings.TrimSpace(row.Ref) == "" || strings.Contains(row.Ref, "/") || row.Version <= 0 {
		return ErrInvalidReference
	}
	if row.Status != StatusActive && row.Status != StatusRetired {
		return fmt.Errorf("secretvault: invalid record status %q", row.Status)
	}
	if p == nil {
		return ErrNoMasterKey
	}
	key, ok := p.keys[row.KeyVersion]
	if !ok || len(key) != 32 {
		return ErrKeyVersionMissing
	}
	var block cipher.Block
	var err error
	switch row.Algorithm {
	case AlgorithmSM4GCM:
		derived := sm3.Sum(append([]byte("ToughRADIUS/SM4-GCM/key/v1:"), key...))
		block, err = sm4.NewCipher(derived[:16])
	case AlgorithmAES256GCM:
		block, err = aes.NewCipher(key)
	default:
		return fmt.Errorf("secretvault: unsupported algorithm %q", row.Algorithm)
	}
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	if len(row.Nonce) != gcm.NonceSize() {
		return ErrIntegrityFailed
	}
	plaintext, err := gcm.Open(nil, row.Nonce, row.Ciphertext, aadFor(row.Type, row.Ref, row.Version))
	if err != nil {
		return ErrIntegrityFailed
	}
	fingerprint := p.fingerprint(row.Type, row.KeyVersion, string(plaintext))
	if hmac.Equal([]byte(fingerprint), []byte(row.Fingerprint)) {
		return nil
	}
	if row.Algorithm == AlgorithmAES256GCM &&
		hmac.Equal([]byte(legacyFingerprint(row.Type, key, string(plaintext))), []byte(row.Fingerprint)) {
		return nil
	}
	return ErrIntegrityFailed
}

// SecretInfo is the metadata-only representation returned by the API.
type SecretInfo struct {
	Type        string `json:"type"`
	Ref         string `json:"ref"`
	Version     int    `json:"version"`
	KeyVersion  int    `json:"key_version"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
	Status      string `json:"status"`
}

// List returns secret metadata only; ciphertext and plaintext never leave the
// vault.
func (p *Provider) List(ctx context.Context) ([]SecretInfo, error) {
	if p == nil || p.db == nil {
		return nil, ErrSecretNotFound
	}
	var rows []domain.CredentialSecret
	if err := p.db.WithContext(ctx).Where("status = ?", StatusActive).
		Order("type ASC, ref ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	infos := make([]SecretInfo, 0, len(rows))
	for _, row := range rows {
		infos = append(infos, SecretInfo{
			Type:        row.Type,
			Ref:         row.Ref,
			Version:     row.Version,
			KeyVersion:  row.KeyVersion,
			Algorithm:   row.Algorithm,
			Fingerprint: row.Fingerprint,
			Status:      row.Status,
		})
	}
	return infos, nil
}

// Audit returns the lifecycle ledger for one secret.
func (p *Provider) Audit(ctx context.Context, secretType, ref string) ([]domain.CredentialSecretAudit, error) {
	if !validTypes[secretType] {
		return nil, ErrInvalidType
	}
	if p == nil || p.db == nil {
		return nil, ErrSecretNotFound
	}
	var rows []domain.CredentialSecretAudit
	if err := p.db.WithContext(ctx).
		Where("type = ? AND ref = ?", secretType, ref).
		Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// Reference builds the string used in NAS/upstream/Portal/Web configuration.
func Reference(secretType, ref string) (string, error) {
	if !validTypes[secretType] {
		return "", ErrInvalidType
	}
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.Contains(ref, "/") {
		return "", ErrInvalidReference
	}
	return ReferencePrefix + secretType + "/" + ref, nil
}

// ParseReference parses secret://TYPE/ref.
func ParseReference(value string) (secretType, ref string, ok bool) {
	if !strings.HasPrefix(value, ReferencePrefix) {
		return "", "", false
	}
	parts := strings.SplitN(strings.TrimPrefix(value, ReferencePrefix), "/", 2)
	if len(parts) != 2 || !validTypes[parts[0]] || parts[1] == "" || strings.Contains(parts[1], "/") {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// ResolveConfigured resolves a typed managed reference. Runtime protocol paths
// never accept legacy plaintext: startup migration must convert legacy rows
// before listeners start, so an unexpected cleartext value fails closed.
func ResolveConfigured(ctx context.Context, p *Provider, configured, expectedType string) (string, error) {
	configured = strings.TrimSpace(configured)
	if configured == "" {
		return "", errors.New("secretvault: empty secret")
	}
	secretType, ref, ok := ParseReference(configured)
	if !ok {
		return "", ErrPlaintextDisabled
	}
	if secretType != expectedType {
		return "", fmt.Errorf("%w: expected %s, got %s", ErrInvalidType, expectedType, secretType)
	}
	value, _, err := p.Resolve(ctx, secretType, ref)
	return value, err
}
