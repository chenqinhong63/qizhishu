package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// contractService is the business layer behind the contract ledger API.
// It is thin on purpose: validation and tenant checks live here, storage
// lives in the repository, and the router owns role gates. Audit is
// nil-tolerant (tests, Lite without an audit service): a missing audit
// service never blocks the business operation, mirroring meetingService.
type contractService struct {
	repo  interfaces.ContractRepository
	audit interfaces.AuditLogService
	now   func() time.Time
}

// NewContractService wires the contract service. audit may be nil.
func NewContractService(repo interfaces.ContractRepository, audit interfaces.AuditLogService) interfaces.ContractService {
	return &contractService{repo: repo, audit: audit, now: func() time.Time { return time.Now().UTC() }}
}

// record writes one audit row. Details carry ids and status only, never
// contract amounts or counterparty text beyond the name already on the row;
// a failing audit table must not undo or block the business operation.
func (s *contractService) record(
	ctx context.Context,
	tenantID uint64,
	contractID string,
	action types.AuditAction,
	outcome types.AuditOutcome,
) {
	if s.audit == nil || tenantID == 0 || contractID == "" {
		return
	}
	actorID := auditActor(ctx)
	actorRole := ""
	if actorID != "" {
		actorRole = auditActorRole(ctx)
	}
	var detailJSON types.JSON
	if b, err := json.Marshal(map[string]any{"contract_id": contractID}); err == nil {
		detailJSON = types.JSON(b)
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		ActorRole:   actorRole,
		Action:      action,
		ScopeType:   types.AuditScopeTypeContract,
		ScopeID:     contractID,
		TargetType:  types.AuditScopeTypeContract,
		TargetID:    contractID,
		Outcome:     outcome,
		Details:     detailJSON,
	}); err != nil {
		logger.Warnf(ctx, "contract audit %s for %s failed: %v", action, contractID, err)
	}
}

// validateContractInput is the shared boundary check for create and
// update: names are trimmed and required, end_date is required, status
// must be a ledger state, amount must not be negative. Amounts are never
// computed here — only read from the database.
func validateContractInput(name, counterparty string, endDate types.DateOnly, status types.ContractStatus, amount *float64) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: name is required", types.ErrContractInvalidInput)
	}
	if strings.TrimSpace(counterparty) == "" {
		return fmt.Errorf("%w: counterparty is required", types.ErrContractInvalidInput)
	}
	if endDate.IsZero() {
		return fmt.Errorf("%w: end_date is required", types.ErrContractInvalidInput)
	}
	if !types.ValidContractStatus(status) {
		return fmt.Errorf("%w: unknown status %q", types.ErrContractInvalidInput, status)
	}
	if amount != nil && *amount < 0 {
		return fmt.Errorf("%w: amount must not be negative", types.ErrContractInvalidInput)
	}
	return nil
}

func (s *contractService) CreateContract(ctx context.Context, req *types.CreateContractRequest) (*types.Contract, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", types.ErrContractInvalidInput)
	}
	status := req.Status
	if status == "" {
		status = types.ContractStatusActive
	}
	if err := validateContractInput(req.Name, req.Counterparty, req.EndDate, status, req.Amount); err != nil {
		return nil, err
	}
	ownerID := strings.TrimSpace(req.OwnerID)
	if ownerID == "" {
		ownerID = userID
	}
	c := &types.Contract{
		TenantID:     tenantID,
		Name:         strings.TrimSpace(req.Name),
		Counterparty: strings.TrimSpace(req.Counterparty),
		CustomerID:   req.CustomerID,
		Amount:       req.Amount,
		StartDate:    req.StartDate,
		EndDate:      req.EndDate,
		OwnerID:      ownerID,
		Status:       status,
		FileID:       req.FileID,
	}
	if err := s.repo.CreateContract(ctx, c); err != nil {
		return nil, err
	}
	c.FillDerived(s.now())
	s.record(ctx, tenantID, c.ID, types.AuditActionContractCreated, types.AuditOutcomeSuccess)
	return c, nil
}

