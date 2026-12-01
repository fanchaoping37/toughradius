package radiusd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/radiusd/proxy"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
)

const (
	replicateLeaseTTL = 45 * time.Second
	replicateMaxAttempts = 8
	replicatePreparedGrace = 30 * time.Second
	replicateRetryDelay = 30 * time.Second
)

type replicateAttributeSnapshot struct {
	Type uint8 `json:"type"`
	Value []byte `json:"value"`
}

// ReplicateTaskManager owns the durable per-destination mirror queue.
// Secrets are resolved only at send time and are never stored in task rows.
type ReplicateTaskManager struct {
	db *gorm.DB
	resolveSecret func(context.Context, int64) (*domain.RadiusUpstream, string, error)
	exchange func(context.Context, *radius.Packet, string) (*radius.Packet, error)
}

func NewReplicateTaskManager(db *gorm.DB) *ReplicateTaskManager {
	return &ReplicateTaskManager{
		db: db,
		exchange: func(ctx context.Context, packet *radius.Packet, addr string) (*radius.Packet, error) {
			client := &radius.Client{Retry: 0, MaxPacketErrors: 1}
			return client.Exchange(ctx, packet, addr)
		},
	}
}

func (m *ReplicateTaskManager) WithSecretResolver(fn func(context.Context, int64) (*domain.RadiusUpstream, string, error)) *ReplicateTaskManager {
	m.resolveSecret = fn
	return m
}

// ReplicateSourceKey binds a request to its ingress endpoint and RADIUS packet
// identity. It is used to deduplicate each destination independently.
func ReplicateSourceKey(packet *radius.Packet, remoteAddr string) (string, error) {
	if packet == nil {
		return "", errors.New("replicate outbox: nil packet")
	}
	wire, err := packet.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("replicate outbox: marshal source packet: %w", err)
	}
	sum := sha256.Sum256(append([]byte(remoteAddr+"|"), wire...))
	return hex.EncodeToString(sum[:]), nil
}

// Enqueue snapshots one copy per enabled role=replicate destination. ready=false
// is used by Access-Request ingress: the pipeline fills optional Class metadata
// after NAS validation; stale prepared tasks become eligible after a grace
// period so a process crash cannot strand a mirror indefinitely.
func (m *ReplicateTaskManager) Enqueue(ctx context.Context, packet *radius.Packet, remoteAddr string, targets []*domain.RadiusUpstream, enrichClass string, ready bool) (string, error) {
	if m == nil || m.db == nil || packet == nil {
		return "", errors.New("replicate outbox: manager and packet are required")
	}
	sourceKey, err := ReplicateSourceKey(packet, remoteAddr)
	if err != nil {
		return "", err
	}
	attrs := make([]replicateAttributeSnapshot, 0, len(packet.Attributes))
	for _, attr := range packet.Attributes {
		attrs = append(attrs, replicateAttributeSnapshot{Type: uint8(attr.Type), Value: append([]byte(nil), attr.Attribute...)})
	}
	attrsJSON, err := json.Marshal(attrs)
	if err != nil {
		return "", fmt.Errorf("replicate outbox: encode attributes: %w", err)
	}
	now := time.Now().UTC()
	err = m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, target := range targets {
			if target == nil || target.ID <= 0 || target.Addr == "" {
				continue
			}
			var identity [17]byte
			if _, err := rand.Read(identity[:]); err != nil {
				return err
			}
			port := target.AuthPort
			if port <= 0 {
				port = 1812
			}
			sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", sourceKey, target.ID)))
			task := domain.RadiusReplicateTask{
				ID: common.UUIDint64(), SourceKey: sourceKey, DedupKey: hex.EncodeToString(sum[:]),
				UpstreamID: target.ID, UpstreamName: target.Name, UpstreamAddr: target.Addr, UpstreamPort: port,
				Username: rfc2865.UserName_GetString(packet), PacketCode: int(packet.Code), PacketIdentifier: int(identity[0]),
				PacketAuthenticator: append([]byte(nil), identity[1:]...),
				AttributesJSON: attrsJSON, EnrichClass: enrichClass, Ready: ready,
				Status: "pending", NextAttemptAt: now, CreatedAt: now,
			}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "dedup_key"}}, DoNothing: true}).Create(&task).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("replicate outbox: persist destinations: %w", err)
	}
	return sourceKey, nil
}

