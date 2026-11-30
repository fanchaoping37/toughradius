package radiusd

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
)

const (
	authResponseCacheTTL     = 30 * time.Second
	authResponseReplayWait   = 2 * time.Second
	authResponseReplayPoll   = 25 * time.Millisecond
	authResponseCleanupEvery = int64(16)
)

// authResponseCache implements the server side of RFC 5080 §2.2.2 for
// Access-Request packets. It also centralizes Proxy-State echo handling and
// response re-signing so every response path (local, proxy, EAP, panic reject)
// follows the same rules.
type authResponseCache struct {
	service    *AuthService
	next       radius.ResponseWriter
	request    *radius.Request
	key        string
	proxyState [][]byte
	db         *gorm.DB
	enabled    bool
	mu         sync.Mutex
}

func newAuthResponseCache(service *AuthService, next radius.ResponseWriter, r *radius.Request) *authResponseCache {
	c := &authResponseCache{service: service, next: next, request: r}
	if service == nil || service.RadiusService == nil || service.appCtx == nil || r == nil || r.Packet == nil || next == nil {
		return c
	}
	if r.Code != radius.CodeAccessRequest {
		return c
	}

	for _, avp := range r.Attributes {
		if avp != nil && avp.Type == rfc2865.ProxyState_Type {
			value := append([]byte(nil), avp.Attribute...)
			c.proxyState = append(c.proxyState, value)
		}
	}

	db := service.appCtx.DB()
	if db == nil {
		return c
	}
	c.db = db
	c.key = authResponseCacheKey(r)
	c.enabled = c.key != ""
	return c
}

// authResponseCacheKey follows the RFC 5080 identity of one UDP/TLS request:
// source endpoint, local endpoint, code, identifier and request authenticator.
// The source port is required; older in-flight dedup keys that used only the
// NAS IP and Identifier are not sufficient for exact response replay.
func authResponseCacheKey(r *radius.Request) string {
	if r == nil || r.Packet == nil {
		return ""
	}
	remote, local := "", ""
	if r.RemoteAddr != nil {
		remote = r.RemoteAddr.String()
	}
	if r.LocalAddr != nil {
		local = r.LocalAddr.String()
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|%d|%x", remote, local, r.Code, r.Identifier, r.Authenticator)
	return hex.EncodeToString(h.Sum(nil))
}

// ClaimOrReplay atomically claims the request for this process. If another
// process already owns the request, it waits briefly for that owner's response
// material and replays it without running any local pipeline stage.
func (c *authResponseCache) ClaimOrReplay() bool {
	if c == nil || !c.enabled || c.request == nil {
		return false
	}

	now := time.Now().UTC()
	row := domain.RadiusAuthDedup{
		DedupKey:             c.key,
		Code:                 int(c.request.Code),
		Identifier:           int(c.request.Identifier),
		RequestAuthenticator: hex.EncodeToString(c.request.Authenticator[:]),
		CreatedAt:            now,
		ExpiresAt:            now.Add(authResponseCacheTTL),
	}
	result := c.db.WithContext(c.request.Context()).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "dedup_key"}},
		DoNothing: true,
	}).Create(&row)
	if result.Error != nil {
		// Cache store failures must not take down authentication. They only
		// disable exact replay for this request; the normal pipeline continues.
		zap.L().Warn("auth response cache claim failed",
			zap.String("namespace", "radius"),
			zap.String("dedup_key", c.key),
			zap.Error(result.Error),
		)
		c.enabled = false
		return false
	}
	if result.RowsAffected == 0 {
		return c.replay()
	}
	c.maybeCleanup()
	return false
}

func (c *authResponseCache) replay() bool {
	deadline := time.Now().Add(authResponseReplayWait)
	for {
		var row domain.RadiusAuthDedup
		err := c.db.WithContext(c.request.Context()).Where("dedup_key = ?", c.key).First(&row).Error
		if err == nil && len(row.ResponseMaterial) > 0 {
			packet, parseErr := radius.Parse(row.ResponseMaterial, c.request.Secret)
			if parseErr != nil {
				zap.L().Warn("auth response cache material invalid",
					zap.String("namespace", "radius"),
					zap.String("dedup_key", c.key),
					zap.Error(parseErr),
				)
				return true
			}
			// Parse returns the Response Authenticator in the header. Re-encoding
			// needs the original Request Authenticator to rebuild it correctly.
			packet.Authenticator = c.request.Authenticator
			packet.Secret = c.request.Secret
			if writeErr := c.next.Write(packet); writeErr != nil {
				zap.L().Warn("auth response cache replay write failed",
					zap.String("namespace", "radius"),
					zap.String("dedup_key", c.key),
					zap.Error(writeErr),
				)
			}
			return true
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			zap.L().Warn("auth response cache lookup failed",
				zap.String("namespace", "radius"),
				zap.String("dedup_key", c.key),
				zap.Error(err),
			)
			return true
		}
		if !time.Now().Before(deadline) {
			// The owner has not produced a response yet. Do not rerun the
			// pipeline for a duplicate; let the NAS retransmit after its timer.
			return true
		}
		time.Sleep(authResponseReplayPoll)
	}
}

