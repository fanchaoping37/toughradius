package domain

import "time"

// Managed secret types are purpose-separated. NAS/upstream/Portal secrets,
// subscriber credentials and PPPoE operator credentials must never be interchangeable.
const (
	SecretTypeNASRADIUS        = "NAS_RADIUS"
	SecretTypeUpstreamRADIUS   = "RADIUS_UPSTREAM"
	SecretTypePortalNAS        = "PORTAL_NAS"
	SecretTypePortalMACTrigger = "PORTAL_MAC_TRIGGER"
	SecretTypeWebJWT           = "WEB_JWT"
	// SecretTypeOpenAPI is the northbound AppKey secret class. It must not be
	// interchangeable with RADIUS/Portal/Web secrets.
	SecretTypeOpenAPI = "OPEN_API"
	SecretTypeRadiusUserPassword = "RADIUS_USER_PASSWORD"
	SecretTypePPPoEPassword = "PPPOE_ACCOUNT_PASSWORD"
	SecretTypeLDAPBindPassword = "LDAP_BIND_PASSWORD"
	SecretTypeWebhookHMAC = "WEBHOOK_HMAC"
)

// CredentialSecret stores one version of a managed secret. Plaintext is never
// persisted; the ciphertext is SM4-GCM authenticated (legacy AES-GCM records remain decryptable) with type/ref/version as
// associated data, so moving a ciphertext to another secret fails to decrypt.
type CredentialSecret struct {
	ID          int64     `json:"id,string"`
	Type        string    `gorm:"size:32;index" json:"type"`
	Ref         string    `gorm:"size:191;uniqueIndex:idx_credential_secret_type_ref" json:"ref"`
	Version     int       `gorm:"uniqueIndex:idx_credential_secret_type_ref" json:"version"`
	KeyVersion  int       `json:"key_version"`
	Algorithm   string    `gorm:"size:32" json:"algorithm"`
	Nonce       []byte    `json:"-"`
	Ciphertext  []byte    `json:"-"`
	Fingerprint string    `gorm:"size:64" json:"fingerprint"`
	Status      string    `gorm:"size:16;index" json:"status"`
	CreatedAt   time.Time `gorm:"index" json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// TableName specifies the managed credential table name.
func (CredentialSecret) TableName() string { return "credential_secret" }

// CredentialSecretAudit is an append-only secret lifecycle ledger. It never
// contains plaintext or ciphertext, only the fingerprint needed to correlate
// rotations in an incident investigation.
type CredentialSecretAudit struct {
	ID          int64     `json:"id,string"`
	Type        string    `gorm:"size:32;index" json:"type"`
	Ref         string    `gorm:"size:191;index" json:"ref"`
	Action      string    `gorm:"size:16" json:"action"`
	FromVersion int       `json:"from_version"`
	ToVersion   int       `json:"to_version"`
	Fingerprint string    `gorm:"size:64" json:"fingerprint"`
	Actor       string    `gorm:"size:128" json:"actor"`
	SourceIP    string    `gorm:"size:64" json:"source_ip"`
	CreatedAt   time.Time `gorm:"index" json:"created_at"`
}

// TableName specifies the secret audit table name.
func (CredentialSecretAudit) TableName() string { return "credential_secret_audit" }
