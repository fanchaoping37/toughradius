package domain

import "time"

// PortalNasIndex binds one public Auth Portal URL path segment to exactly one
// registered Portal NAS. The index is globally unique; a NAS may own many indexes.
type PortalNasIndex struct {
	ID         int64     `json:"id,string" form:"id"`
	Index      string    `gorm:"column:path_index;size:64;uniqueIndex" json:"index" form:"index"`
	PortalNasID int64    `gorm:"index" json:"portal_nas_id,string" form:"portal_nas_id"`
	Status     string    `gorm:"index" json:"status" form:"status"` // enabled | disabled
	Remark     string    `json:"remark" form:"remark"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// TableName specifies the Auth Portal NAS path-index mapping table.
func (PortalNasIndex) TableName() string { return "portal_nas_index" }
