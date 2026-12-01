// Package billing commercial closure: monthly statements, invoices, credit
// control and CSV export. All monetary values remain integer fen.
package billing

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/pkg/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrInvalidPeriod means the caller did not supply an exact YYYY-MM period.
	ErrInvalidPeriod = errors.New("billing: period must be YYYY-MM")
	// ErrInvalidInvoice means the invoice amount or source is unusable.
	ErrInvalidInvoice = errors.New("billing: invalid invoice")
)

// StatementResult summarizes one GenerateStatements call.
type StatementResult struct {
	Period    string  `json:"period"`
	Generated int     `json:"generated"`
	Existing  int     `json:"existing"`
	Accounts  []int64 `json:"account_ids,string"`
}

func periodBounds(period string) (time.Time, time.Time, error) {
	start, err := time.Parse("2006-01", period)
	if err != nil || start.Format("2006-01") != period {
		return time.Time{}, time.Time{}, ErrInvalidPeriod
	}
	return start.UTC(), start.UTC().AddDate(0, 1, 0), nil
}

func sumLedger(ctx context.Context, db *gorm.DB, accountID int64, bizType, direction, accountCode string, start, end *time.Time) (int64, error) {
	q := db.WithContext(ctx).Model(&domain.BillingLedgerEntry{}).
		Where("account_id = ? AND biz_type = ? AND direction = ? AND account_code = ?",
			accountID, bizType, direction, accountCode)
	if start != nil {
		q = q.Where("created_at >= ?", *start)
	}
	if end != nil {
		q = q.Where("created_at < ?", *end)
	}
	var total int64
	if err := q.Select("COALESCE(SUM(amount_fen), 0)").Scan(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func cashBefore(ctx context.Context, db *gorm.DB, accountID int64, start time.Time) (int64, error) {
	recharge, err := sumLedger(ctx, db, accountID, "recharge", DirectionCredit, AccountLiabilityPrepay, nil, &start)
	if err != nil {
		return 0, err
	}
	usage, err := sumLedger(ctx, db, accountID, "usage", DirectionDebit, AccountLiabilityPrepay, nil, &start)
	if err != nil {
		return 0, err
	}
	refunds, err := sumLedger(ctx, db, accountID, "refund", DirectionDebit, AccountExpenseRefund, nil, &start)
	if err != nil {
		return 0, err
	}
	return recharge - usage - refunds, nil
}

// GenerateStatements builds one idempotent statement per account for a month.
// accountID == 0 means all accounts. Re-running an existing period is a no-op.
func (e *Engine) GenerateStatements(ctx context.Context, period string, accountID int64) (StatementResult, error) {
	result := StatementResult{Period: period}
	start, end, err := periodBounds(period)
	if err != nil {
		return result, err
	}

	query := e.db.WithContext(ctx).Model(&domain.BillingAccount{}).Order("id ASC")
	if accountID > 0 {
		query = query.Where("id = ?", accountID)
	}
	var accounts []domain.BillingAccount
	if err := query.Find(&accounts).Error; err != nil {
		return result, err
	}
	if accountID > 0 && len(accounts) == 0 {
		return result, ErrNotFound
	}

	now := time.Now().UTC()
	err = e.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, account := range accounts {
			opening, err := cashBefore(ctx, tx, account.ID, start)
			if err != nil {
				return err
			}
			payments, err := sumLedger(ctx, tx, account.ID, "recharge", DirectionCredit, AccountLiabilityPrepay, &start, &end)
			if err != nil {
				return err
			}
			charges, err := sumLedger(ctx, tx, account.ID, "usage", DirectionCredit, AccountRevenueService, &start, &end)
			if err != nil {
				return err
			}
			refunds, err := sumLedger(ctx, tx, account.ID, "refund", DirectionDebit, AccountExpenseRefund, &start, &end)
			if err != nil {
				return err
			}
			closing := opening + payments - charges - refunds
			row := domain.BillingStatement{
				AccountID: account.ID, Username: account.Username, Period: period,
				OpeningCashFen: opening, PaymentsFen: payments, ChargesFen: charges,
				RefundsFen: refunds, ClosingCashFen: closing, Status: "open",
				GeneratedAt: now, CreatedAt: now, UpdatedAt: now,
			}
			res := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "account_id"}, {Name: "period"}},
				DoNothing: true,
			}).Create(&row)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				result.Existing++
			} else {
				result.Generated++
				result.Accounts = append(result.Accounts, account.ID)
			}
		}
		return nil
	})
	return result, err
}

