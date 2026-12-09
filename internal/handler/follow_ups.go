package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// FollowUpHandler serves /api/v1/customers/:customerId/follow-ups. It is
// a thin HTTP layer: validation, the tenant check and every audit write
// live in interfaces.FollowUpService.
//
// Authorisation is split in two. The router gates the tenant role and the
// "author or admin" rule (see FollowUpCreatorLookup). The service
// re-checks the tenant on every call, so a route that forgets its guard
// still cannot leak another tenant's rows. The customer id always comes
// from the URL path and is re-checked tenant-scoped by the service.
type FollowUpHandler struct {
	service interfaces.FollowUpService
}

// NewFollowUpHandler builds the handler.
func NewFollowUpHandler(service interfaces.FollowUpService) *FollowUpHandler {
	return &FollowUpHandler{service: service}
}

// FollowUpCreatorLookup resolves the :id of the request to the
// follow-up's author for middleware.RequireOwnershipOrRole. A follow-up
// that does not exist (or belongs to another tenant, or sits under
// another customer: the service lookup is tenant- and customer-scoped)
// maps to middleware.ErrResourceNotFound so the handler answers the 404
// itself.
func (h *FollowUpHandler) FollowUpCreatorLookup(c *gin.Context) (string, error) {
	fu, err := h.service.GetFollowUp(c.Request.Context(), c.Param("customerId"), c.Param("id"))
	if err != nil {
		if errors.Is(err, types.ErrFollowUpNotFound) {
			return "", middleware.ErrResourceNotFound
		}
		return "", err
	}
	if fu == nil {
		return "", middleware.ErrResourceNotFound
	}
	return fu.AuthorID, nil
}

// fail maps a service error onto the API error contract: 404 for missing
// resources (including a missing parent customer), 400 for bad input, an
// AppError as it is, and a generic 500 for anything else (details go to
// the log only).
func (h *FollowUpHandler) fail(c *gin.Context, err error) {
	_ = c.Error(followUpHTTPError(c, err))
}

func followUpHTTPError(c *gin.Context, err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr
	case errors.Is(err, types.ErrFollowUpNotFound):
		return apperrors.NewNotFoundError(err.Error())
	case errors.Is(err, types.ErrCustomerNotFound):
		return apperrors.NewNotFoundError(err.Error())
	case errors.Is(err, types.ErrFollowUpInvalidInput):
		return apperrors.NewBadRequestError(err.Error())
	}
	logger.ErrorWithFields(c.Request.Context(), err, map[string]interface{}{
		"method": c.Request.Method,
		"path":   c.FullPath(),
	})
	return apperrors.NewInternalServerError("follow-up request failed")
}

// bindFollowUpJSON decodes a mandatory JSON body.
func bindFollowUpJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

// bindOptionalFollowUpJSON decodes a body that may be absent or empty.
func bindOptionalFollowUpJSON(c *gin.Context, dst any) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

func followUpOK(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "data": data})
}

// CreateFollowUp POST /api/v1/customers/:customerId/follow-ups
func (h *FollowUpHandler) CreateFollowUp(c *gin.Context) {
	var req types.CreateFollowUpRequest
	if !bindFollowUpJSON(c, &req) {
		return
	}
	fu, err := h.service.CreateFollowUp(c.Request.Context(), c.Param("customerId"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	followUpOK(c, http.StatusCreated, fu)
}

// ListFollowUps GET /api/v1/customers/:customerId/follow-ups
func (h *FollowUpHandler) ListFollowUps(c *gin.Context) {
	var filter types.FollowUpListFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid query: " + err.Error()))
		return
	}
	res, err := h.service.ListFollowUps(c.Request.Context(), c.Param("customerId"), &filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	items := res.Items
	if items == nil {
		items = []*types.FollowUpListItem{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"data":      items,
		"total":     res.Total,
		"page":      res.Page,
		"page_size": res.PageSize,
	})
}

// GetFollowUp GET /api/v1/customers/:customerId/follow-ups/:id
func (h *FollowUpHandler) GetFollowUp(c *gin.Context) {
	fu, err := h.service.GetFollowUp(c.Request.Context(), c.Param("customerId"), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	followUpOK(c, http.StatusOK, fu)
}

// UpdateFollowUp PUT /api/v1/customers/:customerId/follow-ups/:id
func (h *FollowUpHandler) UpdateFollowUp(c *gin.Context) {
	var req types.UpdateFollowUpRequest
	if !bindFollowUpJSON(c, &req) {
		return
	}
	fu, err := h.service.UpdateFollowUp(c.Request.Context(), c.Param("customerId"), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	followUpOK(c, http.StatusOK, fu)
}

// DeleteFollowUp DELETE /api/v1/customers/:customerId/follow-ups/:id
func (h *FollowUpHandler) DeleteFollowUp(c *gin.Context) {
	if err := h.service.DeleteFollowUp(c.Request.Context(), c.Param("customerId"), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
