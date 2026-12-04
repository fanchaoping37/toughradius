package radiusd

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
)

// CoATaskManager implements the durable outbox around the RFC 5176 client:
// a task row is written before transmission, and its terminal status and
// Identifier are persisted so restarts can retry with the same packet identity.
type CoATaskManager struct {
	db *gorm.DB
	// nasSecretResolver re-resolves a NAS shared secret by address/identifier
	// at retry time, going through the managed vault. Without it a restart
	// retry would sign with an empty secret and be dropped by the NAS.
	nasSecretResolver func(ctx context.Context, addr, identifier string) (string, error)
}

func NewCoATaskManager(db *gorm.DB) *CoATaskManager { return &CoATaskManager{db: db} }

// WithNASSecretResolver injects the retry-time secret resolver. It must resolve
// managed secret:// references; a raw database value must never be returned.
func (m *CoATaskManager) WithNASSecretResolver(fn func(context.Context, string, string) (string, error)) *CoATaskManager {
	m.nasSecretResolver = fn
	return m
}

// Create stores a task in pending state before any packet is sent.
func (m *CoATaskManager) Create(ctx context.Context, task *domain.RadiusCoATask) error {
	if task.ID == 0 {
		task.ID = common.UUIDint64()
	}
	if task.Status == "" {
		task.Status = "pending"
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = time.Now().UTC()
	}
	return m.db.WithContext(ctx).Create(task).Error
}

// MarkSending records the first transmission attempt.
func (m *CoATaskManager) MarkSending(ctx context.Context, id int64, identifier int) error {
	return m.db.WithContext(ctx).Model(&domain.RadiusCoATask{}).Where("id = ?", id).
		Updates(map[string]interface{}{
			"status": "sending", "identifier": identifier, "sent_at": time.Now().UTC(),
		}).Error
}

