package portal

import (
	"errors"
	"strings"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm"
)

// LookupRadiusUserMACBinding resolves a terminal MAC against the authoritative
// MAC address field used by RADIUS user binding policy. It returns a match
// only when exactly one enabled RADIUS user has BindMac enabled and owns the normalized MAC; duplicate
// bindings fail closed instead of selecting an arbitrary account.
func LookupRadiusUserMACBinding(db *gorm.DB, rawMAC string) (MacQueryResult, error) {
	if db == nil {
		return MacQueryResult{}, errors.New("portal: RADIUS user database is unavailable")
	}
	mac := NormalizeMACAddress(rawMAC)
	if mac == "" {
		return MacQueryResult{}, nil
	}
	compactMAC := strings.ReplaceAll(mac, ":", "")
	var users []domain.RadiusUser
	err := db.
		Where("status = ?", "enabled").
		Where("bind_mac > ?", 0).
		Where("UPPER(REPLACE(REPLACE(REPLACE(TRIM(mac_addr), ':', ''), '-', ''), '.', '')) = ?", compactMAC).
		Order("id ASC").
		Limit(2).
		Find(&users).Error
	if err != nil {
		return MacQueryResult{}, err
	}
	if len(users) != 1 || users[0].Username == "" {
		return MacQueryResult{}, nil
	}
	return MacQueryResult{Matched: true, Username: users[0].Username}, nil
}
