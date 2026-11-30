package domain

import "time"

// RadiusAuthDedup is the durable RFC 5080 §2.2.2 response cache for one
// Access-Request. The row is claimed atomically before the authentication
// pipeline runs so a retransmitted packet cannot execute external side effects
// twice (upstream proxy, rate limiting, binding updates, replicate mirrors).
//
// ResponseMaterial is the wire material of the response with the request
// authenticator still in the header. Replaying re-encodes it so the response
// authenticator remains valid without persisting UDP/TLS resources.
// Credentials are never stored in this table.
type RadiusAuthDedup struct {
	DedupKey             string    `gorm:"primaryKey" json:"dedup_key"`
	Code                 int       `json:"code"`
	Identifier           int       `json:"identifier"`
	RequestAuthenticator string    `json:"request_authenticator"`
	ResponseMaterial     []byte    `json:"response_material"`
	CreatedAt            time.Time `gorm:"index" json:"created_at"`
	ExpiresAt            time.Time `gorm:"index" json:"expires_at"`
}

// TableName specifies the authentication response cache table name.
func (RadiusAuthDedup) TableName() string { return "radius_auth_dedup" }