// Claim atomically takes ownership of a pending/sending task for lease TTL.
// It returns false when another instance already holds an unexpired lease, so
// two nodes can never send the same Disconnect concurrently. The CAS includes
// the lease expiry, which makes a crashed owner's lease recoverable.
func (m *CoATaskManager) Claim(ctx context.Context, id int64, owner string, ttl time.Duration) (bool, error) {
	now := time.Now().UTC()
	result := m.db.WithContext(ctx).Model(&domain.RadiusCoATask{}).
		Where("id = ? AND status IN ? AND (lease_until IS NULL OR lease_until < ?)",
			id, []string{"pending", "sending"}, now).
		Updates(map[string]interface{}{
			"lease_owner": owner,
			"lease_until": now.Add(ttl),
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// Complete persists the exchange result. A NAK or timeout is a terminal task
// state, not a database error.
func (m *CoATaskManager) Complete(ctx context.Context, id int64, result *CoAResult, buildErr error) error {
	status := "failed"
	if result != nil {
		switch {
		// Unknown outcomes (no authentic answer, or the NAS reports no session
		// context) are terminal: retrying a Disconnect could hit a different
		// session established after the handoff. See CoAResult.Unknown.
		case result.Unknown:
			status = "unknown"
		case result.Success:
			status = "ack"
		case result.ResponseCode != "":
			status = "nak"
		case result.TimedOut:
			status = "timeout"
		}
	}
	updates := map[string]interface{}{
		"status": status, "finished_at": time.Now().UTC(),
	}
	if buildErr != nil {
		updates["error"] = buildErr.Error()
	}
	if result != nil {
		updates["identifier"] = result.Identifier
		updates["attempts"] = result.Attempts
		updates["error_cause"] = result.ErrorCause
		updates["error_cause_text"] = result.ErrorCauseText
		updates["rtt_ms"] = result.RTT.Milliseconds()
		if result.Err != "" {
			updates["error"] = result.Err
		}
	}
	return m.db.WithContext(ctx).Model(&domain.RadiusCoATask{}).Where("id = ?", id).Updates(updates).Error
}

// CompleteByOwner is the fenced variant of Complete: it only accepts a result
// from the current lease holder. A stale owner (whose lease expired and was
// reclaimed) cannot overwrite the newer outcome.
func (m *CoATaskManager) CompleteByOwner(ctx context.Context, id int64, owner string, result *CoAResult, buildErr error) error {
	status := "failed"
	if result != nil {
		switch {
		case result.Unknown:
			status = "unknown"
		case result.Success:
			status = "ack"
		case result.ResponseCode != "":
			status = "nak"
		case result.TimedOut:
			status = "timeout"
		}
	}
	updates := map[string]interface{}{
		"status": status, "finished_at": time.Now().UTC(),
		"lease_until": time.Time{},
	}
	if buildErr != nil {
		updates["error"] = buildErr.Error()
	}
	if result != nil {
		updates["identifier"] = result.Identifier
		updates["attempts"] = result.Attempts
		updates["error_cause"] = result.ErrorCause
		updates["error_cause_text"] = result.ErrorCauseText
		updates["rtt_ms"] = result.RTT.Milliseconds()
		if result.Err != "" {
			updates["error"] = result.Err
		}
	}
	res := m.db.WithContext(ctx).Model(&domain.RadiusCoATask{}).
		Where("id = ? AND lease_owner = ?", id, owner).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("coa task: lease lost; result discarded")
	}
	return nil
}

// List returns tasks newest-first, optionally filtered by session.
func (m *CoATaskManager) List(ctx context.Context, acctSessionID string, limit int) ([]domain.RadiusCoATask, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	q := m.db.WithContext(ctx).Model(&domain.RadiusCoATask{})
	if acctSessionID != "" {
		q = q.Where("acct_session_id = ?", acctSessionID)
	}
	var tasks []domain.RadiusCoATask
	err := q.Order("id DESC").Limit(limit).Find(&tasks).Error
	return tasks, err
}

// Pending returns tasks eligible for automatic redelivery. Tasks in `unknown`
// or `timeout` are deliberately excluded: both mean the NAS state after the
// original Disconnect cannot be asserted, and an automatic retry could hit a
// different session. Only an operator (or an explicit reconciliation flow)
// may move those to `sending` after inspection. See CoAResult.Unknown.
func (m *CoATaskManager) Pending(ctx context.Context, limit int) ([]domain.RadiusCoATask, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var tasks []domain.RadiusCoATask
	err := m.db.WithContext(ctx).
		Where("status = ? AND identity_json <> ? AND attempts > 0", "sending", "").
		Order("id ASC").Limit(limit).Find(&tasks).Error
	return tasks, err
}

// Execute sends one task with the given client, pinning the Identifier when
// one was already assigned. It writes all state transitions itself.
func (m *CoATaskManager) Execute(ctx context.Context, task *domain.RadiusCoATask, client *CoAService) (*CoAResult, error) {
	var id SessionIdentity
	if err := json.Unmarshal([]byte(task.IdentityJSON), &id); err != nil {
		return nil, fmt.Errorf("coa task: invalid identity: %w", err)
	}
	// Pin a stable Identifier BEFORE the first transmission so a crash in the
	// send/record window can be retried with the same packet identity. Reusing
	// it lets the NAS deduplicate rather than acting on a second Disconnect.
	identifier := task.Identifier
	if identifier == 0 {
		var b [1]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, fmt.Errorf("coa task: generate identifier: %w", err)
		}
		identifier = int(b[0])
		task.Identifier = identifier
	}
	if err := m.MarkSending(ctx, task.ID, identifier); err != nil {
		return nil, fmt.Errorf("coa task: mark sending: %w", err)
	}
	opts := []CoAOption{WithCoATimeout(5 * time.Second), WithCoARetries(1), WithCoAIdentifier(identifier)}
	retryClient := NewCoAService(nil, opts...)
	retryClient.exchange = client.exchange

	secret := ""
	if m.nasSecretResolver != nil {
		resolved, err := m.nasSecretResolver(ctx, task.NasAddr, task.NasID)
		if err != nil {
			return nil, fmt.Errorf("coa task: resolve nas secret: %w", err)
		}
		secret = resolved
	}
	target := CoATarget{Addr: task.NasAddr, Port: task.NasPort, Secret: secret, secretResolved: secret != ""}
	var result *CoAResult
	var err error
	switch task.Action {
	case "disconnect":
		result, err = retryClient.Disconnect(ctx, target, id)
	case "coa":
		changes := make([]AttributeSetter, 0, 2)
		if task.FilterID != "" {
			changes = append(changes, WithFilterID(task.FilterID))
		}
		if task.SessionTimeoutSeconds > 0 {
			changes = append(changes, WithSessionTimeout(uint32(task.SessionTimeoutSeconds)))
		}
		result, err = retryClient.CoA(ctx, target, id, changes...)
	default:
		return nil, fmt.Errorf("coa task: unknown action %q", task.Action)
	}
	if markErr := m.Complete(ctx, task.ID, result, err); markErr != nil {
		return result, markErr
	}
	if err != nil {
		return result, err
	}
	if !result.Success {
		return result, fmt.Errorf("coa task: %s", result.ResponseCode)
	}
	return result, nil
}

// RetryPending redelivers unfinished tasks after a restart. Each task is
// leased first so multiple instances cannot send the same Disconnect at once.
// Failures are recorded on the task for operator inspection; the loop continues
// with the remaining tasks. Only `sending` tasks are eligible: `unknown` and
// `timeout` are terminal handoff states that must not be auto-retried.
func (m *CoATaskManager) RetryPending(ctx context.Context, client *CoAService, limit int) (int, error) {
	tasks, err := m.Pending(ctx, limit)
	if err != nil {
		return 0, err
	}
	owner := fmt.Sprintf("coa-retry-%d", common.UUIDint64())
	sent := 0
	for i := range tasks {
		if ctx.Err() != nil {
			break
		}
		claimed, err := m.Claim(ctx, tasks[i].ID, owner, 2*time.Minute)
		if err != nil || !claimed {
			continue // another instance owns it, or the claim failed
		}
		if _, execErr := m.Execute(ctx, &tasks[i], client); execErr == nil {
			sent++
		}
	}
	return sent, nil
}

// ErrNoPendingCoATasks is returned by callers that treat an empty retry batch
// as a distinct outcome.
var ErrNoPendingCoATasks = errors.New("coa: no pending tasks")
