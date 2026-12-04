package domain

import "time"

// Tenant is the commercial multi-tenancy root. Every tenant-scoped business
// row carries tenant_id so a GORM scope can enforce isolation instead of the
// previous optional node_id filter. ID 1 is the reserved default tenant used
// to backfill existing installations.
type Tenant struct {
	ID        int64     `json:"id,string" gorm:"primaryKey"`
	Code      string    `json:"code" gorm:"uniqueIndex;size:64"`
	Name      string    `json:"name" gorm:"size:128"`
	Status    string    `json:"status" gorm:"size:16;index"` // active | disabled
	Remark    string    `json:"remark" gorm:"size:255"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Tenant) TableName() string { return "sys_tenant" }

// ConfigRelease is an immutable, versioned snapshot of system settings. A
// draft captures every sys_config row; publishing applies it atomically, and
// rollback re-applies a previously published snapshot. It is the basis for
// change approval and upgrade/rollback auditing.
type ConfigRelease struct {
	ID           int64     `json:"id,string" gorm:"primaryKey"`
	Version      int64     `json:"version,string" gorm:"uniqueIndex"`
	Status       string    `json:"status" gorm:"size:16;index"` // draft | published | rolled_back
	PayloadJSON  string    `json:"payload_json" gorm:"type:text"`
	Checksum     string    `json:"checksum" gorm:"size:64"`
	Remark       string    `json:"remark" gorm:"size:255"`
	PublishedBy  string    `json:"published_by" gorm:"size:64"`
	PublishedAt  time.Time `json:"published_at"`
	RolledBackTo int64     `json:"rolled_back_to,string"`
	CreatedAt    time.Time `json:"created_at"`
}

func (ConfigRelease) TableName() string { return "sys_config_release" }

// License is the offline-signed commercial authorization. Signature covers a
// canonical payload (customer, features, expiry, issued_at, node limit) using
// HMAC-SHA256 with a deployment-injected signing key; the store never holds a
// private key and the API exposes metadata only.
type License struct {
	ID          int64     `json:"id,string" gorm:"primaryKey"`
	LicenseKey  string    `json:"license_key" gorm:"uniqueIndex;size:128"`
	Customer    string    `json:"customer" gorm:"size:128"`
	Features    string    `json:"features" gorm:"size:512"`
	MaxNodes    int       `json:"max_nodes"`
	IssuedAt    time.Time `json:"issued_at"`
	ExpiresAt   time.Time `json:"expires_at" gorm:"index"`
	Signature   string    `json:"signature" gorm:"size:128"`
	PayloadJSON string    `json:"-" gorm:"type:text"`          // canonical signed material, never returned by API
	Status      string    `json:"status" gorm:"size:16;index"` // active | revoked
	LastCheck   time.Time `json:"last_check"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (License) TableName() string { return "sys_license" }

// WebhookSubscription registers an outbound HTTP event sink. Delivery uses
// HMAC-SHA256 in the X-ToughRADIUS-Signature header over the raw request body.
type WebhookSubscription struct {
	ID        int64     `json:"id,string" gorm:"primaryKey"`
	Name      string    `json:"name" gorm:"size:128"`
	URL       string    `json:"url" gorm:"size:512"`
	Events    string    `json:"events" gorm:"size:512"` // comma separated event names or *
	Secret    string    `json:"-" gorm:"size:256"`
	SecretConfigured bool `json:"secret_configured" gorm:"-"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (WebhookSubscription) TableName() string { return "sys_webhook_subscription" }

// WebhookDelivery is the durable audit and retry ledger for one delivery
// attempt batch. EventID deduplicates a logical event across subscriptions.
type WebhookDelivery struct {
	ID             int64     `json:"id,string" gorm:"primaryKey"`
	EventID        string    `json:"event_id" gorm:"index;size:128"`
	SubscriptionID int64     `json:"subscription_id,string" gorm:"index"`
	Event          string    `json:"event" gorm:"size:64;index"`
	Status         string    `json:"status" gorm:"size:16;index"` // pending | delivered | failed | dead
	Attempts       int       `json:"attempts"`
	LastError      string    `json:"last_error" gorm:"size:512"`
	NextRetryAt    time.Time `json:"next_retry_at" gorm:"index"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (WebhookDelivery) TableName() string { return "sys_webhook_delivery" }

// SchemaMigration records an applied ordered migration. It is written in the
// same transaction as the schema change so status cannot drift from reality.
type SchemaMigration struct {
	ID        int64     `json:"id,string" gorm:"primaryKey"`
	Version   int64     `json:"version,string" gorm:"uniqueIndex"`
	Name      string    `json:"name" gorm:"size:128"`
	Checksum  string    `json:"checksum" gorm:"size:64"`
	AppliedAt time.Time `json:"applied_at"`
}

func (SchemaMigration) TableName() string { return "sys_schema_migration" }

// OpenAPICredential is a managed northbound API client. The AppSecret itself
// never lives in this row: it is held by the secret vault under type OPEN_API
// and ref=AppKey, so rotation and audit follow the same governed path as all
// other secret classes. Environment credentials remain valid for backwards
// compatibility and take precedence when present.
type OpenAPICredential struct {
	ID        int64     `json:"id,string" gorm:"primaryKey"`
	AppKey    string    `json:"app_key" gorm:"uniqueIndex;size:128"`
	SecretRef string    `json:"-" gorm:"size:128"`
	Status    string    `json:"status" gorm:"size:16;index"` // active | disabled
	Remark    string    `json:"remark" gorm:"size:255"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (OpenAPICredential) TableName() string { return "sys_openapi_credential" }
