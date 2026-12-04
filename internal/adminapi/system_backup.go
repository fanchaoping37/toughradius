package adminapi

import (
	"encoding/json"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
	"errors"
	"gorm.io/gorm/clause"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"github.com/talkincode/toughradius/v9/pkg/common"
)

// backupVersion identifies the backup payload schema.
const backupVersion = "9.1"

// supportedBackupMajor is the only schema major version restoreSystem accepts.
const supportedBackupMajor = "9"

// maxRestoreRecords caps the number of records accepted per table on restore,
// bounding the work a single (potentially malicious) payload can trigger.
const maxRestoreRecords = 100000

// SystemBackup is the on-disk JSON snapshot exchanged by backupSystem and
// restoreSystem.
//
// The payload is versioned by Version and contains the core configuration
// tables that define runtime behavior (nodes, NAS, profiles, users, configs,
// operators, and managed certificates). The snapshot intentionally preserves
// primary keys so restore can upsert records deterministically.
//
// Sensitive data notice: the payload includes encrypted SecretVault ciphertext,
// credential references, administrator password hashes, and certificate private
// keys. No decrypted RADIUS/LDAP/NAS/PPPoE/OpenAPI/Webhook password is exported.
// The file must still be protected at rest and in transit; restore requires the
// same SecretVault master-key ring.
type SystemBackup struct {
	// Version is the backup schema version in "major.minor" form.
	Version string `json:"version"`
	// CreatedAt is the server timestamp when the backup was generated.
	CreatedAt time.Time `json:"created_at"`
	// Nodes stores exported network node definitions.
	Nodes []domain.NetNode `json:"nodes"`
	// Nas stores exported NAS device records.
	Nas []domain.NetNas `json:"nas"`
	// Profiles stores exported RADIUS profile definitions.
	Profiles []domain.RadiusProfile `json:"profiles"`
	// Users stores exported RADIUS user records.
	Users []domain.RadiusUser `json:"users"`
	// Configs stores exported dynamic system configuration items.
	Configs []domain.SysConfig `json:"configs"`
	// Operators stores exported admin operator accounts.
	Operators []domain.SysOpr `json:"operators"`
	// Certs stores exported managed certificates (sys_cert), including their
	// PEM private keys, so certificate-based EAP (EAP-TLS/PEAP/TTLS) keeps
	// working after a restore. Restores older backups without this field
	// simply skip the table.
	Certs []SystemBackupCert `json:"certs,omitempty"`
	Upstreams []domain.RadiusUpstream `json:"upstreams,omitempty"`
	RealmRoutes []domain.RadiusRealmRoute `json:"realm_routes,omitempty"`
	PortalNas []domain.PortalNas `json:"portal_nas,omitempty"`
	OpenAPICredentials []domain.OpenAPICredential `json:"openapi_credentials,omitempty"`
	WebhookSubscriptions []domain.WebhookSubscription `json:"webhook_subscriptions,omitempty"`
	SecretRefs []SystemBackupSecretRef `json:"secret_refs,omitempty"`
	Secrets []SystemBackupSecret `json:"credential_secrets,omitempty"`
	SecretAudits []domain.CredentialSecretAudit `json:"credential_secret_audits,omitempty"`
}

// SystemBackupSecretRef restores a hidden model field without exposing it in
// ordinary model JSON or management API responses.
type SystemBackupSecretRef struct {
	Entity string `json:"entity"`
	ID int64 `json:"id,string"`
	Type string `json:"type"`
	Ref string `json:"ref"`
}

