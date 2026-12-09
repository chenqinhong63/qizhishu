package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// FollowUpRepository persists follow-ups.
//
// Isolation contract: every method takes tenantID and customerID and must
// add "tenant_id = ? AND customer_id = ?" to every statement. A row owned
// by another tenant (or under another customer) behaves exactly like a
// missing row (ErrFollowUpNotFound), so cross-tenant existence is never
// revealed. tenantID comes from the authenticated context, never from the
// request body.
//
// CreateFollowUp is transactional: it verifies the parent customer exists
// in the same tenant (otherwise ErrCustomerNotFound) and stamps the
// customer's last_followed_at / next_follow_at in the same transaction,
// so a follow-up write can never leave the customer row unstamped.
type FollowUpRepository interface {
	// CreateFollowUp inserts a follow-up and stamps its parent customer.
	// The caller sets TenantID and CustomerID; the repository fills the
	// id. A missing parent customer is ErrCustomerNotFound.
	CreateFollowUp(ctx context.Context, f *types.FollowUp) error

	// GetParentCustomerOwnerID returns the owner_id of the parent
	// customer in this tenant, or ErrCustomerNotFound when the customer
	// does not exist in this tenant. The service layer uses it to
	// enforce the parent-customer ownership check (US-09) before
	// touching any follow-up under that customer.
	GetParentCustomerOwnerID(ctx context.Context, tenantID uint64, customerID string) (string, error)

	// GetFollowUp returns one follow-up by id, tenant- and
	// customer-scoped.
	GetFollowUp(ctx context.Context, tenantID uint64, customerID, id string) (*types.FollowUp, error)

	// ListFollowUps returns one page of the customer's follow-ups plus
	// the unpaged total. Order: created_at, id, both descending.
	ListFollowUps(ctx context.Context, tenantID uint64, customerID string, filter *types.FollowUpListFilter) ([]*types.FollowUpListItem, int64, error)

	// UpdateFollowUp writes the mutable columns of an existing
	// follow-up. It only matches the tenant- and customer-scoped row;
	// anything else is ErrFollowUpNotFound.
	UpdateFollowUp(ctx context.Context, f *types.FollowUp) error

	// DeleteFollowUp soft-deletes the follow-up in its own tenant and
	// under its own customer.
	DeleteFollowUp(ctx context.Context, tenantID uint64, customerID, id string) error
}

// FollowUpService is the business layer behind the follow-up REST API.
// Tenant and user come from ctx (types.TenantIDContextKey,
// types.UserIDContextKey), never from arguments. Every method starts with
// enterpriseIdentity; a missing tenant or user is 401. customerID comes
// from the URL path and is always re-checked tenant-scoped.
type FollowUpService interface {
	CreateFollowUp(ctx context.Context, customerID string, req *types.CreateFollowUpRequest) (*types.FollowUp, error)
	ListFollowUps(ctx context.Context, customerID string, filter *types.FollowUpListFilter) (*types.FollowUpListResult, error)
	GetFollowUp(ctx context.Context, customerID, id string) (*types.FollowUp, error)
	UpdateFollowUp(ctx context.Context, customerID, id string, req *types.UpdateFollowUpRequest) (*types.FollowUp, error)
	DeleteFollowUp(ctx context.Context, customerID, id string) error
}
