// Package webhook implements durable outbound event delivery.
//
// Subscriptions are stored in the database with a per-subscription secret.
// Each logical event is deduplicated by EventID and fanned out to matching
// subscriptions; every delivery writes a ledger row that a retry worker can
// pick up. Payloads are signed with HMAC-SHA256 over the raw body so receivers
// can verify without re-serializing JSON.
package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/secretvault"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	StatusPending   = "pending"
	StatusDelivered = "delivered"
	StatusFailed    = "failed"
	StatusDead      = "dead"

	maxAttempts    = 5
	defaultTimeout = 8 * time.Second
	retryBaseDelay = 10 * time.Second
)

// Event is the minimal normalized event envelope sent to subscribers.
type Event struct {
	ID         string      `json:"id"`
	Type       string      `json:"type"`
	OccurredAt time.Time   `json:"occurred_at"`
	Data       interface{} `json:"data"`
}

// Dispatcher fans events out to matching subscriptions.
type Dispatcher struct {
	db     *gorm.DB
	client *http.Client
	now    func() time.Time
	vault  *secretvault.Provider
}

func New(db *gorm.DB, client *http.Client) *Dispatcher {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	vault, _ := secretvault.New(db)
	return &Dispatcher{db: db, client: client, now: time.Now, vault: vault}
}

func (d *Dispatcher) resolveSecret(configured string) (string, error) {
	return secretvault.ResolveConfigured(context.Background(), d.vault, configured, domain.SecretTypeWebhookHMAC)
}

func matches(events, event string) bool {
	for _, e := range strings.Split(events, ",") {
		e = strings.TrimSpace(e)
		if e == "*" || strings.EqualFold(e, event) {
			return true
		}
	}
	return false
}

// Emit records one delivery row per matching, enabled subscription and
// attempts an immediate synchronous delivery. EventID deduplicates at the
// subscription level via a unique logical key check on pending rows.
func (d *Dispatcher) Emit(event Event) error {
	if strings.TrimSpace(event.ID) == "" || strings.TrimSpace(event.Type) == "" {
		return fmt.Errorf("webhook event requires id and type")
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = d.now().UTC()
	}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	var subs []domain.WebhookSubscription
	if err := d.db.Where("enabled = ?", true).Find(&subs).Error; err != nil {
		return err
	}
	for _, sub := range subs {
		if !matches(sub.Events, event.Type) {
			continue
		}
		var count int64
		_ = d.db.Model(&domain.WebhookDelivery{}).
			Where("event_id = ? AND subscription_id = ? AND status IN ?", event.ID, sub.ID,
				[]string{StatusPending, StatusDelivered}).Count(&count).Error
		if count > 0 {
			continue
		}
		delivery := &domain.WebhookDelivery{
			EventID: event.ID, SubscriptionID: sub.ID, Event: event.Type,
			Status: StatusPending, CreatedAt: d.now(), UpdatedAt: d.now(),
		}
		if err := d.db.Create(delivery).Error; err != nil {
			zap.L().Error("webhook delivery create failed", zap.Error(err))
			continue
		}
		secret, err := d.resolveSecret(sub.Secret)
		if err != nil {
			d.fail(delivery, "webhook signing credential unavailable")
			continue
		}
		d.deliver(delivery, sub.URL, secret, body)
	}
	return nil
}

func (d *Dispatcher) deliver(row *domain.WebhookDelivery, url, secret string, body []byte) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		d.fail(row, err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-ToughRADIUS-Event", row.Event)
	req.Header.Set("X-ToughRADIUS-Delivery", fmt.Sprintf("%d", row.ID))
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	req.Header.Set("X-ToughRADIUS-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))

	resp, err := d.client.Do(req)
	if err != nil {
		d.fail(row, err.Error())
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		d.fail(row, fmt.Sprintf("HTTP %d", resp.StatusCode))
		return
	}
	_ = d.db.Model(row).Updates(map[string]interface{}{
		"status": StatusDelivered, "updated_at": d.now(),
	}).Error
}

func (d *Dispatcher) fail(row *domain.WebhookDelivery, reason string) {
	attempts := row.Attempts + 1
	status := StatusFailed
	next := d.now().Add(retryBaseDelay * time.Duration(1<<(attempts-1)))
	if attempts >= maxAttempts {
		status = StatusDead
		next = time.Time{}
	}
	_ = d.db.Model(row).Updates(map[string]interface{}{
		"status": status, "attempts": attempts, "last_error": reason,
		"next_retry_at": next, "updated_at": d.now(),
	}).Error
}

// RetryFailed re-delivers due failed rows. It reloads each subscription secret
// at retry time so a rotated secret takes effect without restarting.
func (d *Dispatcher) RetryFailed(limit int) (int, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []domain.WebhookDelivery
	if err := d.db.Where("status = ? AND next_retry_at <= ?", StatusFailed, d.now()).
		Order("id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return 0, err
	}
	sent := 0
	for i := range rows {
		row := &rows[i]
		var sub domain.WebhookSubscription
		if err := d.db.First(&sub, row.SubscriptionID).Error; err != nil {
			_ = d.db.Model(row).Update("status", StatusDead)
			continue
		}
		var event Event
		// The original body is not persisted; rebuild a minimal envelope from
		// the ledger row so retry remains safe and bounded.
		event.ID = row.EventID
		event.Type = row.Event
		event.OccurredAt = row.UpdatedAt
		body, err := json.Marshal(event)
		if err != nil {
			continue
		}
		secret, err := d.resolveSecret(sub.Secret)
		if err != nil {
			d.fail(row, "webhook signing credential unavailable")
			continue
		}
		d.deliver(row, sub.URL, secret, body)
		sent++
	}
	return sent, nil
}
