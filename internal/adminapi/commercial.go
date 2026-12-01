package adminapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/billing"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/webserver"
)

// Commercial billing API: statements, invoices, credit control and exports.

type statementGeneratePayload struct {
	Period    string `json:"period" validate:"required,len=7"`
	AccountID int64  `json:"account_id,string" validate:"omitempty,gte=0"`
}

type invoiceCreatePayload struct {
	AccountID   int64  `json:"account_id,string" validate:"required,gt=0"`
	StatementID int64  `json:"statement_id,string" validate:"omitempty,gte=0"`
	AmountFen   int64  `json:"amount_fen,string" validate:"omitempty,gte=0"`
	BuyerName   string `json:"buyer_name" validate:"omitempty,max=128"`
	BuyerTaxNo  string `json:"buyer_tax_no" validate:"omitempty,max=64"`
}

type creditControlPayload struct {
	billing.CreditThresholds
	At string `json:"at"`
}

type creditPolicyPayload struct {
	CreditLimitFen  int64 `json:"credit_limit_fen,string" validate:"omitempty,gte=0"`
	BillingCycleDay int   `json:"billing_cycle_day" validate:"omitempty,gte=1,lte=28"`
	AutoSuspend     bool  `json:"auto_suspend"`
}

func commercialOperator(c echo.Context) string {
	if operator, err := resolveOperatorFromContext(c); err == nil && operator != nil {
		return operator.Username
	}
	return "admin-api"
}

func ListStatements(c echo.Context) error {
	page, size := pageParams(c)
	period := c.QueryParam("period")
	q := GetDB(c).Model(&domain.BillingStatement{})
	if period != "" {
		q = q.Where("period = ?", period)
	}
	if username := c.QueryParam("username"); username != "" {
		q = q.Where("username LIKE ?", "%"+username+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count statements", err.Error())
	}
	var rows []domain.BillingStatement
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list statements", err.Error())
	}
	return paged(c, rows, total, page, size)
}

func GenerateStatements(c echo.Context) error {
	var payload statementGeneratePayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	result, err := billingEngine(c).GenerateStatements(c.Request().Context(), payload.Period, payload.AccountID)
	if errors.Is(err, billing.ErrInvalidPeriod) {
		return fail(c, http.StatusBadRequest, "INVALID_PERIOD", "Period must be YYYY-MM", nil)
	}
	if err != nil {
		return fail(c, http.StatusInternalServerError, "STATEMENT_FAILED", "Failed to generate statements", err.Error())
	}
	return ok(c, result)
}

func SettleStatement(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid statement id", nil)
	}
	statement, err := billingEngine(c).SettleStatement(c.Request().Context(), id, commercialOperator(c))
	if errors.Is(err, billing.ErrNotFound) {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Statement not found", nil)
	}
	if err != nil {
		return fail(c, http.StatusInternalServerError, "SETTLE_FAILED", "Failed to settle statement", err.Error())
	}
	return ok(c, statement)
}

func ExportStatements(c echo.Context) error {
	period := c.QueryParam("period")
	data, err := billingEngine(c).ExportStatementsCSV(c.Request().Context(), period)
	if errors.Is(err, billing.ErrInvalidPeriod) {
		return fail(c, http.StatusBadRequest, "INVALID_PERIOD", "Period must be YYYY-MM", nil)
	}
	if err != nil {
		return fail(c, http.StatusInternalServerError, "EXPORT_FAILED", "Failed to export statements", err.Error())
	}
	c.Response().Header().Set("Content-Disposition", "attachment; filename=statements-"+period+".csv")
	return c.Blob(http.StatusOK, "text/csv; charset=utf-8", data)
}

func ListInvoices(c echo.Context) error {
	page, size := pageParams(c)
	q := GetDB(c).Model(&domain.BillingInvoice{})
	if accountID := c.QueryParam("account_id"); accountID != "" {
		q = q.Where("account_id = ?", accountID)
	}
	if status := c.QueryParam("status"); status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count invoices", err.Error())
	}
	var rows []domain.BillingInvoice
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list invoices", err.Error())
	}
	return paged(c, rows, total, page, size)
}

