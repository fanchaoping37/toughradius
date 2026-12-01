package billing

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
)

type countingTerminator struct {
	usernames []string
}

func (t *countingTerminator) TerminateAccountSessions(ctx context.Context, username, reason string) error {
	t.usernames = append(t.usernames, username)
	return nil
}

func TestGenerateStatementsSettleInvoiceAndExport(t *testing.T) {
	e, db := testEngine(t)
	ctx := context.Background()
	acct, err := e.CreateAccount(ctx, "alice", "Alice", 7000, 0, 0)
	require.NoError(t, err)

	at := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&domain.BillingLedgerEntry{
		EntryNo: "recharge:order-1:payment-1:credit", BizType: "recharge", RefID: "order-1",
		AccountID: acct.ID, Direction: DirectionCredit, AccountCode: AccountLiabilityPrepay,
		AmountFen: 10000, Currency: ledgerCurrency, CreatedAt: at,
	}).Error)
	require.NoError(t, db.Create(&domain.BillingLedgerEntry{
		EntryNo: "usage:session-1:credit", BizType: "usage", RefID: "session-1",
		AccountID: acct.ID, Direction: DirectionCredit, AccountCode: AccountRevenueService,
		AmountFen: 3000, Currency: ledgerCurrency, CreatedAt: at.Add(time.Hour),
	}).Error)

	first, err := e.GenerateStatements(ctx, "2026-11", acct.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, first.Generated)
	assert.Equal(t, 0, first.Existing)

	var statement domain.BillingStatement
	require.NoError(t, db.Where("account_id = ? AND period = ?", acct.ID, "2026-11").First(&statement).Error)
	assert.Equal(t, int64(10000), statement.PaymentsFen)
	assert.Equal(t, int64(3000), statement.ChargesFen)
	assert.Equal(t, int64(7000), statement.ClosingCashFen)

	again, err := e.GenerateStatements(ctx, "2026-11", acct.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, again.Generated)
	assert.Equal(t, 1, again.Existing)

	settled, err := e.SettleStatement(ctx, statement.ID, "tester")
	require.NoError(t, err)
	assert.Equal(t, "settled", settled.Status)

	invoice, err := e.CreateInvoice(ctx, acct.ID, statement.ID, 0, "Alice", "", "tester")
	require.NoError(t, err)
	assert.Equal(t, int64(3000), invoice.AmountFen)
	assert.True(t, strings.HasPrefix(invoice.InvoiceNo, "INV-"))

	require.NoError(t, e.VoidInvoice(ctx, invoice.ID, "test void"))
	var reloaded domain.BillingInvoice
	require.NoError(t, db.First(&reloaded, invoice.ID).Error)
	assert.Equal(t, "void", reloaded.Status)

	csvBytes, err := e.ExportStatementsCSV(ctx, "2026-11")
	require.NoError(t, err)
	assert.Contains(t, string(csvBytes), "alice")
	assert.Contains(t, string(csvBytes), "3000")

	_, err = e.GenerateStatements(ctx, "2026-1", acct.ID)
	assert.ErrorIs(t, err, ErrInvalidPeriod)
}

func TestApplyCreditControlSuspendsRestoresAndDeduplicates(t *testing.T) {
	e, db := testEngine(t)
	ctx := context.Background()
	acct, err := e.CreateAccount(ctx, "low-balance", "Low", 100, 0, 0)
	require.NoError(t, err)
	require.NoError(t, db.Model(&domain.BillingAccount{}).Where("id = ?", acct.ID).
		Update("auto_suspend", true).Error)

	terminator := &countingTerminator{}
	e.SetSessionTerminator(terminator)
	now := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	thresholds := CreditThresholds{WarnFen: 1000, SuspendFen: 200, RestoreFen: 5000, Operator: "tester", Reason: "low balance"}

	first, err := e.ApplyCreditControl(ctx, thresholds, now)
	require.NoError(t, err)
	assert.Equal(t, 1, first.Suspended)
	assert.Equal(t, 1, first.Terminated)
	assert.Equal(t, []string{"low-balance"}, terminator.usernames)

	var suspended domain.BillingAccount
	require.NoError(t, db.First(&suspended, acct.ID).Error)
	assert.Equal(t, "suspended", suspended.Status)

	second, err := e.ApplyCreditControl(ctx, thresholds, now.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 0, second.Suspended)
	var events int64
	require.NoError(t, db.Model(&domain.BillingCreditEvent{}).Where("account_id = ?", acct.ID).Count(&events).Error)
	assert.Equal(t, int64(1), events, "same-day credit events must be idempotent")

	require.NoError(t, db.Model(&domain.BillingAccount{}).Where("id = ?", acct.ID).
		Update("cash_fen", 6000).Error)
	restored, err := e.ApplyCreditControl(ctx, thresholds, now.Add(2*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, restored.Restored)
	require.NoError(t, db.First(&suspended, acct.ID).Error)
	assert.Equal(t, "normal", suspended.Status)

	_, err = e.ApplyCreditControl(ctx, CreditThresholds{WarnFen: 100, SuspendFen: 200, RestoreFen: 5000}, now)
	assert.Error(t, err, fmt.Sprintf("invalid thresholds must fail: %v", err))
}
