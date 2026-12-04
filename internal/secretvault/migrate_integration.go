package secretvault

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
)

// MigrateLegacyIntegrationSecrets moves legacy integration credentials into
// SecretVault before network listeners start. Database rows retain references;
// plaintext is never copied into runtime caches by this migration.
func MigrateLegacyIntegrationSecrets(ctx context.Context, db *gorm.DB) error {
	if db == nil {
		return errors.New("secretvault: database is unavailable")
	}
	vault, err := New(db)
	if err != nil {
		return err
	}

	var nasRows []domain.NetNas
	if err := db.WithContext(ctx).Where("secret <> ''").Find(&nasRows).Error; err != nil {
		return fmt.Errorf("load NAS credentials: %w", err)
	}
	for _, row := range nasRows {
		if err := migrateField(ctx, db, vault, domain.SecretTypeNASRADIUS, fmt.Sprintf("nas-%d", row.ID), row.Secret,
			func(ref string) error { return db.WithContext(ctx).Model(&domain.NetNas{}).Where("id = ?", row.ID).Update("secret", ref).Error }); err != nil {
			return fmt.Errorf("migrate NAS credential %d: %w", row.ID, err)
		}
	}

	var portalRows []domain.PortalNas
	if err := db.WithContext(ctx).Where("secret <> ''").Find(&portalRows).Error; err != nil {
		return fmt.Errorf("load legacy Portal NAS credentials: %w", err)
	}
	for _, row := range portalRows {
		if err := migrateField(ctx, db, vault, domain.SecretTypePortalNAS, fmt.Sprintf("portal-nas-%d", row.ID), row.Secret,
			func(ref string) error { return db.WithContext(ctx).Model(&domain.PortalNas{}).Where("id = ?", row.ID).Update("secret", ref).Error }); err != nil {
			return fmt.Errorf("migrate legacy Portal NAS credential %d: %w", row.ID, err)
		}
	}

	var upstreamRows []domain.RadiusUpstream
	if err := db.WithContext(ctx).Where("secret <> ''").Find(&upstreamRows).Error; err != nil {
		return fmt.Errorf("load upstream credentials: %w", err)
	}
	for _, row := range upstreamRows {
		if err := migrateField(ctx, db, vault, domain.SecretTypeUpstreamRADIUS, fmt.Sprintf("upstream-%d", row.ID), row.Secret,
			func(ref string) error { return db.WithContext(ctx).Model(&domain.RadiusUpstream{}).Where("id = ?", row.ID).Update("secret", ref).Error }); err != nil {
			return fmt.Errorf("migrate upstream credential %d: %w", row.ID, err)
		}
	}

	var webhookRows []domain.WebhookSubscription
	if err := db.WithContext(ctx).Where("secret <> ''").Find(&webhookRows).Error; err != nil {
		return fmt.Errorf("load webhook signing credentials: %w", err)
	}
	for _, row := range webhookRows {
		if err := migrateField(ctx, db, vault, domain.SecretTypeWebhookHMAC, fmt.Sprintf("webhook-%d", row.ID), row.Secret,
			func(ref string) error { return db.WithContext(ctx).Model(&domain.WebhookSubscription{}).Where("id = ?", row.ID).Update("secret", ref).Error }); err != nil {
			return fmt.Errorf("migrate webhook signing credential %d: %w", row.ID, err)
		}
	}

	var ldapSetting domain.SysConfig
	err = db.WithContext(ctx).Where("type = ? AND name = ?", "ldap", "SearchBindPassword").First(&ldapSetting).Error
	if err == nil && strings.TrimSpace(ldapSetting.Value) != "" {
		if err := migrateField(ctx, db, vault, domain.SecretTypeLDAPBindPassword, "ldap-search-bind", ldapSetting.Value,
			func(ref string) error { return db.WithContext(ctx).Model(&domain.SysConfig{}).Where("id = ?", ldapSetting.ID).Update("value", ref).Error }); err != nil {
			return fmt.Errorf("migrate LDAP search bind credential: %w", err)
		}
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("load LDAP search bind credential: %w", err)
	}

	var openAPIRows []domain.OpenAPICredential
	if err := db.WithContext(ctx).Find(&openAPIRows).Error; err != nil {
		return fmt.Errorf("load OpenAPI credential references: %w", err)
	}
	for _, row := range openAPIRows {
		if row.SecretRef == "" {
			if row.Status == "active" {
				return fmt.Errorf("active OpenAPI credential id=%d has no managed secret reference", row.ID)
			}
			continue
		}
		if row.SecretRef != row.AppKey {
			return fmt.Errorf("OpenAPI credential id=%d has an invalid managed secret reference", row.ID)
		}
		if _, _, err := vault.Resolve(ctx, domain.SecretTypeOpenAPI, row.SecretRef); err != nil {
			return fmt.Errorf("resolve OpenAPI credential id=%d: %w", row.ID, err)
		}
	}

	// Validate every stored version, including credentials not represented by
	// the NAS/LDAP/Realm models (for example OpenAPI client secrets). This makes
	// missing master-key versions and damaged ciphertext a startup failure
	// instead of a delayed authentication/CoA failure.
	var managedRows []domain.CredentialSecret
	if err := db.WithContext(ctx).Find(&managedRows).Error; err != nil {
		return fmt.Errorf("load managed credential records: %w", err)
	}
	activeVersions := make(map[string]int)
	for i := range managedRows {
		if err := vault.ValidateRecord(managedRows[i]); err != nil {
			return fmt.Errorf("validate managed credential type=%s ref=%s version=%d: %w",
				managedRows[i].Type, managedRows[i].Ref, managedRows[i].Version, err)
		}
		if managedRows[i].Status == StatusActive {
			key := managedRows[i].Type + "/" + managedRows[i].Ref
			activeVersions[key]++
			if activeVersions[key] > 1 {
				return fmt.Errorf("multiple active SecretVault versions exist for type=%s ref=%s",
					managedRows[i].Type, managedRows[i].Ref)
			}
		}
	}
	return nil
}

