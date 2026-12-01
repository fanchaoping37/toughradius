package adminapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
)

type upstreamDMTaskView struct {
	ID int64 `json:"id,string"`
	UpstreamID int64 `json:"upstream_id,string"`
	UpstreamName string `json:"upstream_name"`
	UpstreamAddr string `json:"upstream_addr"`
	UpstreamPort int `json:"upstream_port"`
	Username string `json:"username"`
	AcctSessionID string `json:"acct_session_id"`
	NASIP string `json:"nas_ip"`
	NASIdentifier string `json:"nas_identifier"`
	NASPort uint32 `json:"nas_port"`
	Identifier int `json:"identifier"`
	EventTimestamp uint32 `json:"event_timestamp"`
	Status string `json:"status"`
	Attempts int `json:"attempts"`
	ResponseCode string `json:"response_code"`
	Error string `json:"error"`
	CreatedAt interface{} `json:"created_at"`
	SentAt interface{} `json:"sent_at"`
	FinishedAt interface{} `json:"finished_at"`
}

func upstreamDMTaskViewOf(task domain.RadiusUpstreamDMTask) upstreamDMTaskView {
	return upstreamDMTaskView{
		ID: task.ID, UpstreamID: task.UpstreamID, UpstreamName: task.UpstreamName,
		UpstreamAddr: task.UpstreamAddr, UpstreamPort: task.UpstreamPort,
		Username: task.Username, AcctSessionID: task.AcctSessionID,
		NASIP: task.NASIP, NASIdentifier: task.NASIdentifier, NASPort: task.NASPort,
		Identifier: task.Identifier, EventTimestamp: task.EventTimestamp, Status: task.Status, Attempts: task.Attempts,
		ResponseCode: task.ResponseCode, Error: task.Error,
		CreatedAt: task.CreatedAt, SentAt: task.SentAt, FinishedAt: task.FinishedAt,
	}
}

// ListUpstreamDMTTasks exposes a read-only view. UNKNOWN tasks are deliberately
// not made retryable through this API because a Disconnect may have taken effect.
func ListUpstreamDMTTasks(c echo.Context) error {
	page, perPage := parsePagination(c)
	if perPage > 100 { perPage = 100 }
	query := GetDB(c).Model(&domain.RadiusUpstreamDMTask{})
	if status := strings.TrimSpace(c.QueryParam("status")); status != "" {
		switch status {
		case "pending", "sending", "ack", "nak", "unknown", "failed":
			query = query.Where("status = ?", status)
		default:
			return fail(c, http.StatusBadRequest, "INVALID_STATUS", "Unsupported upstream Disconnect task status", nil)
		}
	}
	if raw := strings.TrimSpace(c.QueryParam("upstream_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return fail(c, http.StatusBadRequest, "INVALID_UPSTREAM_ID", "Invalid upstream ID", nil)
		}
		query = query.Where("upstream_id = ?", id)
	}
	if username := strings.TrimSpace(c.QueryParam("username")); username != "" {
		query = query.Where("username LIKE ?", "%"+username+"%")
	}
	if sessionID := strings.TrimSpace(c.QueryParam("acct_session_id")); sessionID != "" {
		query = query.Where("acct_session_id LIKE ?", "%"+sessionID+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "QUERY_FAILED", "Failed to count upstream Disconnect tasks", err.Error())
	}
	var tasks []domain.RadiusUpstreamDMTask
	if err := query.Order("id DESC").Limit(perPage).Offset((page-1)*perPage).Find(&tasks).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "QUERY_FAILED", "Failed to query upstream Disconnect tasks", err.Error())
	}
	items := make([]upstreamDMTaskView, 0, len(tasks))
	for _, task := range tasks { items = append(items, upstreamDMTaskViewOf(task)) }
	return c.JSON(http.StatusOK, map[string]interface{}{"data": items, "total": total})
}

func GetUpstreamDMTask(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid task ID", nil)
	}
	var task domain.RadiusUpstreamDMTask
	if err := GetDB(c).First(&task, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Upstream Disconnect task not found", nil)
	}
	return ok(c, upstreamDMTaskViewOf(task))
}