// Writer returns the wrapped response writer used by the whole pipeline.
func (c *authResponseCache) Writer() radius.ResponseWriter {
	if c == nil || c.next == nil {
		return nil
	}
	return c
}

// Write fixes Proxy-State ordering, re-signs the response, sends it and stores
// the exact response material for retransmission.
func (c *authResponseCache) Write(resp *radius.Packet) error {
	if c == nil || c.next == nil || resp == nil {
		return nil
	}

	prepared, err := c.prepareResponse(resp)
	if err != nil {
		return err
	}
	if err := c.next.Write(prepared); err != nil {
		return err
	}
	c.save(prepared)
	return nil
}

func (c *authResponseCache) prepareResponse(resp *radius.Packet) (*radius.Packet, error) {
	secret := append([]byte(nil), resp.Secret...)
	if len(secret) == 0 && c.request != nil {
		secret = append([]byte(nil), c.request.Secret...)
	}

	prepared := &radius.Packet{
		Code:       resp.Code,
		Identifier: resp.Identifier,
		Secret:     secret,
		Attributes: make(radius.Attributes, 0, len(resp.Attributes)+len(c.proxyState)+1),
	}
	if c.request != nil {
		prepared.Authenticator = c.request.Authenticator
	} else {
		prepared.Authenticator = resp.Authenticator
	}
	for _, avp := range resp.Attributes {
		if avp == nil {
			continue
		}
		copied := &radius.AVP{Type: avp.Type, Attribute: append([]byte(nil), avp.Attribute...)}
		prepared.Attributes = append(prepared.Attributes, copied)
	}

	// RFC 2865 §5.33: a proxy MUST copy all Proxy-State attributes from the
	// request into the response, in the same order. Strip any upstream-added
	// instance first; this server never adds its own Proxy-State.
	prepared.Attributes.Del(rfc2865.ProxyState_Type)
	for _, value := range c.proxyState {
		prepared.Add(rfc2865.ProxyState_Type, radius.Attribute(append([]byte(nil), value...)))
	}

	// The shared secret may be unknown for an unregistered NAS; in that case
	// the helper leaves the response unsigned rather than inventing a digest.
	if c.service != nil && len(secret) > 0 {
		c.service.addResponseMessageAuthenticator(prepared, string(secret))
	}
	return prepared, nil
}

func (c *authResponseCache) save(prepared *radius.Packet) {
	if c == nil || !c.enabled || c.db == nil || prepared == nil || c.request == nil {
		return
	}
	material, err := prepared.MarshalBinary()
	if err != nil {
		zap.L().Warn("auth response cache marshal failed",
			zap.String("namespace", "radius"),
			zap.String("dedup_key", c.key),
			zap.Error(err),
		)
		return
	}
	now := time.Now().UTC()
	updates := map[string]interface{}{
		"code":                  int(prepared.Code),
		"identifier":            int(prepared.Identifier),
		"request_authenticator": hex.EncodeToString(c.request.Authenticator[:]),
		"response_material":     material,
		"expires_at":            now.Add(authResponseCacheTTL),
	}
	result := c.db.Model(&domain.RadiusAuthDedup{}).Where("dedup_key = ?", c.key).Updates(updates)
	if result.Error != nil || result.RowsAffected == 0 {
		row := domain.RadiusAuthDedup{
			DedupKey:             c.key,
			Code:                 int(prepared.Code),
			Identifier:           int(prepared.Identifier),
			RequestAuthenticator: hex.EncodeToString(c.request.Authenticator[:]),
			ResponseMaterial:     material,
			CreatedAt:            now,
			ExpiresAt:            now.Add(authResponseCacheTTL),
		}
		if err := c.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "dedup_key"}},
			DoNothing: true,
		}).Create(&row).Error; err != nil {
			zap.L().Warn("auth response cache save failed",
				zap.String("namespace", "radius"),
				zap.String("dedup_key", c.key),
				zap.Error(err),
			)
		}
	}
}

func (c *authResponseCache) maybeCleanup() {
	if c == nil || c.db == nil {
		return
	}
	if time.Now().UnixNano()%authResponseCleanupEvery != 0 {
		return
	}
	if err := c.db.Where("expires_at < ?", time.Now().UTC()).Delete(&domain.RadiusAuthDedup{}).Error; err != nil {
		zap.L().Debug("auth response cache cleanup failed",
			zap.String("namespace", "radius"),
			zap.Error(err),
		)
	}
}
