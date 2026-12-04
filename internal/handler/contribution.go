package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ContributionHandler serves the contribution endpoints. Role floors are set
// on the routes (see router.RegisterContributionRoutes); the service scopes
// every query by the caller's workspace and, for the "mine" endpoints, by the
// caller.
type ContributionHandler struct {
	service     interfaces.ContributionService
	kbService   interfaces.KnowledgeBaseService
	kbShares    interfaces.KBShareService
	agentShares interfaces.AgentShareService
}

// NewContributionHandler wires the handler.
func NewContributionHandler(
	service interfaces.ContributionService,
	kbService interfaces.KnowledgeBaseService,
	kbShares interfaces.KBShareService,
	agentShares interfaces.AgentShareService,
) *ContributionHandler {
	return &ContributionHandler{service: service, kbService: kbService, kbShares: kbShares, agentShares: agentShares}
}

// withKBWrite returns the request context carrying the caller's write grant on
// the knowledge base. Writing into a knowledge base needs that grant even for
// an administrator; the target is only known from the body (configuring) or
// from the workspace setting (approving), so the handler resolves it here.
func (h *ContributionHandler) withKBWrite(c *gin.Context, kbID string) (context.Context, error) {
	grant, err := resolveHandlerKBAccessFor(c, kbID, h.kbService, h.kbShares, h.agentShares, types.OrgRoleEditor)
	if err != nil {
		return nil, err
	}
	return grant.WithGrant(c.Request.Context()), nil
}

func contributionOK(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "data": data})
}

func (h *ContributionHandler) fail(c *gin.Context, err error) {
	_ = c.Error(contributionHTTPError(c, err))
}

// contributionHTTPError maps a service error onto the API error contract.
func contributionHTTPError(c *gin.Context, err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr
	case errors.Is(err, types.ErrContributionNotFound):
		return apperrors.NewNotFoundError(err.Error())
	case errors.Is(err, types.ErrContributionInvalidInput):
		return apperrors.NewBadRequestError(err.Error())
	case errors.Is(err, types.ErrContributionDisabled),
		errors.Is(err, types.ErrContributionInvalidState),
		errors.Is(err, types.ErrContributionTooManyPending),
		errors.Is(err, types.ErrContributionDuplicate):
		return apperrors.NewConflictError(err.Error())
	}
	logger.ErrorWithFields(c.Request.Context(), err, map[string]interface{}{
		"method": c.Request.Method,
		"path":   c.FullPath(),
	})
	return apperrors.NewInternalServerError("contribution request failed")
}

func bindContributionJSON(c *gin.Context, dst any, optional bool) bool {
	if optional && (c.Request.Body == nil || c.Request.ContentLength == 0) {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

func contributionPage(c *gin.Context, res *types.ContributionListResult) {
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"data":      res.Items,
		"total":     res.Total,
		"page":      res.Page,
		"page_size": res.PageSize,
	})
}

// GetConfig GET /api/v1/contributions/config
func (h *ContributionHandler) GetConfig(c *gin.Context) {
	cfg, err := h.service.Config(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionOK(c, http.StatusOK, cfg)
}

// UpdateConfig PUT /api/v1/contributions/config
func (h *ContributionHandler) UpdateConfig(c *gin.Context) {
	var req struct {
		TargetKBID string `json:"target_kb_id"`
	}
	if !bindContributionJSON(c, &req, false) {
		return
	}
	ctx := c.Request.Context()
	req.TargetKBID = strings.TrimSpace(req.TargetKBID)
	if req.TargetKBID != "" {
		var err error
		if ctx, err = h.withKBWrite(c, req.TargetKBID); err != nil {
			_ = c.Error(err)
			return
		}
	}
	cfg, err := h.service.SetTargetKB(ctx, req.TargetKBID)
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionOK(c, http.StatusOK, cfg)
}

// Submit POST /api/v1/contributions
func (h *ContributionHandler) Submit(c *gin.Context) {
	var req types.SubmitContributionRequest
	if !bindContributionJSON(c, &req, false) {
		return
	}
	out, err := h.service.Submit(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionOK(c, http.StatusCreated, out)
}

// ListMine GET /api/v1/contributions/mine
func (h *ContributionHandler) ListMine(c *gin.Context) {
	var filter types.ContributionListFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid query: " + err.Error()))
		return
	}
	res, err := h.service.ListMine(c.Request.Context(), &filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionPage(c, res)
}

// Withdraw POST /api/v1/contributions/:id/withdraw
func (h *ContributionHandler) Withdraw(c *gin.Context) {
	out, err := h.service.Withdraw(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionOK(c, http.StatusOK, out)
}

// List GET /api/v1/contributions
func (h *ContributionHandler) List(c *gin.Context) {
	var filter types.ContributionListFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid query: " + err.Error()))
		return
	}
	res, err := h.service.List(c.Request.Context(), &filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionPage(c, res)
}

// PendingCount GET /api/v1/contributions/pending-count
func (h *ContributionHandler) PendingCount(c *gin.Context) {
	n, err := h.service.PendingCount(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionOK(c, http.StatusOK, gin.H{"count": n})
}

// Approve POST /api/v1/contributions/:id/approve
func (h *ContributionHandler) Approve(c *gin.Context) {
	var req types.ReviewContributionRequest
	if !bindContributionJSON(c, &req, true) {
		return
	}
	ctx := c.Request.Context()
	// The destination comes from the workspace setting; without one the
	// service answers "contributions are not enabled".
	if cfg, err := h.service.Config(ctx); err == nil && cfg.TargetKBID != "" {
		if ctx, err = h.withKBWrite(c, cfg.TargetKBID); err != nil {
			_ = c.Error(err)
			return
		}
	}
	out, err := h.service.Approve(ctx, c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionOK(c, http.StatusOK, out)
}

// Reject POST /api/v1/contributions/:id/reject
func (h *ContributionHandler) Reject(c *gin.Context) {
	var req types.ReviewContributionRequest
	if !bindContributionJSON(c, &req, true) {
		return
	}
	out, err := h.service.Reject(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	contributionOK(c, http.StatusOK, out)
}
