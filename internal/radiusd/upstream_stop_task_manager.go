package radiusd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

const (
	upstreamStopLeaseTTL = 45 * time.Second
	upstreamStopMaxAttempts = 8
)

// UpstreamStopTaskManager persists and dispatches upstream Accounting-Stop
// messages. The same Identifier and Event-Timestamp are reused on retries,
// making the retransmitted RADIUS request byte-stable for peer deduplication.
type UpstreamStopTaskManager struct {
	db *gorm.DB
	resolveSecret func(context.Context, int64) (*domain.RadiusUpstream, string, error)
	exchange func(context.Context, *radius.Packet, string) (*radius.Packet, error)
}

func NewUpstreamStopTaskManager(db *gorm.DB) *UpstreamStopTaskManager {
	return &UpstreamStopTaskManager{
		db: db,
		exchange: func(ctx context.Context, packet *radius.Packet, addr string) (*radius.Packet, error) {
			client := &radius.Client{Retry: 0, MaxPacketErrors: 1}
			return client.Exchange(ctx, packet, addr)
		},
	}
}

func (m *UpstreamStopTaskManager) WithSecretResolver(fn func(context.Context, int64) (*domain.RadiusUpstream, string, error)) *UpstreamStopTaskManager {
	m.resolveSecret = fn
	return m
}

// Enqueue writes the Stop intent before any upstream network operation. The
// unique key prevents duplicate jobs for a retransmitted local Stop.
func (m *UpstreamStopTaskManager) Enqueue(ctx context.Context, task *domain.RadiusUpstreamStopTask) error {
	if m == nil || m.db == nil || task == nil || task.UpstreamID <= 0 ||
		task.UpstreamAddr == "" || task.AcctSessionID == "" || task.UpstreamPort <= 0 {
		return errors.New("upstream stop outbox: incomplete task")
	}
	if task.ID == 0 {
		task.ID = common.UUIDint64()
	}
	if task.Identifier == 0 {
		var b [1]byte
		if _, err := rand.Read(b[:]); err != nil {
			return fmt.Errorf("upstream stop outbox: identifier: %w", err)
		}
		task.Identifier = int(b[0])
	}
	if task.EventTimestamp.IsZero() {
		task.EventTimestamp = time.Now().UTC()
	}
	if task.Status == "" {
		task.Status = "pending"
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = time.Now().UTC()
	}
	if task.DedupKey == "" {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%s", task.UpstreamID, task.NASIP, task.AcctSessionID)))
		task.DedupKey = hex.EncodeToString(sum[:])
	}
	return m.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "dedup_key"}}, DoNothing: true}).Create(task).Error
}

func (m *UpstreamStopTaskManager) Claim(ctx context.Context, id int64, owner string) (bool, error) {
	now := time.Now().UTC()
	res := m.db.WithContext(ctx).Model(&domain.RadiusUpstreamStopTask{}).
		Where("id = ? AND status IN ? AND (lease_until IS NULL OR lease_until < ?)",
			id, []string{"pending", "sending"}, now).
		Updates(map[string]interface{}{"status": "sending", "lease_owner": owner, "lease_until": now.Add(upstreamStopLeaseTTL)})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (m *UpstreamStopTaskManager) Pending(ctx context.Context, limit int) ([]domain.RadiusUpstreamStopTask, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var tasks []domain.RadiusUpstreamStopTask
	err := m.db.WithContext(ctx).
		Where("status IN ? AND (lease_until IS NULL OR lease_until < ?)", []string{"pending", "sending"}, time.Now().UTC()).
		Order("id ASC").Limit(limit).Find(&tasks).Error
	return tasks, err
}

func (m *UpstreamStopTaskManager) complete(ctx context.Context, task *domain.RadiusUpstreamStopTask, owner, status, response, message string) error {
	now := time.Now().UTC()
	updates := map[string]interface{}{
		"status": status, "response_code": response, "error": message,
		"attempts": task.Attempts,
		"lease_owner": "", "lease_until": time.Time{}, "finished_at": now,
	}
	if status == "pending" {
		updates["finished_at"] = time.Time{}
	}
	res := m.db.WithContext(ctx).Model(&domain.RadiusUpstreamStopTask{}).
		Where("id = ? AND lease_owner = ? AND lease_until > ?", task.ID, owner, now).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("upstream stop outbox: lease lost; result discarded")
	}
	return nil
}

