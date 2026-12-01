package radiusd

import (
	"errors"
	"strings"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"gorm.io/gorm/clause"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
)

// persistAuthGrant stores the successful authentication origin before the
// Access-Accept is sent. Accounting-Start later consumes it using the complete
// NAS + username + Acct-Session-Id identity; username alone is never sufficient.
func (s *RadiusService) persistAuthGrant(ctx *AuthPipelineContext, source string, upstream *domain.RadiusUpstream, route *domain.RadiusRealmRoute) error {
	if ctx == nil || ctx.Request == nil || ctx.NAS == nil || s.appCtx == nil {
		return errors.New("persist authentication grant: incomplete request context")
	}
	if source != "local" && source != "upstream" {
		return errors.New("persist authentication grant: unsupported source")
	}
	if source == "upstream" && (upstream == nil || route == nil) {
		return errors.New("persist authentication grant: upstream and route are required")
	}
	sessionID := strings.TrimSpace(rfc2866.AcctSessionID_GetString(ctx.Request.Packet))
	if sessionID == "" {
		// Acct-Session-Id is optional in Access-Request. Without it there is no
		// protocol-safe key with which a later Accounting-Start can be joined.
		return nil
	}

	grant := domain.RadiusAuthGrant{
		NASIP:           ctx.RemoteIP,
		NASIdentifier:   strings.TrimSpace(rfc2865.NASIdentifier_GetString(ctx.Request.Packet)),
		Username:        strings.TrimSpace(rfc2865.UserName_GetString(ctx.Request.Packet)),
		AcctSessionID:   sessionID,
		AuthSource:      source,
		AuthenticatedAt: time.Now(),
	}
	if upstream != nil {
		grant.UpstreamID = upstream.ID
		grant.UpstreamName = upstream.Name
	}
	if route != nil {
		grant.Realm = route.Realm
		localPart := grant.Username
		if idx := strings.LastIndex(localPart, "@"); idx >= 0 {
			localPart = localPart[:idx]
		}
		grant.UpstreamUsername = route.UserPrefix + localPart + route.UserSuffix
		if grant.UpstreamUsername == "" {
			grant.UpstreamUsername = grant.Username
		}
	}

	db := s.appCtx.DB()
	if db == nil {
		return errors.New("persist authentication grant: database is unavailable")
	}
	return db.WithContext(ctx.Context).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "nas_ip"}, {Name: "nas_identifier"}, {Name: "username"}, {Name: "acct_session_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"auth_source":       grant.AuthSource,
			"upstream_id":       grant.UpstreamID,
			"upstream_name":     grant.UpstreamName,
			"realm":             grant.Realm,
			"upstream_username": grant.UpstreamUsername,
			"authenticated_at":  grant.AuthenticatedAt,
		}),
	}).Create(&grant).Error
}
