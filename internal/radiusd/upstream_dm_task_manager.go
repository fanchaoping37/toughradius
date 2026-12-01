package radiusd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

const (
	upstreamDMLeaseTTL = 45 * time.Second
	upstreamDMRetryDelay = 30 * time.Second
)

// UpstreamDMTaskManager is the durable delivery worker for RFC 5176
// Disconnect-Request messages addressed to an upstream DAS. Credentials are
// resolved at send time and are never copied into the outbox row.
type UpstreamDMTaskManager struct {
	db *gorm.DB
	resolveSecret func(context.Context, int64) (*domain.RadiusUpstream, string, error)
}

func NewUpstreamDMTaskManager(db *gorm.DB) *UpstreamDMTaskManager {
	return &UpstreamDMTaskManager{db: db}
}

func (m *UpstreamDMTaskManager) WithSecretResolver(fn func(context.Context, int64) (*domain.RadiusUpstream, string, error)) *UpstreamDMTaskManager {
	m.resolveSecret = fn
	return m
}

// Enqueue snapshots the upstream identity and RFC 5176 session selectors.
// The unique key makes repeated local Stop/admin actions idempotent.
func (m *UpstreamDMTaskManager) Enqueue(ctx context.Context, task *domain.RadiusUpstreamDMTask) error {
	if m == nil || m.db == nil || task == nil || task.UpstreamID <= 0 ||
		task.UpstreamAddr == "" || task.UpstreamPort <= 0 ||
		task.AcctSessionID == "" || (task.NASIP == "" && task.NASIdentifier == "") {
		return errors.New("upstream DM outbox: incomplete task")
	}
	if task.ID == 0 {
		task.ID = common.UUIDint64()
	}
	if task.Identifier == 0 {
		var b [1]byte
		if _, err := rand.Read(b[:]); err != nil {
			return fmt.Errorf("upstream DM outbox: identifier: %w", err)
		}
		task.Identifier = int(b[0])
	}
	if task.Status == "" {
		task.Status = "pending"
	}
	now := time.Now().UTC()
	if task.EventTimestamp == 0 {
		task.EventTimestamp = uint32(now.Unix())
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	if task.NextAttemptAt.IsZero() {
		task.NextAttemptAt = now
	}
	if task.DedupKey == "" {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%s|%s", task.UpstreamID, task.NASIP, task.NASIdentifier, task.AcctSessionID)))
		task.DedupKey = hex.EncodeToString(sum[:])
	}
	return m.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "dedup_key"}}, DoNothing: true,
	}).Create(task).Error
}

func (m *UpstreamDMTaskManager) Pending(ctx context.Context, limit int) ([]domain.RadiusUpstreamDMTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var tasks []domain.RadiusUpstreamDMTask
	err := m.db.WithContext(ctx).
		Where("status = ? AND next_attempt_at <= ? AND (lease_until IS NULL OR lease_until < ?)",
			"pending", time.Now().UTC(), time.Now().UTC()).
		Order("id ASC").Limit(limit).Find(&tasks).Error
	return tasks, err
}

func (m *UpstreamDMTaskManager) Claim(ctx context.Context, id int64, owner string) (bool, error) {
	now := time.Now().UTC()
	res := m.db.WithContext(ctx).Model(&domain.RadiusUpstreamDMTask{}).
		Where("id = ? AND status = ? AND next_attempt_at <= ? AND (lease_until IS NULL OR lease_until < ?)",
			id, "pending", now, now).
		Updates(map[string]interface{}{"status": "sending", "lease_owner": owner, "lease_until": now.Add(upstreamDMLeaseTTL)})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (m *UpstreamDMTaskManager) complete(ctx context.Context, task *domain.RadiusUpstreamDMTask, owner, status, response, message string, next time.Time) error {
	now := time.Now().UTC()
	updates := map[string]interface{}{
		"status": status, "response_code": response, "error": message,
		"attempts": task.Attempts, "lease_owner": "", "lease_until": time.Time{}, "sent_at": task.SentAt,
		"next_attempt_at": next, "finished_at": now,
	}
	if status == "pending" {
		updates["finished_at"] = time.Time{}
	}
	res := m.db.WithContext(ctx).Model(&domain.RadiusUpstreamDMTask{}).
		Where("id = ? AND lease_owner = ? AND lease_until > ?", task.ID, owner, now).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("upstream DM outbox: lease lost; result discarded")
	}
	return nil
}

