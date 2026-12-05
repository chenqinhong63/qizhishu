package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// OperatingHandler serves knowledge gaps, the daily report, and the meeting action board.
type OperatingHandler struct {
	gaps       *service.KnowledgeGapService
	report     *service.DailyReportService
	board      *service.MeetingBoardService
	engagement *service.EmbedEngagementService
	sessions   interfaces.SessionService
	usage      *service.UsageMeterService
}

func NewOperatingHandler(gaps *service.KnowledgeGapService, report *service.DailyReportService, board *service.MeetingBoardService, engagement *service.EmbedEngagementService, sessions interfaces.SessionService, usage *service.UsageMeterService) *OperatingHandler {
	return &OperatingHandler{gaps: gaps, report: report, board: board, engagement: engagement, sessions: sessions, usage: usage}
}

func (h *OperatingHandler) ListGaps(c *gin.Context) {
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	items, err := h.gaps.List(c.Request.Context(), tenantID, c.Query("status"), time.Now())
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func (h *OperatingHandler) GapCount(c *gin.Context) {
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	n, err := h.gaps.PendingCount(c.Request.Context(), tenantID, time.Now())
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"count": n}})
}

func (h *OperatingHandler) DraftGap(c *gin.Context) {
	h.mutateGap(c, func(tenantID uint64, userID string) (*types.KnowledgeGap, error) {
		return h.gaps.Draft(c.Request.Context(), tenantID, c.Param("key"), userID)
	})
}

func (h *OperatingHandler) AssignGap(c *gin.Context) {
	var body struct {
		Assignee string `json:"assignee"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("assignee is required"))
		return
	}
	h.mutateGap(c, func(tenantID uint64, userID string) (*types.KnowledgeGap, error) {
		return h.gaps.Assign(c.Request.Context(), tenantID, c.Param("key"), body.Assignee, userID)
	})
}

func (h *OperatingHandler) IgnoreGap(c *gin.Context) {
	h.mutateGap(c, func(tenantID uint64, userID string) (*types.KnowledgeGap, error) {
		return h.gaps.Ignore(c.Request.Context(), tenantID, c.Param("key"), userID)
	})
}

func (h *OperatingHandler) mutateGap(c *gin.Context, fn func(uint64, string) (*types.KnowledgeGap, error)) {
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	userID, _ := types.UserIDFromContext(c.Request.Context())
	gap, err := fn(tenantID, userID)
	if err != nil {
		_ = c.Error(gapHTTPError(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gap})
}

func gapHTTPError(err error) error {
	switch {
	case errors.Is(err, types.ErrContributionDisabled),
		errors.Is(err, types.ErrContributionInvalidState),
		errors.Is(err, types.ErrContributionTooManyPending),
		errors.Is(err, types.ErrContributionDuplicate):
		return apperrors.NewConflictError(err.Error())
	case errors.Is(err, types.ErrContributionInvalidInput):
		return apperrors.NewBadRequestError(err.Error())
	case strings.Contains(err.Error(), "not found"):
		return apperrors.NewNotFoundError(err.Error())
	case strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "too long"):
		return apperrors.NewBadRequestError(err.Error())
	default:
		return apperrors.NewBadRequestError(err.Error())
	}
}

func (h *OperatingHandler) GetReport(c *gin.Context) {
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	settings, err := h.report.Get(c.Request.Context(), tenantID)
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": settings})
}

func (h *OperatingHandler) SaveReport(c *gin.Context) {
	var body types.DailyReportSettings
	if err := c.ShouldBindJSON(&body); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid report settings"))
		return
	}
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	userID, _ := types.UserIDFromContext(c.Request.Context())
	settings, err := h.report.Save(c.Request.Context(), tenantID, userID, body)
	if err != nil {
		_ = c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": settings})
}

func (h *OperatingHandler) PreviewReport(c *gin.Context) {
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	preview, err := h.report.Preview(c.Request.Context(), tenantID, time.Now())
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": preview})
}

func (h *OperatingHandler) SendReport(c *gin.Context) {
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	preview, err := h.report.SendNow(c.Request.Context(), tenantID, time.Now())
	if err != nil {
		_ = c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": preview})
}

func (h *OperatingHandler) embedSession(c *gin.Context) (*types.EmbedChannel, string, bool) {
	ch, ok := middleware.EmbedChannelFromContext(c.Request.Context())
	if !ok || ch == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return nil, "", false
	}
	sessionID := strings.TrimSpace(c.Param("session_id"))
	sess, err := h.sessions.GetSessionByID(c.Request.Context(), ch.TenantID, sessionID)
	if err != nil || sess == nil || sess.Description != service.EmbedSessionDescription(ch.ID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "session not found"})
		return nil, "", false
	}
	return ch, sessionID, true
}

func (h *OperatingHandler) EmbedFeedback(c *gin.Context) {
	_, sessionID, ok := h.embedSession(c)
	if !ok {
		return
	}
	var body struct {
		Feedback string `json:"feedback"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "feedback is required"})
		return
	}
	if err := h.engagement.Rate(c.Request.Context(), sessionID, c.Param("message_id"), body.Feedback); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *OperatingHandler) EmbedLead(c *gin.Context) {
	ch, sessionID, ok := h.embedSession(c)
	if !ok {
		return
	}
	var body struct {
		Name    string `json:"name"`
		Phone   string `json:"phone"`
		Company string `json:"company"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid lead"})
		return
	}
	lead, err := h.engagement.SaveLead(c.Request.Context(), ch.TenantID, sessionID, ch.ID, body.Name, body.Phone, body.Company)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": lead})
}

func (h *OperatingHandler) EmbedEngagementStats(c *gin.Context) {
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	stats, err := h.engagement.Stats(c.Request.Context(), tenantID, c.Param("channel_id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": stats})
}

func (h *OperatingHandler) GetUsage(c *gin.Context) {
	days := 30
	if raw := c.Query("days"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || (parsed != 7 && parsed != 30) {
			_ = c.Error(apperrors.NewBadRequestError("days must be 7 or 30"))
			return
		}
		days = parsed
	}
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	view, err := h.usage.Snapshot(c.Request.Context(), tenantID, days, time.Now())
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}

func (h *OperatingHandler) SaveUsagePrice(c *gin.Context) {
	var body struct {
		Model            string  `json:"model"`
		InputPerMillion  float64 `json:"input_per_million"`
		OutputPerMillion float64 `json:"output_per_million"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("model and prices are required"))
		return
	}
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	row, err := h.usage.SavePrice(c.Request.Context(), tenantID, body.Model, body.InputPerMillion, body.OutputPerMillion)
	if err != nil {
		_ = c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

func (h *OperatingHandler) ListActionItems(c *gin.Context) {
	var filter types.MeetingActionBoardFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid query"))
		return
	}
	if c.Query("overdue") == "1" || c.Query("overdue") == "true" {
		filter.Overdue = true
	}
	tenantID := c.GetUint64(types.TenantIDContextKey.String())
	items, total, err := h.board.List(c.Request.Context(), tenantID, filter, time.Now())
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items, "total": total, "page": filter.Page, "page_size": filter.PageSize})
}