func migrateField(ctx context.Context, db *gorm.DB, vault *Provider, secretType, ref, configured string, persist func(string) error) error {
	if strings.TrimSpace(configured) == "" {
		return nil
	}
	normalized := strings.TrimSpace(configured)
	if strings.HasPrefix(normalized, ReferencePrefix) {
		actualType, actualRef, ok := ParseReference(normalized)
		if !ok {
			return ErrInvalidReference
		}
		if actualType != secretType {
			return fmt.Errorf("secret reference type mismatch: expected %s, got %s", secretType, actualType)
		}
		plaintext, _, err := vault.Resolve(ctx, actualType, actualRef)
		if err != nil {
			return fmt.Errorf("referenced secret is unavailable: %w", err)
		}
		var active domain.CredentialSecret
		if err := db.WithContext(ctx).Where("type = ? AND ref = ? AND status = ?", actualType, actualRef, StatusActive).First(&active).Error; err != nil {
			return fmt.Errorf("load referenced secret metadata: %w", err)
		}
		if active.Algorithm != AlgorithmSM4GCM {
			if _, _, err := vault.Store(ctx, actualType, actualRef, plaintext, "system:legacy-secret-upgrade", ""); err != nil {
				return fmt.Errorf("upgrade legacy secret encryption: %w", err)
			}
		}
		return nil
	}

	// Recover cleanly if a previous startup stored the secret but failed before
	// replacing the legacy row. Reuse an identical active value instead of
	// creating another version on every restart.
	if existing, _, err := vault.Resolve(ctx, secretType, ref); err == nil && existing == configured {
		reference, refErr := Reference(secretType, ref)
		if refErr != nil {
			return refErr
		}
		return persist(reference)
	} else if err != nil && !errors.Is(err, ErrSecretNotFound) {
		return err
	}
	if _, _, err := vault.Store(ctx, secretType, ref, configured, "system:migration", ""); err != nil {
		return err
	}
	reference, err := Reference(secretType, ref)
	if err != nil {
		return err
	}
	return persist(reference)
}
