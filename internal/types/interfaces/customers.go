package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// CustomerRepository persists customers.
//
// Isolation contract: every method takes tenantID and must add
// "tenant_id = ?" to every statement. A row owned by another tenant behaves
// exactly like a missing row (ErrCustomerNotFound), so cross-tenant existence
// is never revealed. tenantID comes from the authenticated context, never
// from the request body.
type CustomerRepository interface {
	// CreateCustomer inserts a customer. The caller sets TenantID; the
	// repository fills the id and the stage / value_level defaults.
	CreateCustomer(ctx context.Context, c *types.Customer) error

	// GetCustomer returns one customer by id, tenant-scoped.
	GetCustomer(ctx context.Context, tenantID uint64, id string) (*types.Customer, error)

	// ListCustomers returns one page of the list view plus the unpaged
	// total. Order: created_at, id, both descending.
	ListCustomers(ctx context.Context, tenantID uint64, filter *types.CustomerListFilter) ([]*types.CustomerListItem, int64, error)

	// UpdateCustomer writes the mutable columns of an existing customer.
	// It only matches the tenant-scoped row; anything else is
	// ErrCustomerNotFound.
	UpdateCustomer(ctx context.Context, c *types.Customer) error

	// DeleteCustomer soft-deletes the customer in its own tenant.
	DeleteCustomer(ctx context.Context, tenantID uint64, id string) error
}

// CustomerService is the business layer behind the customer REST API.
// Tenant and user come from ctx (types.TenantIDContextKey,
// types.UserIDContextKey), never from arguments. Every method starts with
// enterpriseIdentity; a missing tenant or user is 401.
type CustomerService interface {
	CreateCustomer(ctx context.Context, req *types.CreateCustomerRequest) (*types.Customer, error)
	ListCustomers(ctx context.Context, filter *types.CustomerListFilter) (*types.CustomerListResult, error)
	GetCustomer(ctx context.Context, id string) (*types.Customer, error)
	UpdateCustomer(ctx context.Context, id string, req *types.UpdateCustomerRequest) (*types.Customer, error)
	DeleteCustomer(ctx context.Context, id string) error
}
