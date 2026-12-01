package adminapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/talkincode/toughradius/v9/internal/domain"
)

// TestSessionActionAuditListAndExport verifies the read-only audit surface:
// filtered listing plus deterministic CSV / JSON export.
func TestSessionActionAuditListAndExport(t *testing.T) {
	db := setupTestDB(t)
	appCtx := setupTestApp(t, db)
	e := setupTestEcho()

	triggered := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&domain.RadiusSessionActionAudit{
		ID: 1, AcctSessionID: "audit-session-1", Action: "disconnect",
		Username: "alice", NasAddr: "10.0.0.1", Target: "10.0.0.1:3799",
		OperatorID: 7, OperatorName: "admin", OperatorIP: "192.168.1.2",
		Success: true, ResponseCode: "Disconnect-ACK", Attempts: 1,
		TriggeredAt: triggered,
	}).Error)
	require.NoError(t, db.Create(&domain.RadiusSessionActionAudit{
		ID: 2, AcctSessionID: "audit-session-2", Action: "coa",
		Username: "bob", NasAddr: "10.0.0.2", Target: "10.0.0.2:3799",
		OperatorName: "credit-control", Success: false, ResponseCode: "CoA-NAK",
		ErrorCause: 503, TimedOut: true, TriggeredAt: triggered.Add(time.Minute),
	}).Error)

	// Filtered list.
	listReq := httptest.NewRequest(http.MethodGet,
		"/api/v1/session-action-audits?username=alice&action=disconnect&success=true", nil)
	listRec := httptest.NewRecorder()
	require.NoError(t, ListSessionActionAudits(CreateTestContext(e, db, listReq, listRec, appCtx)))
	require.Equal(t, http.StatusOK, listRec.Code, listRec.Body.String())
	var payload Response
	require.NoError(t, json.Unmarshal(listRec.Body.Bytes(), &payload))
	raw, err := json.Marshal(payload.Data)
	require.NoError(t, err)
	var listed []domain.RadiusSessionActionAudit
	require.NoError(t, json.Unmarshal(raw, &listed))
	require.Len(t, listed, 1)
	assert.Equal(t, "alice", listed[0].Username)

	// CSV export with a time-range filter.
	csvReq := httptest.NewRequest(http.MethodGet,
		"/api/v1/session-action-audits/export?format=csv&from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z", nil)
	csvRec := httptest.NewRecorder()
	require.NoError(t, ExportSessionActionAudits(CreateTestContext(e, db, csvReq, csvRec, appCtx)))
	require.Equal(t, http.StatusOK, csvRec.Code, csvRec.Body.String())
	assert.Equal(t, "attachment; filename=session-action-audits.csv", csvRec.Header().Get("Content-Disposition"))
	csvBody := csvRec.Body.String()
	assert.True(t, strings.HasPrefix(csvBody, "id,session_id,acct_session_id,action"))
	assert.Contains(t, csvBody, "audit-session-1")
	assert.Contains(t, csvBody, "audit-session-2")
	assert.Contains(t, csvBody, "503")

	// JSON export.
	jsonReq := httptest.NewRequest(http.MethodGet,
		"/api/v1/session-action-audits/export?format=json&action=coa", nil)
	jsonRec := httptest.NewRecorder()
	require.NoError(t, ExportSessionActionAudits(CreateTestContext(e, db, jsonReq, jsonRec, appCtx)))
	require.Equal(t, http.StatusOK, jsonRec.Code)
	assert.Equal(t, "attachment; filename=session-action-audits.json", jsonRec.Header().Get("Content-Disposition"))
	var exported []domain.RadiusSessionActionAudit
	require.NoError(t, json.Unmarshal(jsonRec.Body.Bytes(), &exported))
	require.Len(t, exported, 1)
	assert.Equal(t, "bob", exported[0].Username)

	// Bad format is rejected.
	badReq := httptest.NewRequest(http.MethodGet,
		"/api/v1/session-action-audits/export?format=pdf", nil)
	badRec := httptest.NewRecorder()
	require.NoError(t, ExportSessionActionAudits(CreateTestContext(e, db, badReq, badRec, appCtx)))
	assert.Equal(t, http.StatusBadRequest, badRec.Code)
}