func CreateInvoice(c echo.Context) error {
	var payload invoiceCreatePayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	invoice, err := billingEngine(c).CreateInvoice(c.Request().Context(), payload.AccountID,
		payload.StatementID, payload.AmountFen, payload.BuyerName, payload.BuyerTaxNo, commercialOperator(c))
	if errors.Is(err, billing.ErrNotFound) {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Account or statement not found", nil)
	}
	if errors.Is(err, billing.ErrInvalidInvoice) {
		return fail(c, http.StatusBadRequest, "INVALID_INVOICE", "Invoice amount or statement is invalid", nil)
	}
	if err != nil {
		return fail(c, http.StatusInternalServerError, "INVOICE_FAILED", "Failed to create invoice", err.Error())
	}
	return ok(c, invoice)
}

func VoidInvoice(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid invoice id", nil)
	}
	var payload struct {
		Reason string `json:"reason" validate:"omitempty,max=255"`
	}
	_ = c.Bind(&payload)
	if err := billingEngine(c).VoidInvoice(c.Request().Context(), id, payload.Reason); errors.Is(err, billing.ErrNotFound) {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Invoice not found or already paid", nil)
	} else if err != nil {
		return fail(c, http.StatusInternalServerError, "VOID_FAILED", "Failed to void invoice", err.Error())
	}
	return ok(c, map[string]interface{}{"id": id, "status": "void"})
}

func RunCreditControl(c echo.Context) error {
	var payload creditControlPayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request", nil)
	}
	if payload.Operator == "" {
		payload.Operator = commercialOperator(c)
	}
	var at time.Time
	var err error
	if payload.At != "" {
		at, err = time.Parse(time.RFC3339, payload.At)
		if err != nil {
			return fail(c, http.StatusBadRequest, "INVALID_TIME", "at must be RFC3339", nil)
		}
	}
	result, err := billingEngine(c).ApplyCreditControl(c.Request().Context(), payload.CreditThresholds, at)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_THRESHOLDS", "Invalid credit thresholds", err.Error())
	}
	return ok(c, result)
}

func UpdateCreditPolicy(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid account id", nil)
	}
	var payload creditPolicyPayload
	if err := c.Bind(&payload); err != nil {
		return fail(c, http.StatusBadRequest, "INVALID_REQUEST", "Unable to parse request", nil)
	}
	if err := c.Validate(&payload); err != nil {
		return handleValidationError(c, err)
	}
	res := GetDB(c).Model(&domain.BillingAccount{}).Where("id = ?", id).Updates(map[string]interface{}{
		"credit_limit_fen":  payload.CreditLimitFen,
		"billing_cycle_day": payload.BillingCycleDay,
		"auto_suspend":      payload.AutoSuspend,
		"updated_at":        time.Now().UTC(),
	})
	if res.Error != nil {
		return fail(c, http.StatusInternalServerError, "UPDATE_FAILED", "Failed to update credit policy", res.Error.Error())
	}
	if res.RowsAffected == 0 {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Account not found", nil)
	}
	return ok(c, map[string]interface{}{"id": id, "auto_suspend": payload.AutoSuspend})
}

func ListCreditEvents(c echo.Context) error {
	page, size := pageParams(c)
	q := GetDB(c).Model(&domain.BillingCreditEvent{})
	if username := c.QueryParam("username"); username != "" {
		q = q.Where("username LIKE ?", "%"+username+"%")
	}
	if action := c.QueryParam("action"); action != "" {
		q = q.Where("action = ?", action)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count credit events", err.Error())
	}
	var rows []domain.BillingCreditEvent
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list credit events", err.Error())
	}
	return paged(c, rows, total, page, size)
}

func registerCommercialRoutes() {
	webserver.ApiGET("/billing/credit-events", ListCreditEvents)
	webserver.ApiGET("/billing/statements", ListStatements)
	webserver.ApiPOST("/billing/statements/generate", GenerateStatements, requireAdmin())
	webserver.ApiPOST("/billing/statements/:id/settle", SettleStatement, requireAdmin())
	webserver.ApiGET("/billing/statements/export", ExportStatements)
	webserver.ApiGET("/billing/invoices", ListInvoices)
	webserver.ApiPOST("/billing/invoices", CreateInvoice, requireAdmin())
	webserver.ApiPOST("/billing/invoices/:id/void", VoidInvoice, requireAdmin())
	webserver.ApiPOST("/billing/credit-control/run", RunCreditControl, requireAdmin())
	webserver.ApiPOST("/billing/accounts/:id/credit-policy", UpdateCreditPolicy, requireAdmin())
}