func (s *contractService) ListContracts(ctx context.Context, filter *types.ContractListFilter) (*types.ContractListResult, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if filter == nil {
		filter = &types.ContractListFilter{}
	}
	if err := filter.Validate(); err != nil {
		return nil, err
	}
	// US-09: a non-admin caller only ever lists their own rows. The
	// filter is forced, not defaulted: a client-supplied owner_id must
	// not widen the scope to another salesperson's contracts.
	if !enterpriseSeesAllTenants(ctx) {
		filter.OwnerID = userID
	}
	items, total, err := s.repo.ListContracts(ctx, tenantID, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.Contract{}
	}
	now := s.now()
	for _, item := range items {
		item.FillDerived(now)
	}
	return &types.ContractListResult{Items: items, Total: total, Page: filter.Page, PageSize: filter.PageSize}, nil
}

func (s *contractService) GetContract(ctx context.Context, id string) (*types.Contract, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.repo.GetContract(ctx, tenantID, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	// US-09: a non-admin caller may not open another salesperson's
	// contract. A foreign row behaves like a missing row (404, never
	// 403) so its existence, counterparty and amount are not revealed.
	// The row exists, so the rejection is a real denial and is audited.
	if !enterpriseSeesAllTenants(ctx) && c.OwnerID != userID {
		recordDeniedAccess(ctx, s.audit, types.AuditScopeTypeContract, strings.TrimSpace(id))
		return nil, types.ErrContractNotFound
	}
	c.FillDerived(s.now())
	return c, nil
}

func (s *contractService) UpdateContract(ctx context.Context, id string, req *types.UpdateContractRequest) (*types.Contract, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", types.ErrContractInvalidInput)
	}
	c, err := s.repo.GetContract(ctx, tenantID, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	// The ownership check runs before any mutation: a rejected update
	// must leave the row untouched (US-09). The row exists, so the
	// rejection is a real denial and is audited.
	if !enterpriseSeesAllTenants(ctx) && c.OwnerID != userID {
		recordDeniedAccess(ctx, s.audit, types.AuditScopeTypeContract, strings.TrimSpace(id))
		return nil, types.ErrContractNotFound
	}
	// Only non-nil fields are written; the loaded row supplies the rest,
	// so a partial update cannot blank a field by accident.
	if req.Name != nil {
		c.Name = strings.TrimSpace(*req.Name)
	}
	if req.Counterparty != nil {
		c.Counterparty = strings.TrimSpace(*req.Counterparty)
	}
	if req.CustomerID != nil {
		c.CustomerID = req.CustomerID
	}
	if req.Amount != nil {
		c.Amount = req.Amount
	}
	if req.StartDate != nil {
		c.StartDate = *req.StartDate
	}
	if req.EndDate != nil {
		c.EndDate = *req.EndDate
	}
	if req.OwnerID != nil {
		c.OwnerID = strings.TrimSpace(*req.OwnerID)
	}
	if req.Status != nil {
		c.Status = *req.Status
	}
	if req.FileID != nil {
		c.FileID = req.FileID
	}
	if err := validateContractInput(c.Name, c.Counterparty, c.EndDate, c.Status, c.Amount); err != nil {
		return nil, err
	}
	if err := s.repo.UpdateContract(ctx, c); err != nil {
		return nil, err
	}
	c.FillDerived(s.now())
	s.record(ctx, tenantID, c.ID, types.AuditActionContractUpdated, types.AuditOutcomeSuccess)
	return c, nil
}

func (s *contractService) DeleteContract(ctx context.Context, id string) error {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return err
	}
	// Load first so a missing or foreign-tenant id is a 404, not a silent no-op.
	c, err := s.repo.GetContract(ctx, tenantID, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	// US-09: a non-admin caller may not delete another salesperson's row.
	// The row exists, so the rejection is a real denial and is audited.
	if !enterpriseSeesAllTenants(ctx) && c.OwnerID != userID {
		recordDeniedAccess(ctx, s.audit, types.AuditScopeTypeContract, strings.TrimSpace(id))
		return types.ErrContractNotFound
	}
	if err := s.repo.DeleteContract(ctx, tenantID, strings.TrimSpace(id)); err != nil {
		return err
	}
	s.record(ctx, tenantID, strings.TrimSpace(id), types.AuditActionContractDeleted, types.AuditOutcomeSuccess)
	return nil
}
