package domain

import "time"

// PortalNas is a NAS device that speaks the Huawei / CMCC Portal V2 protocol.
// Portal V2 has no packet-level shared-secret authenticator; the device itself
// sends RADIUS Access-Request packets to ToughRADIUS on UDP 1812.
type PortalNas struct {
	ID        int64     `json:"id,string" form:"id"`
	NodeId    int64     `json:"node_id,string" form:"node_id"`
	Name      string    `json:"name" form:"name"`
	Addr      string    `json:"addr" form:"addr"`                  // device IP or hostname
	Port      int       `json:"port" form:"port"`                  // device Portal port (default 2000)
	Secret    string    `gorm:"column:secret" json:"-" form:"-"` // legacy DB field; never used or exposed by Portal V2
	Status    string    `gorm:"index" json:"status" form:"status"` // enabled | disabled
	Remark    string    `json:"remark" form:"remark"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the Portal NAS table name.
func (PortalNas) TableName() string { return "portal_nas" }

// PortalMacBinding is a legacy administration record retained for historical
// data. Portal Web no longer creates terminal records; Type 48 MAC binding
// lookups use RadiusUser.MacAddr as their sole authority.
type PortalMacBinding struct {
	ID        int64     `json:"id,string" form:"id"`
	MAC       string    `gorm:"index" json:"mac" form:"mac"`
	Username  string    `gorm:"index" json:"username" form:"username"`
	SSID      string    `json:"ssid" form:"ssid"`
	UserIP    string    `json:"user_ip" form:"user_ip"`
	NASAddr   string    `json:"nas_addr" form:"nas_addr"`
	ExpiresAt time.Time `gorm:"index" json:"expires_at"`
	Status    string    `gorm:"index" json:"status" form:"status"` // enabled | disabled
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the Portal MAC binding table name.
func (PortalMacBinding) TableName() string { return "portal_mac_binding" }


// PortalNasIndex maps a stable browser path segment to exactly one Portal NAS.
// The index is globally unique; multiple different indexes may reference one NAS.
type PortalNasIndex struct {
	ID        int64     `json:"id,string" form:"id"`
	Index     string    `gorm:"size:64;uniqueIndex" json:"index" form:"index"`
	NASID     int64     `gorm:"index" json:"nas_id,string" form:"nas_id"`
	Status    string    `gorm:"index" json:"status" form:"status"` // enabled | disabled
	Remark    string    `json:"remark" form:"remark"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the Portal NAS path-index mapping table.
func (PortalNasIndex) TableName() string { return "portal_nas_index" }