// MarkReady publishes the Access-Request mirror after the auth pipeline has
// resolved optional profile metadata. A crash before this call is recovered by
// the prepared-task grace rule in Pending.
func (m *ReplicateTaskManager) MarkReady(ctx context.Context, sourceKey, enrichClass string) error {
	if m == nil || m.db == nil || sourceKey == "" {
		return nil
	}
	return m.db.WithContext(ctx).Model(&domain.RadiusReplicateTask{}).
		Where("source_key = ? AND status IN ? AND ready = ?", sourceKey, []string{"pending", "sending"}, false).
		Updates(map[string]interface{}{"ready": true, "enrich_class": enrichClass}).Error
}

func (m *ReplicateTaskManager) Pending(ctx context.Context, limit int) ([]domain.RadiusReplicateTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	now := time.Now().UTC()
	grace := now.Add(-replicatePreparedGrace)
	var tasks []domain.RadiusReplicateTask
	err := m.db.WithContext(ctx).
		Where("status IN ? AND next_attempt_at <= ? AND (lease_until IS NULL OR lease_until < ?) AND (ready = ? OR created_at <= ?)", []string{"pending", "sending"}, now, now, true, grace).
		Order("id ASC").Limit(limit).Find(&tasks).Error
	return tasks, err
}

func (m *ReplicateTaskManager) Claim(ctx context.Context, id int64, owner string) (bool, error) {
	now := time.Now().UTC()
	grace := now.Add(-replicatePreparedGrace)
	res := m.db.WithContext(ctx).Model(&domain.RadiusReplicateTask{}).
		Where("id = ? AND status IN ? AND next_attempt_at <= ? AND (ready = ? OR created_at <= ?) AND (lease_until IS NULL OR lease_until < ?)",
			id, []string{"pending", "sending"}, now, true, grace, now).
		Updates(map[string]interface{}{"status": "sending", "lease_owner": owner, "lease_until": now.Add(replicateLeaseTTL)})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (m *ReplicateTaskManager) complete(ctx context.Context, task *domain.RadiusReplicateTask, owner, status, response, message string) error {
	now := time.Now().UTC()
	updates := map[string]interface{}{
		"status": status, "response_code": response, "error": message,
		"lease_owner": "", "lease_until": time.Time{}, "finished_at": now,
	}
	if status == "pending" {
		updates["finished_at"] = time.Time{}
		updates["next_attempt_at"] = now.Add(replicateRetryDelay)
	}
	if status == "sent" {
		updates["sent_at"] = now
	}
	res := m.db.WithContext(ctx).Model(&domain.RadiusReplicateTask{}).
		Where("id = ? AND lease_owner = ? AND lease_until > ?", task.ID, owner, now).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("replicate outbox: lease lost; result discarded")
	}
	return nil
}

