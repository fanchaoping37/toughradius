package domain

import "time"

// BillingStatement is one account's monthly settlement summary. Amounts are
// integer fen and the unique (account_id, period) pair makes regeneration
// idempotent.
type BillingStatement struct {
	ID             int64     `json:"id,string" gorm:"primaryKey"`
	AccountID      int64     `json:"account_id,string" gorm:"index;uniqueIndex:idx_billing_statement_account_period"`
	Username       string    `json:"username" gorm:"index;size:128"`
	Period         string    `json:"period" gorm:"size:7;uniqueIndex:idx_billing_statement_account_period"`
	OpeningCashFen int64     `json:"opening_cash_fen,string"`
	PaymentsFen    int64     `json:"payments_fen,string"`
	ChargesFen     int64     `json:"charges_fen,string"`
	RefundsFen     int64     `json:"refunds_fen,string"`
	ClosingCashFen int64     `json:"closing_cash_fen,string"`
	Status         string    `json:"status" gorm:"size:16;index"` // open | settled
	SettledAt      time.Time `json:"settled_at"`
	GeneratedAt    time.Time `json:"generated_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (BillingStatement) TableName() string { return "billing_statement" }

// BillingInvoice is a formal bill issued from a statement or a manual charge.
type BillingInvoice struct {
	ID          int64     `json:"id,string" gorm:"primaryKey"`
	InvoiceNo   string    `json:"invoice_no" gorm:"uniqueIndex;size:100"`
	AccountID   int64     `json:"account_id,string" gorm:"index"`
	StatementID int64     `json:"statement_id,string" gorm:"index"`
	Period      string    `json:"period" gorm:"size:7;index"`
	AmountFen   int64     `json:"amount_fen,string"`
	TaxFen      int64     `json:"tax_fen,string"`
	BuyerName   string    `json:"buyer_name" gorm:"size:128"`
	BuyerTaxNo  string    `json:"buyer_tax_no" gorm:"size:64"`
	Status      string    `json:"status" gorm:"size:16;index"` // draft | issued | void | paid
	Remark      string    `json:"remark" gorm:"size:255"`
	IssuedAt    time.Time `json:"issued_at"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (BillingInvoice) TableName() string { return "billing_invoice" }

// BillingCreditEvent is the immutable audit trail of credit-control decisions.
// It records policy decisions, not payment facts.
type BillingCreditEvent struct {
	ID            int64     `json:"id,string" gorm:"primaryKey"`
	AccountID     int64     `json:"account_id,string" gorm:"index"`
	Username      string    `json:"username" gorm:"index;size:128"`
	Action        string    `json:"action" gorm:"size:16"` // warn | suspend | restore
	BalanceFen    int64     `json:"balance_fen,string"`
	ThresholdFen  int64     `json:"threshold_fen,string"`
	Terminated    bool      `json:"terminated"`
	Reason        string    `json:"reason" gorm:"size:255"`
	IdempotentKey string    `json:"idempotent_key" gorm:"uniqueIndex;size:200"`
	CreatedAt     time.Time `json:"created_at" gorm:"index"`
}

func (BillingCreditEvent) TableName() string { return "billing_credit_event" }
