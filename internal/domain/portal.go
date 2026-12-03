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
	Secret    string    `json:"secret,omitempty" form:"secret"`        // legacy field retained for compatibility; unused by Portal V2
	LoginPath string    `json:"login_path" form:"login_path"`      // hosted login page path, e.g. /indexv1
	Status    string    `gorm:"index" json:"status" form:"status"` // enabled | disabled
	Remark    string    `json:"remark" form:"remark"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the Portal NAS table name.
func (PortalNas) TableName() string { return "portal_nas" }

// PortalMacBinding records terminal MAC context observed after a successful
// Portal Web login. It is retained for Portal-side administration and history;
// Type 48 MAC binding lookups use RadiusUser.MacAddr as their sole authority.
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