// SettleStatement marks an open statement settled. It never rewrites amounts.
func (e *Engine) SettleStatement(ctx context.Context, statementID int64, operator string) (*domain.BillingStatement, error) {
	var statement domain.BillingStatement
	if err := e.db.WithContext(ctx).First(&statement, statementID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if statement.Status == "settled" {
		return &statement, nil
	}
	now := time.Now().UTC()
	if err := e.db.WithContext(ctx).Model(&domain.BillingStatement{}).
		Where("id = ? AND status = ?", statementID, "open").
		Updates(map[string]interface{}{"status": "settled", "settled_at": now, "updated_at": now}).Error; err != nil {
		return nil, err
	}
	statement.Status = "settled"
	statement.SettledAt = now
	return &statement, nil
}

// CreateInvoice issues an invoice. When statementID is non-zero, the statement
// must exist and belong to the same account; its period and amount are used.
func (e *Engine) CreateInvoice(ctx context.Context, accountID, statementID, amountFen int64, buyerName, buyerTaxNo, operator string) (*domain.BillingInvoice, error) {
	var account domain.BillingAccount
	if err := e.db.WithContext(ctx).First(&account, accountID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	period := ""
	if statementID > 0 {
		var statement domain.BillingStatement
		if err := e.db.WithContext(ctx).First(&statement, statementID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		if statement.AccountID != accountID {
			return nil, ErrInvalidInvoice
		}
		period = statement.Period
		amountFen = statement.ChargesFen + statement.RefundsFen
	}
	if amountFen <= 0 {
		return nil, ErrInvalidInvoice
	}

	now := time.Now().UTC()
	invoice := domain.BillingInvoice{
		InvoiceNo: fmt.Sprintf("INV-%d", common.UUIDint64()),
		AccountID: accountID, StatementID: statementID, Period: period,
		AmountFen: amountFen, BuyerName: buyerName, BuyerTaxNo: buyerTaxNo,
		Status: "issued", IssuedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := e.db.WithContext(ctx).Create(&invoice).Error; err != nil {
		return nil, err
	}
	return &invoice, nil
}

// VoidInvoice cancels an invoice that has not been paid.
func (e *Engine) VoidInvoice(ctx context.Context, invoiceID int64, reason string) error {
	result := e.db.WithContext(ctx).Model(&domain.BillingInvoice{}).
		Where("id = ? AND status <> ?", invoiceID, "paid").
		Updates(map[string]interface{}{
			"status": "void", "remark": reason, "updated_at": time.Now().UTC(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ExportStatementsCSV returns a period's statements as a deterministic CSV.
func (e *Engine) ExportStatementsCSV(ctx context.Context, period string) ([]byte, error) {
	if _, _, err := periodBounds(period); err != nil {
		return nil, err
	}
	var rows []domain.BillingStatement
	if err := e.db.WithContext(ctx).Where("period = ?", period).Order("account_id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	buf := &bytes.Buffer{}
	writer := csv.NewWriter(buf)
	header := []string{"account_id", "username", "period", "opening_cash_fen", "payments_fen", "charges_fen", "refunds_fen", "closing_cash_fen", "status"}
	if err := writer.Write(header); err != nil {
		return nil, err
	}
	for _, row := range rows {
		record := []string{
			strconv.FormatInt(row.AccountID, 10), row.Username, row.Period,
			strconv.FormatInt(row.OpeningCashFen, 10), strconv.FormatInt(row.PaymentsFen, 10),
			strconv.FormatInt(row.ChargesFen, 10), strconv.FormatInt(row.RefundsFen, 10),
			strconv.FormatInt(row.ClosingCashFen, 10), row.Status,
		}
		if err := writer.Write(record); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return buf.Bytes(), writer.Error()
}

// CreditThresholds drives automated credit control. Warn and suspend compare
// the current cash balance; restore returns a suspended account to normal.
type CreditThresholds struct {
	WarnFen    int64  `json:"warn_fen,string"`
	SuspendFen int64  `json:"suspend_fen,string"`
	RestoreFen int64  `json:"restore_fen,string"`
	Operator   string `json:"operator"`
	Reason     string `json:"reason"`
}

// CreditControlResult reports policy decisions, not only database errors.
type CreditControlResult struct {
	Scanned    int      `json:"scanned"`
	Warned     int      `json:"warned"`
	Suspended  int      `json:"suspended"`
	Restored   int      `json:"restored"`
	Terminated int      `json:"terminated"`
	Errors     []string `json:"errors"`
}

// ApplyCreditControl evaluates all non-frozen accounts and writes immutable
// credit events. Session termination is delegated to the injected terminator;
// a transport failure does not roll back the suspension decision.
func (e *Engine) ApplyCreditControl(ctx context.Context, thresholds CreditThresholds, now time.Time) (CreditControlResult, error) {
	result := CreditControlResult{}
	if thresholds.WarnFen < thresholds.SuspendFen {
		return result, errors.New("billing: warn threshold must be >= suspend threshold")
	}
	if thresholds.RestoreFen < thresholds.WarnFen {
		return result, errors.New("billing: restore threshold must be >= warn threshold")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var accounts []domain.BillingAccount
	if err := e.db.WithContext(ctx).Where("status IN ?", []string{"normal", "suspended"}).Find(&accounts).Error; err != nil {
		return result, err
	}
	result.Scanned = len(accounts)
	date := now.UTC().Format("2006-01-02")
	operator := thresholds.Operator
	if operator == "" {
		operator = "credit-control"
	}

	for _, account := range accounts {
		action, threshold := "", int64(0)
		switch {
		case account.Status == "suspended" && account.CashFen >= thresholds.RestoreFen:
			action, threshold = "restore", thresholds.RestoreFen
		case account.Status == "normal" && account.AutoSuspend && account.CashFen <= thresholds.SuspendFen:
			action, threshold = "suspend", thresholds.SuspendFen
		case account.Status == "normal" && account.CashFen <= thresholds.WarnFen:
			action, threshold = "warn", thresholds.WarnFen
		}
		if action == "" {
			continue
		}

		terminated := false
		if action == "suspend" && e.terminator != nil {
			if err := e.terminator.TerminateAccountSessions(ctx, account.Username, thresholds.Reason); err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", account.Username, err))
			} else {
				terminated = true
				result.Terminated++
			}
		}

		event := domain.BillingCreditEvent{
			AccountID: account.ID, Username: account.Username, Action: action,
			BalanceFen: account.CashFen, ThresholdFen: threshold, Terminated: terminated,
			Reason:        thresholds.Reason,
			IdempotentKey: fmt.Sprintf("credit:%s:%s:%s", account.Username, action, date),
			CreatedAt:     now.UTC(),
		}
		if err := e.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "idempotent_key"}},
			DoNothing: true,
		}).Create(&event).Error; err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s credit event: %v", account.Username, err))
			continue
		}

		updates := map[string]interface{}{"updated_at": now.UTC()}
		switch action {
		case "suspend":
			updates["status"] = "suspended"
			result.Suspended++
		case "restore":
			updates["status"] = "normal"
			result.Restored++
		case "warn":
			result.Warned++
		}
		if action != "warn" {
			if err := e.db.WithContext(ctx).Model(&domain.BillingAccount{}).Where("id = ?", account.ID).Updates(updates).Error; err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("%s status: %v", account.Username, err))
			}
		}
	}
	return result, nil
}