// SystemBackupSecret contains only authenticated ciphertext, never plaintext.
// Backups must be protected as sensitive artifacts and restored with the same
// SecretVault master-key ring.
type SystemBackupSecret struct {
	Type string `json:"type"`
	Ref string `json:"ref"`
	Version int `json:"version"`
	KeyVersion int `json:"key_version"`
	Algorithm string `json:"algorithm"`
	Nonce string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	Fingerprint string `json:"fingerprint"`
	Status string `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func backupSecret(row domain.CredentialSecret) SystemBackupSecret {
	return SystemBackupSecret{
		Type: row.Type, Ref: row.Ref, Version: row.Version, KeyVersion: row.KeyVersion,
		Algorithm: row.Algorithm, Nonce: base64.StdEncoding.EncodeToString(row.Nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(row.Ciphertext), Fingerprint: row.Fingerprint,
		Status: row.Status, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (s SystemBackupSecret) domainRecord() (domain.CredentialSecret, error) {
	nonce, err := base64.StdEncoding.DecodeString(s.Nonce)
	if err != nil { return domain.CredentialSecret{}, fmt.Errorf("invalid secret nonce encoding") }
	ciphertext, err := base64.StdEncoding.DecodeString(s.Ciphertext)
	if err != nil { return domain.CredentialSecret{}, fmt.Errorf("invalid secret ciphertext encoding") }
	return domain.CredentialSecret{
		Type: s.Type, Ref: s.Ref, Version: s.Version, KeyVersion: s.KeyVersion,
		Algorithm: s.Algorithm, Nonce: nonce, Ciphertext: ciphertext,
		Fingerprint: s.Fingerprint, Status: s.Status, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}, nil
}

// SystemBackupCert is the backup serialization of a domain.SysCert record.
//
// domain.SysCert deliberately hides PrivateKey from the REST API via json:"-",
// so marshaling SysCert directly would silently drop key material and a
// restored server certificate would be unusable for EAP-TLS/PEAP/TTLS. This
// wrapper re-exposes the private key for the access-controlled backup payload,
// which is already treated as a secret (it carries user passwords and operator
// hashes). The list/detail certificate APIs remain unaffected and never
// disclose the key.
type SystemBackupCert struct {
	domain.SysCert
	// PrivateKey is the PEM-encoded private key of the certificate, exported
	// only inside backups.
	PrivateKey string `json:"private_key,omitempty"`
}

// newSystemBackupCert wraps a SysCert for backup export, copying the private
// key into the serializable field.
func newSystemBackupCert(cert domain.SysCert) SystemBackupCert {
	return SystemBackupCert{SysCert: cert, PrivateKey: cert.PrivateKey}
}

// toSysCert converts a backup record back into the domain model for restore,
// moving the private key into the persisted (API-hidden) field.
func (b SystemBackupCert) toSysCert() domain.SysCert {
	cert := b.SysCert
	cert.PrivateKey = b.PrivateKey
	return cert
}

func registerSystemBackupRoutes() {
	webserver.ApiGET("/system/backup", backupSystem, requireAdmin())
	webserver.ApiPOST("/system/restore", restoreSystem, requireAdmin())
}

// backupSystem exports the core configuration tables as a downloadable JSON file.
// A copy is also written to the configured backup directory when available.
//
// SECURITY: the payload includes encrypted SecretVault ciphertext and PEM
// certificate private keys. Export is super-operator-only, and the downloaded
// file plus the on-disk copy must be handled as sensitive backup artifacts.
func backupSystem(c echo.Context) error {
	current, err := resolveOperatorFromContext(c)
	if err != nil {
		return fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required", nil)
	}
	if !strings.EqualFold(current.Level, LevelSuper) {
		return fail(c, http.StatusForbidden, "PERMISSION_DENIED", "Only super operators may export a full system backup", nil)
	}
	db := GetDB(c)

	backup := SystemBackup{
		Version:   backupVersion,
		CreatedAt: time.Now(),
	}

	if err := db.Find(&backup.Nodes).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export nodes", err.Error())
	}
	if err := db.Find(&backup.Nas).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export NAS", err.Error())
	}
	if err := db.Find(&backup.Profiles).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export profiles", err.Error())
	}
	if err := db.Find(&backup.Users).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export users", err.Error())
	}
	if err := db.Find(&backup.Configs).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export configs", err.Error())
	}
	if err := db.Find(&backup.Operators).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export operators", err.Error())
	}
	// Export related records and all managed encrypted records so a restore
	// can reattach references without ever serializing plaintext credentials.
	if err := db.Find(&backup.Upstreams).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export RADIUS upstreams", err.Error())
	}
	if err := db.Find(&backup.RealmRoutes).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export RADIUS realm routes", err.Error())
	}
	if err := db.Find(&backup.PortalNas).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export Portal NAS", err.Error())
	}
	if err := db.Find(&backup.OpenAPICredentials).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export OpenAPI credentials", err.Error())
	}
	if err := db.Find(&backup.WebhookSubscriptions).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export webhook subscriptions", err.Error())
	}
	addRef := func(entity string, id int64, configured, expectedType string) error {
		if configured == "" { return nil }
		secretType, ref, ok := secretvault.ParseReference(configured)
		if !ok { return fmt.Errorf("%s id=%d contains a non-managed credential; startup migration is required", entity, id) }
		if secretType != expectedType { return fmt.Errorf("%s id=%d has an unexpected SecretVault type", entity, id) }
		backup.SecretRefs = append(backup.SecretRefs, SystemBackupSecretRef{Entity: entity, ID: id, Type: secretType, Ref: ref})
		return nil
	}
	for i := range backup.Nas {
		if err := addRef("nas", backup.Nas[i].ID, backup.Nas[i].Secret, domain.SecretTypeNASRADIUS); err != nil {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: unmanaged NAS credential", err.Error())
		}
	}
	for i := range backup.Upstreams {
		if err := addRef("upstream", backup.Upstreams[i].ID, backup.Upstreams[i].Secret, domain.SecretTypeUpstreamRADIUS); err != nil {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: unmanaged upstream credential", err.Error())
		}
	}
	for i := range backup.RealmRoutes {
		if err := addRef("realm_route", backup.RealmRoutes[i].ID, backup.RealmRoutes[i].MappedPassword, domain.SecretTypePPPoEPassword); err != nil {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: unmanaged PPPoE credential", err.Error())
		}
	}
	for i := range backup.Users {
		if backup.Users[i].Password != "" {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: unmanaged subscriber credential", nil)
		}
		if err := addRef("radius_user", backup.Users[i].ID, backup.Users[i].PasswordSecretRef, domain.SecretTypeRadiusUserPassword); err != nil {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: invalid subscriber credential reference", err.Error())
		}
	}
	for i := range backup.PortalNas {
		if err := addRef("portal_nas", backup.PortalNas[i].ID, backup.PortalNas[i].Secret, domain.SecretTypePortalNAS); err != nil {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: unmanaged legacy Portal credential", err.Error())
		}
	}
	for i := range backup.OpenAPICredentials {
		row := backup.OpenAPICredentials[i]
		if row.SecretRef != "" {
			configured, refErr := secretvault.Reference(domain.SecretTypeOpenAPI, row.SecretRef)
			if refErr != nil {
				return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: invalid OpenAPI credential reference", nil)
			}
			if err := addRef("openapi", row.ID, configured, domain.SecretTypeOpenAPI); err != nil {
				return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: unmanaged OpenAPI credential", err.Error())
			}
		}
	}
	for i := range backup.WebhookSubscriptions {
		if err := addRef("webhook", backup.WebhookSubscriptions[i].ID, backup.WebhookSubscriptions[i].Secret, domain.SecretTypeWebhookHMAC); err != nil {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: unmanaged webhook signing credential", err.Error())
		}
	}
	for i := range backup.Configs {
		if backup.Configs[i].Value == "" { continue }
		if secretType, ref, ok := secretvault.ParseReference(backup.Configs[i].Value); ok {
			backup.SecretRefs = append(backup.SecretRefs, SystemBackupSecretRef{
				Entity: "sys_config:" + backup.Configs[i].Type + "/" + backup.Configs[i].Name,
				ID: backup.Configs[i].ID, Type: secretType, Ref: ref,
			})
			backup.Configs[i].Value = ""
		} else if backup.Configs[i].Type == "ldap" && backup.Configs[i].Name == "SearchBindPassword" {
			return fail(c, http.StatusConflict, "LEGACY_SECRET", "Backup refused: LDAP Search Bind credential is not managed", nil)
		}
	}
	var secretRows []domain.CredentialSecret
	if err := db.Find(&secretRows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export managed credentials", err.Error())
	}
	vault, err := secretvault.New(db)
	if err != nil { return fail(c, http.StatusInternalServerError, "SECRET_VAULT_ERROR", "SecretVault unavailable", nil) }
	for _, row := range secretRows {
		if err := vault.ValidateRecord(row); err != nil {
			return fail(c, http.StatusConflict, "SECRET_VAULT_INVALID", "Backup refused: a managed credential cannot be authenticated", err.Error())
		}
		backup.Secrets = append(backup.Secrets, backupSecret(row))
	}
	if err := db.Order("id ASC").Find(&backup.SecretAudits).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export credential audit history", err.Error())
	}

	var certs []domain.SysCert
	if err := db.Find(&certs).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export certificates", err.Error())
	}
	for _, cert := range certs {
		backup.Certs = append(backup.Certs, newSystemBackupCert(cert))
	}

	bs, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return fail(c, http.StatusInternalServerError, "ENCODE_ERROR", "Failed to encode backup", err.Error())
	}

	filename := fmt.Sprintf("toughradius-backup-%s.json", backup.CreatedAt.Format("20060102-150405"))

	// Best-effort: persist a copy of the backup to the backup directory.
	if cfg := GetAppContext(c).Config(); cfg != nil {
		if dir := cfg.GetBackupDir(); dir != "" {
			if mkErr := os.MkdirAll(dir, 0750); mkErr == nil {
				_ = os.WriteFile(filepath.Join(dir, filename), bs, 0600) //nolint:errcheck
			}
		}
	}

	c.Response().Header().Set("Content-Disposition", "attachment;filename="+filename)
	return c.JSONBlob(http.StatusOK, bs)
}

// SystemRestoreResult reports how many records restoreSystem upserted into each
// table during a successful restore transaction.
//
// A zero value for a field means either the table was absent from the payload
// or the payload contained no records for that table.
type SystemRestoreResult struct {
	// Nodes is the number of net_node records restored.
	Nodes int `json:"nodes"`
	// Nas is the number of net_nas records restored.
	Nas int `json:"nas"`
	// Profiles is the number of radius_profile records restored.
	Profiles int `json:"profiles"`
	// Users is the number of radius_user records restored.
	Users int `json:"users"`
	// Configs is the number of sys_config records restored.
	Configs int `json:"configs"`
	// Operators is the number of sys_opr records restored.
	Operators int `json:"operators"`
	// Certs is the number of sys_cert records restored.
	Certs int `json:"certs"`
	OpenAPICredentials int `json:"openapi_credentials"`
	WebhookSubscriptions int `json:"webhook_subscriptions"`
	SecretAudits int `json:"credential_secret_audits"`
	RestartRequired bool `json:"restart_required"`
	Upstreams int `json:"upstreams"`
	RealmRoutes int `json:"realm_routes"`
	PortalNas int `json:"portal_nas"`
	Secrets int `json:"credential_secrets"`
}

// restoreSystem imports a previously exported backup file, upserting records
// into the core configuration tables inside a single transaction.
func restoreSystem(c echo.Context) error {
	file, err := c.FormFile("upload")
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_FILE", "Backup file is required", err.Error())
	}
	src, err := file.Open()
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_FILE", "Unable to open backup file", err.Error())
	}
	defer func() { _ = src.Close() }() //nolint:errcheck

	bs, err := io.ReadAll(src)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_FILE", "Unable to read backup file", err.Error())
	}

	var backup SystemBackup
	if err := json.Unmarshal(bs, &backup); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BACKUP", "Invalid backup file format", err.Error())
	}

	// Version 9.0 did not serialize hidden NAS/user credential references or
	// the SecretVault ciphertext set. Refuse restores that would silently create
	// unusable accounts/devices; export a 9.1 backup after upgrading instead.
	if backup.Version == "9.0" && (len(backup.Nas) > 0 || len(backup.Users) > 0) {
		return fail(c, http.StatusConflict, "LEGACY_BACKUP_INCOMPLETE", "Version 9.0 backups do not contain managed NAS/user credentials; restore requires a 9.1 backup", nil)
	}

	// Normalize managed references from pre-9.1 config snapshots. Plaintext
	// LDAP bind credentials are rejected rather than written directly to sys_config.
	for i := range backup.Configs {
		setting := &backup.Configs[i]
		if setting.Value == "" { continue }
		if secretType, ref, ok := secretvault.ParseReference(setting.Value); ok {
			if setting.Type != "ldap" || setting.Name != "SearchBindPassword" || secretType != domain.SecretTypeLDAPBindPassword {
				return fail(c, http.StatusBadRequest, "INVALID_BACKUP_SECRET", "Unsupported managed secret in configuration backup", nil)
			}
			backup.SecretRefs = append(backup.SecretRefs, SystemBackupSecretRef{
				Entity: "sys_config:ldap/SearchBindPassword", ID: setting.ID, Type: secretType, Ref: ref,
			})
			setting.Value = ""
		} else if setting.Type == "ldap" && setting.Name == "SearchBindPassword" {
			return fail(c, http.StatusBadRequest, "PLAINTEXT_SECRET_REJECTED", "Legacy plaintext LDAP credentials must be reconfigured through the SecretVault management path", nil)
		}
	}

	// Strong validation: reject arbitrary, incompatible, or malformed payloads
	// before touching the database.
	if err := validateBackup(&backup); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_BACKUP", "Backup failed validation", err.Error())
	}

	// A full restore can replace NAS/upstream routing, managed credentials,
	// certificate material, and administrator privileges. Match backup export:
	// only a super operator may execute this recovery operation.
	current, err := resolveOperatorFromContext(c)
	if err != nil {
		return fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required", nil)
	}
	if !strings.EqualFold(current.Level, LevelSuper) {
		return fail(c, http.StatusForbidden, "PERMISSION_DENIED",
			"Only super operators may restore a system backup", nil)
	}

	// Decode and authenticate every encrypted record before touching live tables.
	vault, err := secretvault.New(GetDB(c))
	if err != nil { return fail(c, http.StatusInternalServerError, "SECRET_VAULT_ERROR", "SecretVault unavailable", nil) }
	secretRows := make([]domain.CredentialSecret, 0, len(backup.Secrets))
	importedRefs := make(map[string]bool, len(backup.Secrets))
	activeRefs := make(map[string]bool, len(backup.Secrets))
	seenVersions := make(map[string]bool, len(backup.Secrets))
	for i, item := range backup.Secrets {
		row, decodeErr := item.domainRecord()
		if decodeErr != nil { return fail(c, http.StatusBadRequest, "INVALID_SECRET_BACKUP", "Invalid encrypted credential record", fmt.Sprintf("credential_secrets[%d]: %v", i, decodeErr)) }
		if err := vault.ValidateRecord(row); err != nil { return fail(c, http.StatusConflict, "SECRET_KEY_MISMATCH", "Backup credentials cannot be authenticated with the configured master-key ring", nil) }
		key := row.Type + "/" + row.Ref
		versionKey := key + "/" + strconv.Itoa(row.Version)
		if seenVersions[versionKey] {
			return fail(c, http.StatusBadRequest, "DUPLICATE_SECRET_VERSION", "Backup contains a duplicate credential version", nil)
		}
		seenVersions[versionKey] = true
		importedRefs[key] = true
		if row.Status == secretvault.StatusActive {
			if activeRefs[key] {
				return fail(c, http.StatusBadRequest, "DUPLICATE_ACTIVE_SECRET", "Backup contains multiple active versions of one credential", nil)
			}
			activeRefs[key] = true
		}
		secretRows = append(secretRows, row)
	}
	for i := range backup.SecretRefs {
		ref := backup.SecretRefs[i]
		key := ref.Type + "/" + ref.Ref
		if importedRefs[key] {
			if !activeRefs[key] {
				return fail(c, http.StatusConflict, "SECRET_REFERENCE_INACTIVE", "Backup credential reference has no active encrypted version", nil)
			}
			continue
		}
		if _, _, err := vault.Resolve(c.Request().Context(), ref.Type, ref.Ref); err != nil {
			return fail(c, http.StatusConflict, "SECRET_REFERENCE_MISSING", "Backup contains a credential reference without an available encrypted record", nil)
		}
	}
	for _, ref := range backup.SecretRefs {
		switch ref.Entity {
		case "nas":
			for i := range backup.Nas { if backup.Nas[i].ID == ref.ID { backup.Nas[i].Secret, _ = secretvault.Reference(ref.Type, ref.Ref) } }
		case "upstream":
			for i := range backup.Upstreams { if backup.Upstreams[i].ID == ref.ID { backup.Upstreams[i].Secret, _ = secretvault.Reference(ref.Type, ref.Ref) } }
		case "realm_route":
			for i := range backup.RealmRoutes { if backup.RealmRoutes[i].ID == ref.ID { backup.RealmRoutes[i].MappedPassword, _ = secretvault.Reference(ref.Type, ref.Ref) } }
		case "radius_user":
			for i := range backup.Users { if backup.Users[i].ID == ref.ID { backup.Users[i].PasswordSecretRef = ref.Ref } }
		case "portal_nas":
			for i := range backup.PortalNas { if backup.PortalNas[i].ID == ref.ID { backup.PortalNas[i].Secret, _ = secretvault.Reference(ref.Type, ref.Ref) } }
		case "openapi":
			for i := range backup.OpenAPICredentials { if backup.OpenAPICredentials[i].ID == ref.ID { backup.OpenAPICredentials[i].SecretRef = ref.Ref } }
		case "webhook":
			for i := range backup.WebhookSubscriptions { if backup.WebhookSubscriptions[i].ID == ref.ID { backup.WebhookSubscriptions[i].Secret, _ = secretvault.Reference(ref.Type, ref.Ref) } }
		default:
			if strings.HasPrefix(ref.Entity, "sys_config:") {
				for i := range backup.Configs {
					want := "sys_config:" + backup.Configs[i].Type + "/" + backup.Configs[i].Name
					if want == ref.Entity { backup.Configs[i].Value, _ = secretvault.Reference(ref.Type, ref.Ref) }
				}
			}
		}
	}

	result := SystemRestoreResult{}
	upsert := clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}

	err = GetDB(c).Transaction(func(tx *gorm.DB) error {
		if len(secretRows) > 0 {
			// The backup is authoritative for each imported type/ref pair. Retire
			// any target-only active version before inserting the source versions.
			rotated := make(map[string]bool)
			for _, row := range secretRows {
				key := row.Type + "/" + row.Ref
				if rotated[key] { continue }
				rotated[key] = true
				if err := tx.Model(&domain.CredentialSecret{}).
					Where("type = ? AND ref = ? AND status = ?", row.Type, row.Ref, secretvault.StatusActive).
					Updates(map[string]interface{}{"status": secretvault.StatusRetired, "updated_at": time.Now().UTC()}).Error; err != nil {
					return err
				}
			}
			if err := tx.Omit("id").Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name:"type"},{Name:"ref"},{Name:"version"}},
				UpdateAll: true,
			}).Create(&secretRows).Error; err != nil { return err }
		}
		for _, audit := range backup.SecretAudits {
			var existing domain.CredentialSecretAudit
			err := tx.Where("type = ? AND ref = ? AND action = ? AND from_version = ? AND to_version = ? AND fingerprint = ? AND created_at = ?",
				audit.Type, audit.Ref, audit.Action, audit.FromVersion, audit.ToVersion, audit.Fingerprint, audit.CreatedAt).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				audit.ID = 0
				if err := tx.Create(&audit).Error; err != nil { return err }
			} else if err != nil { return err }
		}

		if len(backup.Nodes) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.Nodes).Error; err != nil {
				return err
			}
			result.Nodes = len(backup.Nodes)
		}
		if len(backup.Upstreams) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.Upstreams).Error; err != nil { return err }
			result.Upstreams = len(backup.Upstreams)
		}
		if len(backup.RealmRoutes) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.RealmRoutes).Error; err != nil { return err }
			result.RealmRoutes = len(backup.RealmRoutes)
		}
		if len(backup.PortalNas) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.PortalNas).Error; err != nil { return err }
			result.PortalNas = len(backup.PortalNas)
		}
		if len(backup.OpenAPICredentials) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.OpenAPICredentials).Error; err != nil { return err }
			result.OpenAPICredentials = len(backup.OpenAPICredentials)
		}
		if len(backup.WebhookSubscriptions) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.WebhookSubscriptions).Error; err != nil { return err }
			result.WebhookSubscriptions = len(backup.WebhookSubscriptions)
		}
		if len(backup.Nas) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.Nas).Error; err != nil {
				return err
			}
			result.Nas = len(backup.Nas)
		}
		if len(backup.Profiles) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.Profiles).Error; err != nil {
				return err
			}
			result.Profiles = len(backup.Profiles)
		}
		if len(backup.Users) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.Users).Error; err != nil {
				return err
			}
			result.Users = len(backup.Users)
		}
		if len(backup.Configs) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.Configs).Error; err != nil {
				return err
			}
			result.Configs = len(backup.Configs)
		}
		if len(backup.Operators) > 0 {
			if err := tx.Clauses(upsert).Create(&backup.Operators).Error; err != nil {
				return err
			}
			result.Operators = len(backup.Operators)
		}
		if len(backup.Certs) > 0 {
			certs := make([]domain.SysCert, 0, len(backup.Certs))
			for _, bc := range backup.Certs {
				certs = append(certs, bc.toSysCert())
			}
			if err := tx.Clauses(upsert).Create(&certs).Error; err != nil {
				return err
			}
			result.Certs = len(certs)
		}
		result.Secrets = len(secretRows)
		result.SecretAudits = len(backup.SecretAudits)
		result.RestartRequired = true
		return nil
	})
	if err != nil {
		return fail(c, http.StatusInternalServerError, "RESTORE_ERROR", "Failed to restore backup", err.Error())
	}

	return ok(c, result)
}

// validateBackup performs strong, write-free validation of a restore payload.
// It rejects incompatible schema versions, oversized payloads, and records that
// are missing required identifiers or carry invalid enum-like values, ensuring a
// malformed or malicious backup cannot be upserted into the configuration tables.
func validateBackup(b *SystemBackup) error {
	major := b.Version
	if i := strings.IndexByte(major, '.'); i >= 0 {
		major = major[:i]
	}
	if major != supportedBackupMajor {
		return fmt.Errorf("incompatible backup version %q, expected %s.x", b.Version, supportedBackupMajor)
	}

	for name, n := range map[string]int{
		"nodes":     len(b.Nodes),
		"nas":       len(b.Nas),
		"profiles":  len(b.Profiles),
		"users":     len(b.Users),
		"configs":   len(b.Configs),
		"operators": len(b.Operators),
		"certs": len(b.Certs),
		"upstreams": len(b.Upstreams),
		"realm_routes": len(b.RealmRoutes),
		"portal_nas": len(b.PortalNas),
		"openapi_credentials": len(b.OpenAPICredentials),
		"webhook_subscriptions": len(b.WebhookSubscriptions),
		"secret_refs": len(b.SecretRefs),
		"secrets": len(b.Secrets),
		"secret_audits": len(b.SecretAudits),
	} {
		if n > maxRestoreRecords {
			return fmt.Errorf("table %q has %d records, exceeding the limit of %d", name, n, maxRestoreRecords)
		}
	}

	for i := range b.Nodes {
		if b.Nodes[i].ID == 0 || strings.TrimSpace(b.Nodes[i].Name) == "" {
			return fmt.Errorf("nodes[%d]: id and name are required", i)
		}
	}
	for i := range b.Nas {
		if b.Nas[i].ID == 0 || strings.TrimSpace(b.Nas[i].Name) == "" {
			return fmt.Errorf("nas[%d]: id and name are required", i)
		}
		if !isValidStatus(b.Nas[i].Status) {
			return fmt.Errorf("nas[%d]: invalid status %q", i, b.Nas[i].Status)
		}
	}
	for i := range b.Profiles {
		if b.Profiles[i].ID == 0 || strings.TrimSpace(b.Profiles[i].Name) == "" {
			return fmt.Errorf("profiles[%d]: id and name are required", i)
		}
	}
	for i := range b.Users {
		if b.Users[i].ID == 0 || strings.TrimSpace(b.Users[i].Username) == "" {
			return fmt.Errorf("users[%d]: id and username are required", i)
		}
		if !isValidStatus(b.Users[i].Status) {
			return fmt.Errorf("users[%d]: invalid status %q", i, b.Users[i].Status)
		}
	}
	for i := range b.Configs {
		if b.Configs[i].ID == 0 || strings.TrimSpace(b.Configs[i].Name) == "" {
			return fmt.Errorf("configs[%d]: id and name are required", i)
		}
	}
	for i := range b.Operators {
		if b.Operators[i].ID == 0 || strings.TrimSpace(b.Operators[i].Username) == "" {
			return fmt.Errorf("operators[%d]: id and username are required", i)
		}
		if !isValidLevel(b.Operators[i].Level) {
			return fmt.Errorf("operators[%d]: invalid level %q", i, b.Operators[i].Level)
		}
		if !isValidStatus(b.Operators[i].Status) {
			return fmt.Errorf("operators[%d]: invalid status %q", i, b.Operators[i].Status)
		}
	}
	for i := range b.Certs {
		if b.Certs[i].ID == 0 || strings.TrimSpace(b.Certs[i].Name) == "" {
			return fmt.Errorf("certs[%d]: id and name are required", i)
		}
		if !isValidCertType(b.Certs[i].CertType) {
			return fmt.Errorf("certs[%d]: invalid cert_type %q", i, b.Certs[i].CertType)
		}
	}
	for i := range b.Upstreams {
		if b.Upstreams[i].ID == 0 || strings.TrimSpace(b.Upstreams[i].Name) == "" {
			return fmt.Errorf("upstreams[%d]: id and name are required", i)
		}
	}
	for i := range b.RealmRoutes {
		if b.RealmRoutes[i].ID == 0 || strings.TrimSpace(b.RealmRoutes[i].Realm) == "" {
			return fmt.Errorf("realm_routes[%d]: id and realm are required", i)
		}
	}
	for i := range b.PortalNas {
		if b.PortalNas[i].ID == 0 || strings.TrimSpace(b.PortalNas[i].Name) == "" {
			return fmt.Errorf("portal_nas[%d]: id and name are required", i)
		}
	}
	for i := range b.OpenAPICredentials {
		if b.OpenAPICredentials[i].ID == 0 || strings.TrimSpace(b.OpenAPICredentials[i].AppKey) == "" {
			return fmt.Errorf("openapi_credentials[%d]: id and app_key are required", i)
		}
		if b.OpenAPICredentials[i].SecretRef != "" && b.OpenAPICredentials[i].SecretRef != b.OpenAPICredentials[i].AppKey {
			return fmt.Errorf("openapi_credentials[%d]: SecretVault reference must match app_key", i)
		}
	}
	for i := range b.WebhookSubscriptions {
		if b.WebhookSubscriptions[i].ID == 0 || strings.TrimSpace(b.WebhookSubscriptions[i].Name) == "" {
			return fmt.Errorf("webhook_subscriptions[%d]: id and name are required", i)
		}
	}
	for i := range b.Configs {
		if b.Configs[i].Type == "ldap" && b.Configs[i].Name == "SearchBindPassword" && b.Configs[i].Value != "" {
			if _, _, ok := secretvault.ParseReference(b.Configs[i].Value); !ok {
				return secretvault.ErrPlaintextDisabled
			}
		}
	}
	seenRefs := make(map[string]bool, len(b.SecretRefs))
	for i := range b.SecretRefs {
		ref := b.SecretRefs[i]
		if ref.ID <= 0 || ref.Ref == "" {
			return fmt.Errorf("secret_refs[%d]: entity id and reference are required", i)
		}
		encoded, err := secretvault.Reference(ref.Type, ref.Ref)
		if err != nil {
			return fmt.Errorf("secret_refs[%d]: invalid managed reference", i)
		}
		parsed, parsedRef, ok := secretvault.ParseReference(encoded)
		if !ok || parsed != ref.Type || parsedRef != ref.Ref {
			return fmt.Errorf("secret_refs[%d]: invalid managed reference", i)
		}
		expected := map[string]string{
			"nas": domain.SecretTypeNASRADIUS,
			"upstream": domain.SecretTypeUpstreamRADIUS,
			"realm_route": domain.SecretTypePPPoEPassword,
			"radius_user": domain.SecretTypeRadiusUserPassword,
			"portal_nas": domain.SecretTypePortalNAS,
			"openapi": domain.SecretTypeOpenAPI,
			"webhook": domain.SecretTypeWebhookHMAC,
		}
		if want, exists := expected[ref.Entity]; exists && ref.Type != want {
			return fmt.Errorf("secret_refs[%d]: unexpected secret type for %s", i, ref.Entity)
		}
		if strings.HasPrefix(ref.Entity, "sys_config:") {
			if ref.Entity != "sys_config:ldap/SearchBindPassword" || ref.Type != domain.SecretTypeLDAPBindPassword {
				return fmt.Errorf("secret_refs[%d]: unsupported sensitive configuration reference", i)
			}
			found := false
			for _, setting := range b.Configs {
				if setting.Type == "ldap" && setting.Name == "SearchBindPassword" && setting.ID == ref.ID {
					found = true
					break
				}
			}
			if !found { return fmt.Errorf("secret_refs[%d]: configuration target does not exist", i) }
		} else {
			found := false
			switch ref.Entity {
			case "nas":
				for _, row := range b.Nas { if row.ID == ref.ID { found = true; break } }
			case "upstream":
				for _, row := range b.Upstreams { if row.ID == ref.ID { found = true; break } }
			case "realm_route":
				for _, row := range b.RealmRoutes { if row.ID == ref.ID { found = true; break } }
			case "radius_user":
				for _, row := range b.Users { if row.ID == ref.ID { found = true; break } }
			case "portal_nas":
				for _, row := range b.PortalNas { if row.ID == ref.ID { found = true; break } }
			case "openapi":
				for _, row := range b.OpenAPICredentials { if row.ID == ref.ID { found = true; break } }
			case "webhook":
				for _, row := range b.WebhookSubscriptions { if row.ID == ref.ID { found = true; break } }
			default:
				return fmt.Errorf("secret_refs[%d]: unknown entity %q", i, ref.Entity)
			}
			if !found { return fmt.Errorf("secret_refs[%d]: entity record does not exist", i) }
		}
		key := ref.Entity + "/" + fmt.Sprint(ref.ID)
		if seenRefs[key] { return fmt.Errorf("secret_refs[%d]: duplicate entity reference", i) }
		seenRefs[key] = true
	}
	return nil
}


// isValidCertType reports whether t is a recognized managed certificate type,
// matching the values accepted by the certificate admin API.
func isValidCertType(t string) bool {
	switch t {
	case "server", "ca":
		return true
	default:
		return false
	}
}

// isValidStatus reports whether s is an accepted account/device status. An empty
// status is allowed because callers default it elsewhere.
func isValidStatus(s string) bool {
	switch s {
	case "", common.ENABLED, common.DISABLED:
		return true
	default:
		return false
	}
}

// isValidLevel reports whether l is a recognized operator privilege level.
func isValidLevel(l string) bool {
	switch l {
	case LevelSuper, LevelAdmin, LevelOperator:
		return true
	default:
		return false
	}
}
