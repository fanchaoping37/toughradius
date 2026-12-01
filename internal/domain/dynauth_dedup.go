package domain

import "time"

// RadiusDynAuthDedup stores the short-lived RFC 5176 DAS duplicate-request
// journal. It records response bytes so retransmissions never repeat a session
// side effect, including after a process restart or on another instance.
type RadiusDynAuthDedup struct {
	ID int64 `gorm:"primaryKey" json:"id,string"`
	DedupKey string `gorm:"uniqueIndex;size:128" json:"-"`
	SourceEndpoint string `gorm:"size:128;index" json:"-"`
	Identifier int `json:"-"`
	RequestCode int `json:"-"`
	RequestAuthenticator []byte `json:"-"`
	Status string `gorm:"index;size:20" json:"-"` // processing | done
	ResponsePacket []byte `json:"-"`
	ExpiresAt time.Time `gorm:"index" json:"-"`
	CreatedAt time.Time `gorm:"index" json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (RadiusDynAuthDedup) TableName() string { return "radius_dynauth_dedup" }
