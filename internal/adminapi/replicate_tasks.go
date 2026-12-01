package adminapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/domain"
)

type replicateTaskView struct {
	ID int64 `json:"id,string"`
	UpstreamID int64 `json:"upstream_id,string"`
	UpstreamName string `json:"upstream_name"`
	UpstreamAddr string `json:"upstream_addr"`
	UpstreamPort int `json:"upstream_port"`
	Username string `json:"username"`
	PacketCode int `json:"packet_code"`
	Status string `json:"status"`
	Attempts int `json:"attempts"`
	ResponseCode string `json:"response_code"`
	Error string `json:"error"`
	Ready bool `json:"ready"`
	CreatedAt interface{} `json:"created_at"`
	SentAt interface{} `json:"sent_at"`
	FinishedAt interface{} `json:"finished_at"`
}

func replicateTaskViewOf(task domain.RadiusReplicateTask) replicateTaskView {
	return replicateTaskView{
		ID: task.ID, UpstreamID: task.UpstreamID, UpstreamName: task.UpstreamName,
		UpstreamAddr: task.UpstreamAddr, UpstreamPort: task.UpstreamPort,
		Username: task.Username, PacketCode: task.PacketCode, Status: task.Status,
		Attempts: task.Attempts, ResponseCode: task.ResponseCode, Error: task.Error,
		Ready: task.Ready, CreatedAt: task.CreatedAt, SentAt: task.SentAt, FinishedAt: task.FinishedAt,
	}
}

// ListReplicateTasks is an administrator-only read view of per-destination
// mirror delivery. Raw packet attributes, authenticator and lease internals
// are deliberately never exposed.
func ListReplicateTasks(c echo.Context) error {
	db := GetDB(c)
	page, perPage := parsePagination(c)
	if perPage > 100 {
		perPage = 100
	}
	query := db.Model(&domain.RadiusReplicateTask{})
	if status := strings.TrimSpace(c.QueryParam("status")); status != "" {
		switch status {
		case "pending", "sending", "sent", "unknown", "failed":
			query = query.Where("status = ?", status)
		default:
			return fail(c, http.StatusBadRequest, "INVALID_STATUS", "Unsupported replicate task status", nil)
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
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "QUERY_FAILED", "Failed to count replicate tasks", err.Error())
	}
	var tasks []domain.RadiusReplicateTask
	if err := query.Order("id DESC").Limit(perPage).Offset((page - 1) * perPage).Find(&tasks).Error; err != nil {
		return fail(c, http.StatusInternalServerError, "QUERY_FAILED", "Failed to query replicate tasks", err.Error())
	}
	items := make([]replicateTaskView, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, replicateTaskViewOf(task))
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"data": items, "total": total})
}

func GetReplicateTask(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid task ID", nil)
	}
	var task domain.RadiusReplicateTask
	if err := GetDB(c).First(&task, id).Error; err != nil {
		return fail(c, http.StatusNotFound, "NOT_FOUND", "Replicate task not found", nil)
	}
	return ok(c, replicateTaskViewOf(task))
}
