package adminapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
)

// TestCommercialStatementInvoiceAndCreditEndpoints walks the commercial
// closure over HTTP: generate a monthly statement, settle it, export CSV,
// issue an invoice, void it, and run credit control.
func TestCommercialStatementInvoiceAndCreditEndpoints(t *testing.T) {
	db := setupTestDB(t)
	appCtx := setupTestApp(t, db)
	e := setupTestEcho()

	// Seed an account with cash and a usage charge in the same ledger.
	accReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/accounts",
		strings.NewReader(`{"username":"commercial-user","cash_fen":"10000"}`))
	accReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	accRec := httptest.NewRecorder()
	require.NoError(t, CreateBillingAccount(CreateTestContext(e, db, accReq, accRec, appCtx)))
	require.Equal(t, http.StatusOK, accRec.Code, accRec.Body.String())

	var account domain.BillingAccount
	require.NoError(t, db.Where("username = ?", "commercial-user").First(&account).Error)
	require.NoError(t, db.Create(&domain.BillingLedgerEntry{
		ID:          1,
		EntryNo:     "COMMERCIAL-CHARGE",
		AccountID:   account.ID,
		BizType:     "usage",
		AccountCode: "REVENUE_SERVICE",
		Direction:   "CREDIT",
		AmountFen:   3000,
	}).Error)

	// Generate statements for the current month.
	period := time.Now().UTC().Format("2006-01")
	genBody := `{"period":"` + period + `"}`
	genReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/statements/generate", strings.NewReader(genBody))
	genReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	genRec := httptest.NewRecorder()
	require.NoError(t, GenerateStatements(CreateTestContext(e, db, genReq, genRec, appCtx)))
	require.Equal(t, http.StatusOK, genRec.Code, genRec.Body.String())

	var statement domain.BillingStatement
	require.NoError(t, db.Where("account_id = ? AND period = ?", account.ID, period).First(&statement).Error)
	assert.Equal(t, int64(3000), statement.ChargesFen)

	// Regeneration is idempotent.
	genRec2 := httptest.NewRecorder()
	genReq2 := httptest.NewRequest(http.MethodPost, "/api/v1/billing/statements/generate", strings.NewReader(genBody))
	genReq2.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	require.NoError(t, GenerateStatements(CreateTestContext(e, db, genReq2, genRec2, appCtx)))
	var count int64
	require.NoError(t, db.Model(&domain.BillingStatement{}).Where("period = ?", period).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Settle the statement.
	settleReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/statements/"+
		strconv.FormatInt(statement.ID, 10)+"/settle", nil)
	settleRec := httptest.NewRecorder()
	settleCtx := CreateTestContext(e, db, settleReq, settleRec, appCtx)
	settleCtx.SetParamNames("id")
	settleCtx.SetParamValues(strconv.FormatInt(statement.ID, 10))
	require.NoError(t, SettleStatement(settleCtx))
	require.Equal(t, http.StatusOK, settleRec.Code, settleRec.Body.String())

	// Export CSV.
	exportReq := httptest.NewRequest(http.MethodGet, "/api/v1/billing/statements/export?period="+period, nil)
	exportRec := httptest.NewRecorder()
	require.NoError(t, ExportStatements(CreateTestContext(e, db, exportReq, exportRec, appCtx)))
	require.Equal(t, http.StatusOK, exportRec.Code)
	assert.Contains(t, exportRec.Body.String(), "commercial-user")
	assert.Contains(t, exportRec.Header().Get("Content-Disposition"), "statements-"+period+".csv")

	// Issue an invoice against the statement, then void it.
	invBody := `{"account_id":"` + strconv.FormatInt(account.ID, 10) + `","statement_id":"` +
		strconv.FormatInt(statement.ID, 10) + `","buyer_name":"测试单位","buyer_tax_no":"TEST-TAX"}`
	invReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/invoices", strings.NewReader(invBody))
	invReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	invRec := httptest.NewRecorder()
	require.NoError(t, CreateInvoice(CreateTestContext(e, db, invReq, invRec, appCtx)))
	require.Equal(t, http.StatusOK, invRec.Code, invRec.Body.String())

	var invoice domain.BillingInvoice
	require.NoError(t, db.Where("account_id = ?", account.ID).First(&invoice).Error)
	assert.Equal(t, int64(3000), invoice.AmountFen)
	assert.Equal(t, period, invoice.Period)

	voidReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/invoices/"+
		strconv.FormatInt(invoice.ID, 10)+"/void", strings.NewReader(`{"reason":"测试冲销"}`))
	voidReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	voidRec := httptest.NewRecorder()
	voidCtx := CreateTestContext(e, db, voidReq, voidRec, appCtx)
	voidCtx.SetParamNames("id")
	voidCtx.SetParamValues(strconv.FormatInt(invoice.ID, 10))
	require.NoError(t, VoidInvoice(voidCtx))
	require.Equal(t, http.StatusOK, voidRec.Code, voidRec.Body.String())
	require.NoError(t, db.First(&invoice, invoice.ID).Error)
	assert.Equal(t, "void", invoice.Status)

	// Credit control: balance 10000 <= warn 15000 -> warn decision recorded.
	creditReq := httptest.NewRequest(http.MethodPost, "/api/v1/billing/credit-control/run",
		strings.NewReader(`{"warn_fen":"15000","suspend_fen":"1000","restore_fen":"16000"}`))
	creditReq.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	creditRec := httptest.NewRecorder()
	require.NoError(t, RunCreditControl(CreateTestContext(e, db, creditReq, creditRec, appCtx)))
	require.Equal(t, http.StatusOK, creditRec.Code, creditRec.Body.String())
	var events int64
	require.NoError(t, db.Model(&domain.BillingCreditEvent{}).Count(&events).Error)
	assert.Equal(t, int64(1), events)

	// List endpoints return 200 with paged payload.
	listCases := []struct {
		path    string
		handler func(echo.Context) error
	}{
		{"/api/v1/billing/statements?period=" + period, ListStatements},
		{"/api/v1/billing/invoices", ListInvoices},
		{"/api/v1/billing/credit-events", ListCreditEvents},
	}
	for _, tc := range listCases {
		listReq := httptest.NewRequest(http.MethodGet, tc.path, nil)
		listRec := httptest.NewRecorder()
		require.NoError(t, tc.handler(CreateTestContext(e, db, listReq, listRec, appCtx)), tc.path)
		require.Equal(t, http.StatusOK, listRec.Code, tc.path)
		var payload Response
		require.NoError(t, json.Unmarshal(listRec.Body.Bytes(), &payload), tc.path)
	}
}
