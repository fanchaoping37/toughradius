package radiusd

// Incremental session charging on the normal Accounting path.
//
// The billing engine already implements delta-based charging with per-session
// idempotency. This file wires Interim-Update and Stop packets into that engine
// using the same target-resolution policy as dead-letter replay, so a replay
// can never pick a different plan than the live charge would have used.

import (
	"context"
	"errors"
	"fmt"

	"github.com/talkincode/toughradius/v9/internal/billing"
	acctpkg "github.com/talkincode/toughradius/v9/internal/radiusd/plugins/accounting"
	"gorm.io/gorm"
	"layeh.com/radius"
	"layeh.com/radius/rfc2866"
	"layeh.com/radius/rfc2869"
)

// chargeAccountingSession charges the cumulative counters carried by an
// Interim-Update or Stop packet. The second return value reports whether a
// billable target was found and a charge was attempted: (false, nil) means the
// username has no billing account or active subscription, which is not an
// error and must not turn the packet into a dead letter.
//
// Accounting-Start is deliberately skipped: its counters are zero, so there
// is no delta to charge. Accounting-On/Off carry no session usage at all.
func chargeAccountingSession(ctx context.Context, db *gorm.DB, username string, r *radius.Request) (bool, error) {
	if db == nil || r == nil || r.Packet == nil {
		return false, nil
	}
	statusType := rfc2866.AcctStatusType_Get(r.Packet)
	if statusType != rfc2866.AcctStatusType_Value_InterimUpdate &&
		statusType != rfc2866.AcctStatusType_Value_Stop {
		return false, nil
	}

	sessionID := rfc2866.AcctSessionID_GetString(r.Packet)
	if sessionID == "" {
		return false, fmt.Errorf("accounting charge: missing Acct-Session-Id")
	}

	engine := billing.NewEngine(db)
	eventTime := acctpkg.EventTime(r.Packet)
	accountID, planID, err := engine.ResolveChargeTarget(ctx, username, eventTime)
	if errors.Is(err, billing.ErrNoBillableTarget) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	input := acctpkg.GigawordOctets(
		uint32(rfc2866.AcctInputOctets_Get(r.Packet)),
		uint32(rfc2869.AcctInputGigawords_Get(r.Packet)))
	output := acctpkg.GigawordOctets(
		uint32(rfc2866.AcctOutputOctets_Get(r.Packet)),
		uint32(rfc2869.AcctOutputGigawords_Get(r.Packet)))

	_, err = engine.ChargeSession(ctx, billing.ChargeRequest{
		AccountID: accountID,
		SessionID: sessionID,
		PlanID:    planID,
		EventTime: eventTime,
		Seconds:   int64(rfc2866.AcctSessionTime_Get(r.Packet)),
		Bytes:     input + output,
	})
	if err != nil {
		return true, err
	}
	return true, nil
}
