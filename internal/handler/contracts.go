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

// ContractHandler serves /api/v1/contracts: the contract ledger. It is a
// thin HTTP layer: validation, the tenant check and every audit write live
// in interfaces.ContractService.
//
// Authorisation is split in two. The router gates the tenant role and the
// "owner or admin" rule (see ContractCreatorLookup). The service re-checks
// the tenant on every call, so a request that slips past the router still
// cannot read another tenant's row.
type ContractHandler struct {
	service interfaces.ContractService
}

// NewContractHandler builds the handler.
func NewContractHandler(service interfaces.ContractService) *ContractHandler {
	return &ContractHandler{service: service}
}

// ContractCreatorLookup resolves the :id of the request to the contract's
// owner for middleware.RequireOwnershipOrRole. The contracts table has no
// created_by column; OwnerID is the responsible person and Create
// defaults an empty owner to the caller, so the owner is the person who
// may mutate the row. A contract that does not exist (or belongs to
// another tenant: the service lookup is tenant scoped) maps to
// middleware.ErrResourceNotFound so the handler answers the 404 itself.
func (h *ContractHandler) ContractCreatorLookup(c *gin.Context) (string, error) {
	ct, err := h.service.GetContract(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, types.ErrContractNotFound) {
			return "", middleware.ErrResourceNotFound
		}
		return "", err
	}
	if ct == nil {
		return "", middleware.ErrResourceNotFound
	}
	return ct.OwnerID, nil
}

// fail maps a service error onto the API error contract: 404 for missing
// resources, 400 for bad input, an AppError as it is, and a generic 500
// for anything else (details go to the log only).
func (h *ContractHandler) fail(c *gin.Context, err error) {
	_ = c.Error(contractHTTPError(c, err))
}

func contractHTTPError(c *gin.Context, err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr
	case errors.Is(err, types.ErrContractNotFound):
		return apperrors.NewNotFoundError(err.Error())
	case errors.Is(err, types.ErrContractInvalidInput):
		return apperrors.NewBadRequestError(err.Error())
	}
	logger.ErrorWithFields(c.Request.Context(), err, map[string]interface{}{
		"method": c.Request.Method,
		"path":   c.FullPath(),
	})
	return apperrors.NewInternalServerError("contract request failed")
}

// bindContractJSON decodes a mandatory JSON body.
func bindContractJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

// bindOptionalContractJSON decodes a body that may be absent or empty.
func bindOptionalContractJSON(c *gin.Context, dst any) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

func contractOK(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "data": data})
}

// CreateContract POST /api/v1/contracts
func (h *ContractHandler) CreateContract(c *gin.Context) {
	var req types.CreateContractRequest
	if !bindContractJSON(c, &req) {
		return
	}
	ct, err := h.service.CreateContract(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	contractOK(c, http.StatusCreated, ct)
}

// ListContracts GET /api/v1/contracts
func (h *ContractHandler) ListContracts(c *gin.Context) {
	var filter types.ContractListFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid query: " + err.Error()))
		return
	}
	res, err := h.service.ListContracts(c.Request.Context(), &filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	items := res.Items
	if items == nil {
		items = []*types.Contract{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"data":      items,
		"total":     res.Total,
		"page":      res.Page,
		"page_size": res.PageSize,
	})
}

// GetContract GET /api/v1/contracts/:id
func (h *ContractHandler) GetContract(c *gin.Context) {
	ct, err := h.service.GetContract(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	contractOK(c, http.StatusOK, ct)
}

// UpdateContract PUT /api/v1/contracts/:id
func (h *ContractHandler) UpdateContract(c *gin.Context) {
	var req types.UpdateContractRequest
	if !bindContractJSON(c, &req) {
		return
	}
	ct, err := h.service.UpdateContract(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	contractOK(c, http.StatusOK, ct)
}

// DeleteContract DELETE /api/v1/contracts/:id
func (h *ContractHandler) DeleteContract(c *gin.Context) {
	if err := h.service.DeleteContract(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	contractOK(c, http.StatusOK, gin.H{"deleted": true})
}