func (m *UpstreamStopTaskManager) Execute(ctx context.Context, task *domain.RadiusUpstreamStopTask, owner string) error {
	if m.resolveSecret == nil {
		return errors.New("upstream stop outbox: managed secret resolver is required")
	}
	up, secret, err := m.resolveSecret(ctx, task.UpstreamID)
	if err != nil {
		if persistErr := m.complete(ctx, task, owner, "pending", "", "resolve upstream secret: "+err.Error()); persistErr != nil {
			return persistErr
		}
		return fmt.Errorf("upstream stop outbox: resolve upstream secret: %w", err)
	}
	if up == nil || secret == "" {
		message := "resolved upstream identity or secret is empty"
		if persistErr := m.complete(ctx, task, owner, "pending", "", message); persistErr != nil {
			return persistErr
		}
		return errors.New("upstream stop outbox: " + message)
	}
	up = &domain.RadiusUpstream{ID: up.ID, Name: task.UpstreamName, Addr: task.UpstreamAddr, Secret: secret}
	packet, err := proxy.BuildUpstreamAcctStop(up, proxy.UpstreamStopIdentity{
		Username: task.Username, SessionID: task.AcctSessionID, NASIP: task.NASIP,
		NASPortID: task.NASPortID, CallingStation: task.CallingStation,
		SessionTime: task.SessionTime, InputOctets: task.InputOctets,
		OutputOctets: task.OutputOctets, TerminateCause: task.TerminateCause,
		Identifier: task.Identifier, EventTimestamp: task.EventTimestamp,
	})
	if err != nil {
		return m.complete(ctx, task, owner, "failed", "", err.Error())
	}
	addr := net.JoinHostPort(task.UpstreamAddr, strconv.Itoa(task.UpstreamPort))
	var resp *radius.Packet
	var sendErr error
	for attempt := 0; attempt < 2 && task.Attempts < upstreamStopMaxAttempts; attempt++ {
		// Persist the attempt counter before the UDP exchange. A process crash
		// after transmission must not reset the retry budget on restart.
		res := m.db.WithContext(ctx).Model(&domain.RadiusUpstreamStopTask{}).
			Where("id = ? AND lease_owner = ? AND lease_until > ?", task.ID, owner, time.Now().UTC()).
			UpdateColumn("attempts", gorm.Expr("attempts + 1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("upstream stop outbox: lease lost before send")
		}
		task.Attempts++
		attemptCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		resp, sendErr = m.exchange(attemptCtx, packet, addr)
		cancel()
		if sendErr == nil {
			break
		}
	}
	if sendErr == nil && resp != nil && resp.Code == radius.CodeAccountingResponse {
		return m.complete(ctx, task, owner, "ack", resp.Code.String(), "")
	}
	if sendErr == nil && resp != nil {
		return m.complete(ctx, task, owner, "nak", resp.Code.String(), "upstream returned "+resp.Code.String())
	}
	if task.Attempts >= upstreamStopMaxAttempts {
		msg := "upstream Accounting-Stop outcome unknown after retry budget"
		if sendErr != nil {
			msg += ": " + sendErr.Error()
		}
		return m.complete(ctx, task, owner, "unknown", "", msg)
	}
	msg := "upstream Accounting-Stop exchange failed"
	if sendErr != nil {
		msg += ": " + sendErr.Error()
	}
	return m.complete(ctx, task, owner, "pending", "", msg)
}

// ProcessPending claims and sends a bounded batch. A timeout is retried with
// the identical Identifier and stable attributes; after the retry budget the
// task becomes terminal unknown for operator reconciliation.
func (m *UpstreamStopTaskManager) ProcessPending(ctx context.Context, limit int) (int, error) {
	tasks, err := m.Pending(ctx, limit)
	if err != nil {
		return 0, err
	}
	owner := fmt.Sprintf("upstream-stop-%d", common.UUIDint64())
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

// NewUpstreamStopTaskFromOnline snapshots an operator-terminated session
// after the local online row has been selected. The converted upstream username
// is supplied by the realm route and no shared secret is copied into the task.
func NewUpstreamStopTaskFromOnline(up *domain.RadiusUpstream, username string, session *domain.RadiusOnline) *domain.RadiusUpstreamStopTask {
	if up == nil || session == nil {
		return nil
	}
	return &domain.RadiusUpstreamStopTask{
		UpstreamID: up.ID, UpstreamName: up.Name, UpstreamAddr: up.Addr, UpstreamPort: proxy.UpstreamAcctPort(up),
		Username: username, AcctSessionID: session.AcctSessionId,
		NASIP: session.NasAddr, NASPortID: session.NasPortId, CallingStation: session.MacAddr,
		SessionTime: int64(session.AcctSessionTime), InputOctets: session.AcctInputTotal,
		OutputOctets: session.AcctOutputTotal,
	}
}

// NewUpstreamStopTaskFromPacket snapshots only the final accounting fields
// required by RFC 2866; no NAS/upstream shared secret is copied into the task.
func NewUpstreamStopTaskFromPacket(up *domain.RadiusUpstream, packet *radius.Packet) *domain.RadiusUpstreamStopTask {
	if up == nil || packet == nil {
		return nil
	}
	input := int64(rfc2866.AcctInputOctets_Get(packet)) + int64(rfc2869.AcctInputGigawords_Get(packet))<<32
	output := int64(rfc2866.AcctOutputOctets_Get(packet)) + int64(rfc2869.AcctOutputGigawords_Get(packet))<<32
	nasIP := rfc2865.NASIPAddress_Get(packet).String()
	return &domain.RadiusUpstreamStopTask{
		UpstreamID: up.ID, UpstreamName: up.Name, UpstreamAddr: up.Addr, UpstreamPort: proxy.UpstreamAcctPort(up),
		Username: rfc2865.UserName_GetString(packet), AcctSessionID: rfc2866.AcctSessionID_GetString(packet),
		NASIP: nasIP, NASPortID: rfc2869.NASPortID_GetString(packet),
		CallingStation: rfc2865.CallingStationID_GetString(packet),
		SessionTime: int64(rfc2866.AcctSessionTime_Get(packet)), InputOctets: input, OutputOctets: output,
		TerminateCause: int(rfc2866.AcctTerminateCause_Get(packet)),
	}
}
