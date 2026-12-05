package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// OverviewHandler serves the admin operating summary.
type OverviewHandler struct {
	service *service.OverviewService
}

// NewOverviewHandler wires the operating summary.
func NewOverviewHandler(service *service.OverviewService) *OverviewHandler {
	return &OverviewHandler{service: service}
}

// Get returns knowledge use, answer quality signals, source mix, and overdue meeting actions.
func (h *OverviewHandler) Get(c *gin.Context) {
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
	view, err := h.service.Snapshot(c.Request.Context(), tenantID, days, time.Now())
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": view})
}
