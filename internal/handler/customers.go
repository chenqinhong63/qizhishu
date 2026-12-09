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

// CustomerHandler serves /api/v1/customers. It is a thin HTTP layer:
// validation, the tenant check and every audit write live in
// interfaces.CustomerService.
//
// Authorisation is split in two. The router gates the tenant role and the
// "owner or admin" rule (see CustomerCreatorLookup). The service re-checks
// the tenant on every call, so a route that forgets its guard still cannot
// leak another tenant's rows.
type CustomerHandler struct {
	service interfaces.CustomerService
}

// NewCustomerHandler builds the handler.
func NewCustomerHandler(service interfaces.CustomerService) *CustomerHandler {
	return &CustomerHandler{service: service}
}

// CustomerCreatorLookup resolves the :id of the request to the customer's
// owner for middleware.RequireOwnershipOrRole. The customers table has no
// created_by column, so the responsible salesperson (owner_id) is the
// ownership key. A customer that does not exist (or belongs to another
// tenant: the service lookup is tenant scoped) maps to
// middleware.ErrResourceNotFound so the handler answers the 404 itself.
func (h *CustomerHandler) CustomerCreatorLookup(c *gin.Context) (string, error) {
	cust, err := h.service.GetCustomer(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, types.ErrCustomerNotFound) {
			return "", middleware.ErrResourceNotFound
		}
		return "", err
	}
	if cust == nil {
		return "", middleware.ErrResourceNotFound
	}
	return cust.OwnerID, nil
}

// fail maps a service error onto the API error contract: 404 for missing
// resources, 400 for bad input, an AppError as it is, and a generic 500
// for anything else (details go to the log only).
func (h *CustomerHandler) fail(c *gin.Context, err error) {
	_ = c.Error(customerHTTPError(c, err))
}

func customerHTTPError(c *gin.Context, err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr
	case errors.Is(err, types.ErrCustomerNotFound):
		return apperrors.NewNotFoundError(err.Error())
	case errors.Is(err, types.ErrCustomerInvalidInput):
		return apperrors.NewBadRequestError(err.Error())
	}
	logger.ErrorWithFields(c.Request.Context(), err, map[string]interface{}{
		"method": c.Request.Method,
		"path":   c.FullPath(),
	})
	return apperrors.NewInternalServerError("customer request failed")
}

// bindCustomerJSON decodes a mandatory JSON body.
func bindCustomerJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

// bindOptionalCustomerJSON decodes a body that may be absent or empty.
func bindOptionalCustomerJSON(c *gin.Context, dst any) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

func customerOK(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "data": data})
}

// CreateCustomer POST /api/v1/customers
func (h *CustomerHandler) CreateCustomer(c *gin.Context) {
	var req types.CreateCustomerRequest
	if !bindCustomerJSON(c, &req) {
		return
	}
	cust, err := h.service.CreateCustomer(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	customerOK(c, http.StatusCreated, cust)
}

// ListCustomers GET /api/v1/customers
func (h *CustomerHandler) ListCustomers(c *gin.Context) {
	var filter types.CustomerListFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid query: " + err.Error()))
		return
	}
	res, err := h.service.ListCustomers(c.Request.Context(), &filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	items := res.Items
	if items == nil {
		items = []*types.CustomerListItem{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"data":      items,
		"total":     res.Total,
		"page":      res.Page,
		"page_size": res.PageSize,
	})
}

// GetCustomer GET /api/v1/customers/:id
func (h *CustomerHandler) GetCustomer(c *gin.Context) {
	cust, err := h.service.GetCustomer(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	customerOK(c, http.StatusOK, cust)
}

// UpdateCustomer PUT /api/v1/customers/:id
func (h *CustomerHandler) UpdateCustomer(c *gin.Context) {
	var req types.UpdateCustomerRequest
	if !bindCustomerJSON(c, &req) {
		return
	}
	cust, err := h.service.UpdateCustomer(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	customerOK(c, http.StatusOK, cust)
}

// DeleteCustomer DELETE /api/v1/customers/:id
func (h *CustomerHandler) DeleteCustomer(c *gin.Context) {
	if err := h.service.DeleteCustomer(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