func (m *ReplicateTaskManager) Execute(ctx context.Context, task *domain.RadiusReplicateTask, owner string) error {
	if m.resolveSecret == nil {
		return errors.New("replicate outbox: managed secret resolver is required")
	}
	up, secret, err := m.resolveSecret(ctx, task.UpstreamID)
	if err != nil || up == nil || secret == "" {
		message := "resolve target secret failed"
		if err != nil {
			message += ": " + err.Error()
		}
		if persistErr := m.complete(ctx, task, owner, "pending", "", message); persistErr != nil {
			return persistErr
		}
		return errors.New(message)
	}
	var attrs []replicateAttributeSnapshot
	if err := json.Unmarshal(task.AttributesJSON, &attrs); err != nil {
		return m.complete(ctx, task, owner, "failed", "", "decode request attributes: "+err.Error())
	}
	if len(task.PacketAuthenticator) != 16 {
		return m.complete(ctx, task, owner, "failed", "", "invalid persisted request authenticator")
	}
	packet := radius.New(radius.Code(task.PacketCode), []byte(secret))
	packet.Identifier = uint8(task.PacketIdentifier)
	copy(packet.Authenticator[:], task.PacketAuthenticator)
	for _, attr := range attrs {
		packet.Add(radius.Type(attr.Type), radius.Attribute(attr.Value))
	}
	target := &domain.RadiusUpstream{ID: up.ID, Name: task.UpstreamName, Addr: task.UpstreamAddr, Secret: secret}
	packet, err = proxy.BuildReplicaPacketSnapshot(packet, target, task.EnrichClass, uint8(task.PacketIdentifier), packet.Authenticator)
	if err != nil {
		return m.complete(ctx, task, owner, "failed", "", err.Error())
	}
	addr := net.JoinHostPort(task.UpstreamAddr, strconv.Itoa(task.UpstreamPort))
	var response *radius.Packet
	var sendErr error
	for attempt := 0; attempt < 2 && task.Attempts < replicateMaxAttempts; attempt++ {
		res := m.db.WithContext(ctx).Model(&domain.RadiusReplicateTask{}).
			Where("id = ? AND lease_owner = ? AND lease_until > ?", task.ID, owner, time.Now().UTC()).
			UpdateColumn("attempts", gorm.Expr("attempts + 1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("replicate outbox: lease lost before send")
		}
		task.Attempts++
		attemptCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		response, sendErr = m.exchange(attemptCtx, packet, addr)
		cancel()
		if sendErr == nil {
			break
		}
	}
	if sendErr == nil && response != nil {
		expected := response.Code == radius.CodeAccessAccept ||
			response.Code == radius.CodeAccessReject ||
			response.Code == radius.CodeAccessChallenge
		if task.PacketCode == int(radius.CodeAccountingRequest) {
			expected = response.Code == radius.CodeAccountingResponse
		}
		if !expected {
			return m.complete(ctx, task, owner, "failed", response.Code.String(), "unexpected RADIUS response code for mirrored request")
		}
		return m.complete(ctx, task, owner, "sent", response.Code.String(), "")
	}
	if task.Attempts >= replicateMaxAttempts {
		message := "replicate delivery outcome unknown after retry budget"
		if sendErr != nil {
			message += ": " + sendErr.Error()
		}
		return m.complete(ctx, task, owner, "unknown", "", message)
	}
	message := "replicate exchange failed"
	if sendErr != nil {
		message += ": " + sendErr.Error()
	}
	return m.complete(ctx, task, owner, "pending", "", message)
}

func (m *ReplicateTaskManager) ProcessPending(ctx context.Context, limit int) (int, error) {
	tasks, err := m.Pending(ctx, limit)
	if err != nil {
		return 0, err
	}
	owner := fmt.Sprintf("replicate-%d", common.UUIDint64())
	processed := 0
	var firstErr error
	for i := range tasks {
		if ctx.Err() != nil {
			break
		}
		claimed, claimErr := m.Claim(ctx, tasks[i].ID, owner)
		if claimErr != nil {
			if firstErr == nil {
				firstErr = claimErr
			}
			continue
		}
		if !claimed {
			continue
		}
		if err := m.Execute(ctx, &tasks[i], owner); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		processed++
	}
	return processed, firstErr
}

// ReplicateRemoteAddr extracts the request's peer address for the durable key.
func ReplicateRemoteAddr(addr net.Addr) string {
	if addr == nil {
		return ""
	}
	return addr.String()
}

// ReplicatePacketCode is used by management diagnostics without exposing the
// raw packet snapshot.
func ReplicatePacketCode(task *domain.RadiusReplicateTask) radius.Code {
	if task == nil {
		return 0
	}
	return radius.Code(task.PacketCode)
}

