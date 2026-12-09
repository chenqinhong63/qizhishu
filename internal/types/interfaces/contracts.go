package interfaces

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// ContractRepository is the storage primitive for the contract ledger.
// Every method takes the tenant explicitly and filters on
// "tenant_id = ?"; a row from another tenant is invisible (not found),
// never an error that leaks its existence.
type ContractRepository interface {
	// CreateContract inserts a contract. The caller sets TenantID and ID.
	CreateContract(ctx context.Context, c *types.Contract) error

	// GetContract returns one contract by id, tenant-scoped.
	// A missing or foreign-tenant id yields types.ErrContractNotFound.
	GetContract(ctx context.Context, tenantID uint64, id string) (*types.Contract, error)

	// ListContracts returns one page plus the unpaged total, ordered by
	// the filter's Sort/Order (end_date asc by default). It never loads
	// more than the requested page.
	ListContracts(ctx context.Context, tenantID uint64, filter *types.ContractListFilter) ([]*types.Contract, int64, error)

	// UpdateContract writes the contract row. The caller loads the row
	// first (tenant-scoped); a missing row yields
	// types.ErrContractNotFound.
	UpdateContract(ctx context.Context, c *types.Contract) error

	// DeleteContract soft-deletes the contract (gorm DeletedAt).
	DeleteContract(ctx context.Context, tenantID uint64, id string) error
}

// ContractService is the business layer behind the contract REST API.
// Tenant and user come from ctx (types.CallerFromContext), never from
// arguments or the request body. Each method corresponds to one endpoint.
type ContractService interface {
	CreateContract(ctx context.Context, req *types.CreateContractRequest) (*types.Contract, error)
	ListContracts(ctx context.Context, filter *types.ContractListFilter) (*types.ContractListResult, error)
	GetContract(ctx context.Context, id string) (*types.Contract, error)
	UpdateContract(ctx context.Context, id string, req *types.UpdateContractRequest) (*types.Contract, error)
	DeleteContract(ctx context.Context, id string) error
}
