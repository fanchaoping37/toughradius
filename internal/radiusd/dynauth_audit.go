package radiusd

import (
	"context"
	"errors"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
)

// applyNASDynamicAuthorization commits a NAS-originated local session mutation
// and its audit event atomically. The upstream AAA is intentionally not involved.
func (s *DynAuthService) applyNASDynamicAuthorization(client dynAuthClient, sessionID, action string, sessionTimeout int) error {
	if client.kind != "nas" || client.nasID <= 0 || client.sourceIP == "" || sessionID == "" {
		return errors.New("dynauth audit: incomplete NAS action identity")
	}
	db := s.AppContext().DB()
	if db == nil {
		return errors.New("dynauth audit: database unavailable")
	}
	return db.WithContext(context.Background()).Transaction(func(tx *gorm.DB) error {
		var online domain.RadiusOnline
		if err := tx.Where("acct_session_id = ? AND nas_paddr = ?", sessionID, client.sourceIP).
			First(&online).Error; err != nil {
			return err
		}

		switch action {
		case "nas_disconnect":
			result := tx.Where("id = ? AND acct_session_id = ? AND nas_paddr = ?",
				online.ID, sessionID, client.sourceIP).Delete(&domain.RadiusOnline{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		case "nas_coa":
			if sessionTimeout <= 0 {
				return errors.New("dynauth audit: invalid session timeout")
			}
			result := tx.Model(&domain.RadiusOnline{}).
				Where("id = ? AND acct_session_id = ? AND nas_paddr = ?", online.ID, sessionID, client.sourceIP).
				Update("session_timeout", sessionTimeout)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		default:
			return errors.New("dynauth audit: unsupported NAS action")
		}

		now := time.Now().UTC()
		audit := domain.RadiusSessionActionAudit{
			ID: common.UUIDint64(), SessionID: online.ID, AcctSessionID: online.AcctSessionId,
			Action: action, Username: online.Username, NasAddr: online.NasAddr,
			Target: client.sourceIP, OriginType: "nas", OriginID: client.nasID, OriginIP: client.sourceIP,
			RequestedSessionTimeout: sessionTimeout, Success: true,
			ResponseCode: map[string]string{"nas_disconnect": "Disconnect-ACK", "nas_coa": "CoA-ACK"}[action],
			TriggeredAt: now, CreatedAt: now,
		}
		return tx.Create(&audit).Error
	})
}
