// Customer business layer: enterprise management MVP (TASK-B1).
// Orchestration and validation only; every tenant check and every SQL
// predicate lives in the repository. Audit is best-effort by design: a
// failing audit table must not undo or block the business operation.
package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// customerService implements interfaces.CustomerService.
type customerService struct {
	repo  interfaces.CustomerRepository
	audit interfaces.AuditLogService
	now   func() time.Time
}

// NewCustomerService wires the customer service. audit may be nil
// (tests); auditing is then skipped.
func NewCustomerService(repo interfaces.CustomerRepository, audit interfaces.AuditLogService) interfaces.CustomerService {
	return newCustomerService(repo, audit)
}

// newCustomerService returns the concrete type so tests can reach the clock.
func newCustomerService(repo interfaces.CustomerRepository, audit interfaces.AuditLogService) *customerService {
	return &customerService{repo: repo, audit: audit, now: time.Now}
}

var _ interfaces.CustomerService = (*customerService)(nil)

// record writes one audit row. Details carry ids and the changed field
// set only, never contact details. Auditing is best-effort: a failing
// audit write is logged and ignored.
func (s *customerService) record(
	ctx context.Context,
	tenantID uint64,
	customerID string,
	action types.AuditAction,
	targetType, targetID string,
	details map[string]any,
) {
	if s.audit == nil || tenantID == 0 || customerID == "" {
		return
	}
	var detailJSON types.JSON
	if len(details) > 0 {
		if b, err := json.Marshal(details); err == nil {
			detailJSON = types.JSON(b)
		}
	}
	actorID := auditActor(ctx)
	actorRole := ""
	if actorID != "" {
		actorRole = auditActorRole(ctx)
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		ActorRole:   actorRole,
		Action:      action,
		ScopeType:   "customer",
		ScopeID:     customerID,
		TargetType:  targetType,
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     detailJSON,
	}); err != nil {
		logger.Warnf(ctx, "customer audit %s for %s failed: %v", action, customerID, err)
	}
}

func (s *customerService) CreateCustomer(ctx context.Context, req *types.CreateCustomerRequest) (*types.Customer, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, types.ErrCustomerInvalidInput
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	stage := req.Stage
	if stage == "" {
		stage = types.CustomerStageLead
	}
	valueLevel := req.ValueLevel
	if valueLevel == "" {
		valueLevel = types.CustomerValueMedium
	}
	ownerID := req.OwnerID
	if ownerID == "" {
		ownerID = userID
	}
	now := s.now().UTC()
	c := &types.Customer{
		TenantID:    tenantID,
		Name:        req.Name,
		ContactName: req.ContactName,
		ContactWay:  req.ContactWay,
		OwnerID:     ownerID,
		Stage:       stage,
		ValueLevel:  valueLevel,
		Amount:      req.Amount,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateCustomer(ctx, c); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, c.ID, types.AuditActionCustomerCreated, "customer", c.ID,
		map[string]any{"stage": string(stage), "value_level": string(valueLevel)})
	// Return the created row directly: re-fetching through GetCustomer
	// would 404 when a caller creates a row for another owner.
	return c, nil
}

func (s *customerService) ListCustomers(ctx context.Context, filter *types.CustomerListFilter) (*types.CustomerListResult, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if filter == nil {
		filter = &types.CustomerListFilter{}
	}
	if err := filter.Validate(); err != nil {
		return nil, err
	}
	// US-09: a non-admin caller only ever lists their own rows. The
	// filter is forced, not defaulted: a client-supplied owner_id must
	// not widen the scope to another salesperson's customers.
	if !enterpriseSeesAllTenants(ctx) {
		filter.OwnerID = userID
	}
	items, total, err := s.repo.ListCustomers(ctx, tenantID, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.CustomerListItem{}
	}
	return &types.CustomerListResult{Items: items, Total: total, Page: filter.Page, PageSize: filter.Limit()}, nil
}

func (s *customerService) GetCustomer(ctx context.Context, id string) (*types.Customer, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.repo.GetCustomer(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	// US-09: a non-admin caller may not open another salesperson's
	// customer. A foreign row behaves like a missing row (404, never
	// 403) so its existence, name, contact and amount are not revealed.
	// The row exists, so the rejection is a real denial and is audited.
	if !enterpriseSeesAllTenants(ctx) && c.OwnerID != userID {
		recordDeniedAccess(ctx, s.audit, "customer", id)
		return nil, types.ErrCustomerNotFound
	}
	return c, nil
}

func (s *customerService) UpdateCustomer(ctx context.Context, id string, req *types.UpdateCustomerRequest) (*types.Customer, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, types.ErrCustomerInvalidInput
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	// Load tenant-scoped first: a row of another tenant is a 404 here,
	// and the update must not touch fields the request leaves alone.
	// The ownership check runs before any mutation: a rejected update
	// must leave the row untouched (US-09).
	c, err := s.repo.GetCustomer(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	// The ownership check runs before any mutation: a rejected update
	// must leave the row untouched (US-09). The row exists, so the
	// rejection is a real denial and is audited.
	if !enterpriseSeesAllTenants(ctx) && c.OwnerID != userID {
		recordDeniedAccess(ctx, s.audit, "customer", id)
		return nil, types.ErrCustomerNotFound
	}
	var changed []string
	if req.Name != nil && *req.Name != c.Name {
		c.Name, changed = *req.Name, append(changed, "name")
	}
	if req.ContactName != nil && *req.ContactName != c.ContactName {
		c.ContactName, changed = *req.ContactName, append(changed, "contact_name")
	}
	if req.ContactWay != nil && *req.ContactWay != c.ContactWay {
		c.ContactWay, changed = *req.ContactWay, append(changed, "contact_way")
	}
	if req.OwnerID != nil && *req.OwnerID != c.OwnerID {
		c.OwnerID, changed = *req.OwnerID, append(changed, "owner_id")
	}
	if req.Stage != nil && *req.Stage != c.Stage {
		c.Stage, changed = *req.Stage, append(changed, "stage")
	}
	if req.ValueLevel != nil && *req.ValueLevel != c.ValueLevel {
		c.ValueLevel, changed = *req.ValueLevel, append(changed, "value_level")
	}
	if req.Amount != nil {
		c.Amount, changed = req.Amount, append(changed, "amount")
	}
	c.UpdatedAt = s.now().UTC()
	if err := s.repo.UpdateCustomer(ctx, c); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, c.ID, types.AuditActionCustomerUpdated, "customer", c.ID,
		map[string]any{"changed": changed})
	// Return the updated row directly: re-fetching through GetCustomer
	// would 404 when the update transfers ownership to someone else.
	return c, nil
}

func (s *customerService) DeleteCustomer(ctx context.Context, id string) error {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return err
	}
	// Load first so a missing, foreign-tenant or foreign-owner id is a
	// 404, not a silent no-op (US-09). A foreign row that exists is a
	// real denial and is audited; a missing row is not.
	c, err := s.repo.GetCustomer(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if !enterpriseSeesAllTenants(ctx) && c.OwnerID != userID {
		recordDeniedAccess(ctx, s.audit, "customer", id)
		return types.ErrCustomerNotFound
	}
	if err := s.repo.DeleteCustomer(ctx, tenantID, id); err != nil {
		return err
	}
	s.record(ctx, tenantID, id, types.AuditActionCustomerDeleted, "customer", id, nil)
	return nil
}
