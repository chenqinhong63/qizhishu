package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// OnboardingHandler serves /api/v1/employee-onboarding: the generic
// onboarding checklist for a new employee (one row per checklist item).
// It is a thin HTTP layer: validation, the template and every tenant
// check live in interfaces.OnboardingService.
//
// Authorisation is split in two. The router gates the tenant role and the
// "owner or admin" rule (see OnboardingCreatorLookup). The /mine endpoint
// additionally filters by the caller inside the service.
type OnboardingHandler struct {
	service interfaces.OnboardingService
}

// NewOnboardingHandler wires the handler.
func NewOnboardingHandler(service interfaces.OnboardingService) *OnboardingHandler {
	return &OnboardingHandler{service: service}
}

// OnboardingCreatorLookup resolves the :id of the request to the task's
// owner for middleware.RequireOwnershipOrRole. The onboarding table has
// no created_by column, so the owner (responsible person) is the
// "creator" here. A task that does not exist (or belongs to another
// tenant: the service lookup is tenant scoped) maps to
// middleware.ErrResourceNotFound so the handler answers 404, not 403.
func (h *OnboardingHandler) OnboardingCreatorLookup(c *gin.Context) (string, error) {
	t, err := h.service.GetOnboardingTask(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, types.ErrOnboardingTaskNotFound) {
			return "", middleware.ErrResourceNotFound
		}
		return "", err
	}
	if t == nil {
		return "", middleware.ErrResourceNotFound
	}
	return t.OwnerID, nil
}

func onboardingOK(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "data": data})
}

func (h *OnboardingHandler) fail(c *gin.Context, err error) {
	_ = c.Error(onboardingHTTPError(c, err))
}

// onboardingHTTPError maps a service error onto the API error contract.
func onboardingHTTPError(c *gin.Context, err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr
	case errors.Is(err, types.ErrOnboardingTaskNotFound):
		return apperrors.NewNotFoundError(err.Error())
	case errors.Is(err, types.ErrOnboardingInvalidInput):
		return apperrors.NewBadRequestError(err.Error())
	}
	logger.ErrorWithFields(c.Request.Context(), err, map[string]interface{}{
		"method": c.Request.Method,
		"path":   c.FullPath(),
	})
	return apperrors.NewInternalServerError("onboarding request failed")
}

func bindOnboardingJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

func onboardingPage(c *gin.Context, res *types.OnboardingTaskListResult) {
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"data":      res.Items,
		"total":     res.Total,
		"page":      res.Page,
		"page_size": res.PageSize,
	})
}

// parseOnboardingListQuery reads the list filters from the query string.
// done and overdue accept "true"/"false"; anything else is a 400.
func parseOnboardingListQuery(c *gin.Context) (*types.OnboardingTaskListFilter, bool) {
	page, pageSize, ok := parseListPagination(c)
	if !ok {
		return nil, false
	}
	filter := &types.OnboardingTaskListFilter{
		Keyword:      strings.TrimSpace(c.Query("keyword")),
		EmployeeName: strings.TrimSpace(c.Query("employee_name")),
		OwnerID:      strings.TrimSpace(c.Query("owner_id")),
		JoinDateFrom: strings.TrimSpace(c.Query("join_date_from")),
		JoinDateTo:   strings.TrimSpace(c.Query("join_date_to")),
		Page:         page,
		PageSize:     pageSize,
	}
	if s := strings.TrimSpace(c.Query("done")); s != "" {
		done, err := strconv.ParseBool(s)
		if err != nil {
			_ = c.Error(apperrors.NewBadRequestError("done must be true or false"))
			return nil, false
		}
		filter.Done = &done
	}
	if s := strings.TrimSpace(c.Query("overdue")); s != "" {
		overdue, err := strconv.ParseBool(s)
		if err != nil {
			_ = c.Error(apperrors.NewBadRequestError("overdue must be true or false"))
			return nil, false
		}
		filter.Overdue = overdue
	}
	return filter, true
}

// Create POST /api/v1/employee-onboarding — one checklist item.
func (h *OnboardingHandler) Create(c *gin.Context) {
	var req types.CreateOnboardingTaskRequest
	if !bindOnboardingJSON(c, &req) {
		return
	}
	task, err := h.service.CreateOnboardingTask(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	onboardingOK(c, http.StatusCreated, task)
}

// CreateChecklist POST /api/v1/employee-onboarding/checklist — the whole
// generic template (8 items) for one new employee in a single transaction.
func (h *OnboardingHandler) CreateChecklist(c *gin.Context) {
	var req types.CreateOnboardingChecklistRequest
	if !bindOnboardingJSON(c, &req) {
		return
	}
	tasks, err := h.service.CreateOnboardingChecklist(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	onboardingOK(c, http.StatusCreated, tasks)
}

// List GET /api/v1/employee-onboarding
func (h *OnboardingHandler) List(c *gin.Context) {
	filter, ok := parseOnboardingListQuery(c)
	if !ok {
		return
	}
	res, err := h.service.ListOnboardingTasks(c.Request.Context(), filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	onboardingPage(c, res)
}

// ListMine GET /api/v1/employee-onboarding/mine — the caller's own items
// (owner_id = caller). Registered before /:id so "mine" is not swallowed
// by the parameter route.
func (h *OnboardingHandler) ListMine(c *gin.Context) {
	filter, ok := parseOnboardingListQuery(c)
	if !ok {
		return
	}
	res, err := h.service.ListMyOnboardingTasks(c.Request.Context(), filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	onboardingPage(c, res)
}

// Get GET /api/v1/employee-onboarding/:id
func (h *OnboardingHandler) Get(c *gin.Context) {
	task, err := h.service.GetOnboardingTask(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	onboardingOK(c, http.StatusOK, task)
}

// Update PUT /api/v1/employee-onboarding/:id
func (h *OnboardingHandler) Update(c *gin.Context) {
	var req types.UpdateOnboardingTaskRequest
	if !bindOnboardingJSON(c, &req) {
		return
	}
	task, err := h.service.UpdateOnboardingTask(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	onboardingOK(c, http.StatusOK, task)
}

// SetDone POST /api/v1/employee-onboarding/:id/done — check (or reopen)
// one item. Body {"done": true} is the default when the body is absent.
func (h *OnboardingHandler) SetDone(c *gin.Context) {
	done := true
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		var req struct {
			Done *bool `json:"done"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
			return
		}
		if req.Done != nil {
			done = *req.Done
		}
	}
	task, err := h.service.SetOnboardingTaskDone(c.Request.Context(), c.Param("id"), done)
	if err != nil {
		h.fail(c, err)
		return
	}
	onboardingOK(c, http.StatusOK, task)
}

// Delete DELETE /api/v1/employee-onboarding/:id
func (h *OnboardingHandler) Delete(c *gin.Context) {
	if err := h.service.DeleteOnboardingTask(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	onboardingOK(c, http.StatusOK, gin.H{"deleted": true})
}
