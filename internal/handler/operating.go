package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// OperatingHandler serves knowledge gaps, the daily report, and the meeting action board.
type OperatingHandler struct {
	gaps   *service.KnowledgeGapService
	report *service.DailyReportService
	board  *service.MeetingBoardService
}

func NewOperatingHandler(gaps *service.KnowledgeGapService, report *service.DailyReportService, board *service.MeetingBoardService) *OperatingHandler {
	return &OperatingHandler{gaps: gaps, report: report, board: board}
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
