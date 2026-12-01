package adminapi

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/internal/webserver"
	"gorm.io/gorm"
)

// Session action audit is the durable, queryable trail of every operator /
// scheduler dynamic-authorization decision. It is read-only: records are only
// written at the moment an action is dispatched (see session_actions.go and
// credit_terminator.go), never edited or deleted by these endpoints.

func auditQuery(c echo.Context) *gorm.DB {
	q := GetDB(c).Model(&domain.RadiusSessionActionAudit{})
	if v := c.QueryParam("acct_session_id"); v != "" {
		q = q.Where("acct_session_id = ?", v)
	}
	if v := c.QueryParam("username"); v != "" {
		q = q.Where("username LIKE ?", "%"+v+"%")
	}
	if v := c.QueryParam("action"); v != "" {
		q = q.Where("action = ?", v)
	}
	if v := c.QueryParam("operator_id"); v != "" {
		q = q.Where("operator_id = ?", v)
	}
	if v := c.QueryParam("success"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			q = q.Where("success = ?", b)
		}
	}
	if v := c.QueryParam("timed_out"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			q = q.Where("timed_out = ?", b)
		}
	}
	if v := c.QueryParam("from"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			q = q.Where("triggered_at >= ?", t.UTC())
		}
	}
	if v := c.QueryParam("to"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			q = q.Where("triggered_at < ?", t.UTC())
		}
	}
	return q
}

func ListSessionActionAudits(c echo.Context) error {
	page, size := pageParams(c)
	q := auditQuery(c)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to count audit records", err.Error())
	}
	var rows []domain.RadiusSessionActionAudit
	if err := q.Order("id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to list audit records", err.Error())
	}
	return paged(c, rows, total, page, size)
}

// ExportSessionActionAudits returns a deterministic CSV or JSON snapshot using
// the same filters as the list endpoint. Ordering is fixed (id ASC) so repeated
// exports of the same range are byte-identical.
func ExportSessionActionAudits(c echo.Context) error {
	format := strings.ToLower(strings.TrimSpace(c.QueryParam("format")))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		return fail(c, http.StatusBadRequest, "INVALID_FORMAT", "format must be csv or json", nil)
	}
	var rows []domain.RadiusSessionActionAudit
	if err := auditQuery(c).Order("id ASC").Limit(500).Find(&rows).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to export audit records", err.Error())
	}
	if format == "json" {
		c.Response().Header().Set("Content-Disposition", "attachment; filename=session-action-audits.json")
		return c.JSON(http.StatusOK, rows)
	}

	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	header := []string{"id", "session_id", "acct_session_id", "action", "username", "nas_addr",
		"target", "operator_id", "operator_name", "operator_ip", "success", "response_code",
		"error_cause", "error_cause_text", "attempts", "rtt_ms", "timed_out", "error", "triggered_at"}
	if err := w.Write(header); err != nil {
		return fail(c, http.StatusInternalServerError, "EXPORT_FAILED", "Failed to write CSV header", err.Error())
	}
	for _, r := range rows {
		record := []string{
			strconv.FormatInt(r.ID, 10), strconv.FormatInt(r.SessionID, 10), r.AcctSessionID,
			r.Action, r.Username, r.NasAddr, r.Target,
			strconv.FormatInt(r.OperatorID, 10), r.OperatorName, r.OperatorIP,
			strconv.FormatBool(r.Success), r.ResponseCode,
			strconv.Itoa(r.ErrorCause), r.ErrorCauseText,
			strconv.Itoa(r.Attempts), strconv.FormatInt(r.RTTMillis, 10),
			strconv.FormatBool(r.TimedOut), r.Error, r.TriggeredAt.UTC().Format(time.RFC3339),
		}
		if err := w.Write(record); err != nil {
			return fail(c, http.StatusInternalServerError, "EXPORT_FAILED", "Failed to write CSV row", err.Error())
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return fail(c, http.StatusInternalServerError, "EXPORT_FAILED", "Failed to flush CSV", err.Error())
	}
	c.Response().Header().Set("Content-Disposition", "attachment; filename=session-action-audits.csv")
	return c.Blob(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

func registerSessionActionAuditRoutes() {
	webserver.ApiGET("/session-action-audits", ListSessionActionAudits, requireAdmin())
	webserver.ApiGET("/session-action-audits/export", ExportSessionActionAudits, requireAdmin())
}
