package radiusd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
)

// AccountSessionTerminator implements the billing.SessionTerminator hook without
// making the billing package depend on radiusd. It looks up every online session
// belonging to an account and sends an RFC 5176 Disconnect-Request to the NAS
// hosting each one. Per-action audit rows are written through the durable CoA
// task manager so a scheduled suspension survives a process restart.
type AccountSessionTerminator struct {
	service *RadiusService
	coa     *CoAService
	db      *gorm.DB
}

// NewAccountSessionTerminator builds the credit-control enforcement adapter.
// A nil RadiusService or database makes termination fail closed.
func NewAccountSessionTerminator(service *RadiusService, db *gorm.DB) *AccountSessionTerminator {
	return &AccountSessionTerminator{
		service: service,
		coa:     NewCoAService(service, WithCoATimeout(3*time.Second), WithCoARetries(1)),
		db:      db,
	}
}

// TerminateAccountSessions disconnects all live sessions for username. It returns
// an error only when the whole operation could not be attempted; individual
// session failures are aggregated so the caller still records the suspension
// decision and can retry via the durable CoA task queue.
func (t *AccountSessionTerminator) TerminateAccountSessions(ctx context.Context, username, reason string) error {
	if t.service == nil || t.db == nil {
		return errors.New("credit terminator: radius service or database unavailable")
	}
	var sessions []domain.RadiusOnline
	if err := t.db.WithContext(ctx).Where("username = ?", username).Find(&sessions).Error; err != nil {
		return fmt.Errorf("credit terminator: load sessions for %s: %w", username, err)
	}
	if len(sessions) == 0 {
		return nil
	}

	var failures []string
	manager := NewCoATaskManager(t.db)
	for i := range sessions {
		session := sessions[i]
		nas, err := t.service.GetNas(session.NasAddr, session.NasId)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: nas: %v", session.AcctSessionId, err))
			continue
		}
		target := CoATargetFromNas(nas)
		identity := SessionIdentityFromOnline(&session)
		identityJSON, err := json.Marshal(identity)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: identity: %v", session.AcctSessionId, err))
			continue
		}

		// Durable outbox first: a crash after the packet is sent but before the
		// reply is stored can still be retried with the original Identifier.
		task := &domain.RadiusCoATask{
			ID:             common.UUIDint64(),
			SessionID:      session.ID,
			AcctSessionID:  identity.AcctSessionID,
			Username:       identity.Username,
			NasAddr:        target.Addr,
			NasID:          identity.NasIdentifier,
			NasPort:        target.Port,
			Action:         string(CoAActionDisconnect),
			IdentityJSON:   string(identityJSON),
			AttributesJSON: `{"reason":"credit-control"}`,
			OperatorName:   "credit-control",
			Status:         "pending",
			CreatedAt:      time.Now().UTC(),
		}
		if reason != "" {
			task.AttributesJSON = fmt.Sprintf(`{"reason":%q}`, reason)
		}
		if err := manager.Create(ctx, task); err != nil {
			failures = append(failures, fmt.Sprintf("%s: outbox: %v", session.AcctSessionId, err))
			continue
		}

		result, err := t.coa.Disconnect(ctx, target, identity)
		if finishErr := manager.Complete(ctx, task.ID, result, err); finishErr != nil {
			failures = append(failures, fmt.Sprintf("%s: outbox complete: %v", session.AcctSessionId, finishErr))
		}
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: disconnect: %v", session.AcctSessionId, err))
		}
	}
	if len(failures) > 0 {
		return errors.New("credit terminator: " + failures[0] + fmt.Sprintf(" (%d failures)", len(failures)))
	}
	return nil
}