// Execute performs one transmission attempt. RFC 5176 requires retransmission
// of an unchanged Disconnect-Request with the same Identifier; each retry uses
// the task's pinned Identifier and unchanged session selectors. A timeout is
// retried only within the bounded budget; the terminal state is UNKNOWN.
func (m *UpstreamDMTaskManager) Execute(ctx context.Context, task *domain.RadiusUpstreamDMTask, owner string) error {
	if m.resolveSecret == nil {
		return errors.New("upstream DM outbox: managed secret resolver is required")
	}
	up, secret, err := m.resolveSecret(ctx, task.UpstreamID)
	if err != nil {
		return m.complete(ctx, task, owner, "pending", "", "resolve upstream secret: "+err.Error(), time.Now().UTC().Add(upstreamDMRetryDelay))
	}
	if up == nil || secret == "" {
		return m.complete(ctx, task, owner, "pending", "", "resolved upstream identity or secret is empty", time.Now().UTC().Add(upstreamDMRetryDelay))
	}

	// Persist the attempt before the exchange so a crash cannot reset the
	// retry budget. The task never contains the upstream shared secret.
	task.SentAt = time.Now().UTC()
	res := m.db.WithContext(ctx).Model(&domain.RadiusUpstreamDMTask{}).
		Where("id = ? AND lease_owner = ? AND lease_until > ?", task.ID, owner, task.SentAt).
		Updates(map[string]interface{}{
			"attempts": gorm.Expr("attempts + 1"),
			"sent_at": task.SentAt,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("upstream DM outbox: lease lost before send")
	}
	task.Attempts++

	identity := SessionIdentity{
		Username: task.Username, NasIP: task.NASIP, NasIdentifier: task.NASIdentifier,
		AcctSessionID: task.AcctSessionID, FramedIP: task.FramedIP,
		CallingStation: task.CallingStation, NasPortID: task.NASPortID,
	}
	if task.NASPort > 0 {
		port := task.NASPort
		identity.NasPort = &port
	}
	target := CoATarget{Addr: task.UpstreamAddr, Port: task.UpstreamPort, Secret: secret}
	client := NewCoAService(nil, WithCoATimeout(5*time.Second), WithCoARetries(1), WithCoAIdentifier(task.Identifier), WithCoAEventTimestamp(task.EventTimestamp))
	result, sendErr := client.Disconnect(ctx, target, identity)
	if result != nil && result.Attempts > 1 {
		task.Attempts += result.Attempts - 1
	}
	if sendErr != nil {
		return m.complete(ctx, task, owner, "failed", "", sendErr.Error(), time.Time{})
	}
	if result != nil && result.Unknown {
		// CoAService already performs the RFC 5176 retransmission loop using
		// the same packet and Identifier. If that exchange has no conclusive
		// result, stop here: a later outbox replay could target a new session.
		message := "upstream Disconnect outcome unknown after in-exchange retransmission"
		if result.Err != "" {
			message += ": " + result.Err
		}
		return m.complete(ctx, task, owner, "unknown", result.ResponseCode, message, time.Time{})
	}
	if result != nil && result.Success && result.ResponseCode == "Disconnect-ACK" {
		task.SentAt = time.Now().UTC()
		return m.complete(ctx, task, owner, "ack", result.ResponseCode, "", time.Time{})
	}
	if result != nil && result.ResponseCode == "Disconnect-NAK" {
		return m.complete(ctx, task, owner, "nak", result.ResponseCode, result.ErrorCauseText, time.Time{})
	}
	code := ""
	if result != nil {
		code = result.ResponseCode
	}
	return m.complete(ctx, task, owner, "failed", code, "unexpected upstream Disconnect response", time.Time{})
}

// RecoverExpiredLeases never blindly replays an in-flight Disconnect after a
// process crash. A task claimed but not yet marked as transmitted can return to
// pending; a task whose send attempt was persisted becomes UNKNOWN because its
// remote effect cannot be established safely.
func (m *UpstreamDMTaskManager) RecoverExpiredLeases(ctx context.Context) error {
	now := time.Now().UTC()
	base := m.db.WithContext(ctx).Model(&domain.RadiusUpstreamDMTask{}).
		Where("status = ? AND (lease_until IS NULL OR lease_until < ?)", "sending", now)
	if err := base.Where("attempts = 0").Updates(map[string]interface{}{
		"status": "pending", "lease_owner": "", "lease_until": time.Time{}, "error": "",
	}).Error; err != nil {
		return err
	}
	return m.db.WithContext(ctx).Model(&domain.RadiusUpstreamDMTask{}).
		Where("status = ? AND attempts > 0 AND (lease_until IS NULL OR lease_until < ?)", "sending", now).
		Updates(map[string]interface{}{
			"status": "unknown", "lease_owner": "", "lease_until": time.Time{},
			"finished_at": now, "error": "worker lease expired after send intent; remote Disconnect outcome unknown; automatic replay suppressed",
		}).Error
}

func (m *UpstreamDMTaskManager) ProcessPending(ctx context.Context, limit int) (int, error) {
	if err := m.RecoverExpiredLeases(ctx); err != nil {
		return 0, err
	}
	tasks, err := m.Pending(ctx, limit)
	if err != nil {
		return 0, err
	}
	owner := fmt.Sprintf("upstream-dm-%d", common.UUIDint64())
	processed := 0
	var firstErr error
	for i := range tasks {
		if ctx.Err() != nil {
			break
		}
		claimed, claimErr := m.Claim(ctx, tasks[i].ID, owner)
		if claimErr != nil {
			if firstErr == nil { firstErr = claimErr }
			continue
		}
		if !claimed { continue }
		if err := m.Execute(ctx, &tasks[i], owner); err != nil {
			if firstErr == nil { firstErr = err }
			continue
		}
		processed++
	}
	return processed, firstErr
}

// NewUpstreamDMTaskFromOnline snapshots an operator-terminated session.
func NewUpstreamDMTaskFromOnline(up *domain.RadiusUpstream, username string, session *domain.RadiusOnline) *domain.RadiusUpstreamDMTask {
	if up == nil || session == nil { return nil }
	return &domain.RadiusUpstreamDMTask{
		UpstreamID: up.ID, UpstreamName: up.Name, UpstreamAddr: up.Addr, UpstreamPort: proxyUpstreamCoAPort(up),
		Username: username, AcctSessionID: session.AcctSessionId, NASIP: session.NasAddr,
		NASIdentifier: session.NasId, NASPort: sessionNASPort(session.NasPort), NASPortID: session.NasPortId, FramedIP: session.FramedIpaddr,
		CallingStation: session.MacAddr,
	}
}

// NewUpstreamDMTaskFromPacket snapshots only RFC 5176 identification attributes.
func NewUpstreamDMTaskFromPacket(up *domain.RadiusUpstream, packet *radius.Packet, username string) *domain.RadiusUpstreamDMTask {
	if up == nil || packet == nil { return nil }
	nasIP := ""
	if ip := rfc2865.NASIPAddress_Get(packet); ip != nil {
		nasIP = ip.String()
	}
	framedIP := ""
	if ip := rfc2865.FramedIPAddress_Get(packet); ip != nil {
		framedIP = ip.String()
	}
	return &domain.RadiusUpstreamDMTask{
		UpstreamID: up.ID, UpstreamName: up.Name, UpstreamAddr: up.Addr, UpstreamPort: proxyUpstreamCoAPort(up),
		Username: username, AcctSessionID: rfc2866.AcctSessionID_GetString(packet),
		NASIP: nasIP, NASIdentifier: rfc2865.NASIdentifier_GetString(packet),
		NASPort: uint32(rfc2865.NASPort_Get(packet)), NASPortID: rfc2869.NASPortID_GetString(packet), FramedIP: framedIP,
		CallingStation: rfc2865.CallingStationID_GetString(packet),
	}
}

func sessionNASPort(value int64) uint32 {
	if value <= 0 || uint64(value) > uint64(^uint32(0)) {
		return 0
	}
	return uint32(value)
}

// proxyUpstreamCoAPort keeps this task constructor independent from the proxy
// package's internal endpoint helpers while preserving the configured port.
func proxyUpstreamCoAPort(up *domain.RadiusUpstream) int {
	if up.CoaPort > 0 { return up.CoaPort }
	return DefaultCoAPort
}

