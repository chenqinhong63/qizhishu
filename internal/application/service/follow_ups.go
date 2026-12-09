// Follow-up business layer: enterprise management MVP (TASK-B2).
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

// followUpService implements interfaces.FollowUpService.
type followUpService struct {
	repo  interfaces.FollowUpRepository
	audit interfaces.AuditLogService
	now   func() time.Time
}

// NewFollowUpService wires the follow-up service. audit may be nil
// (tests); auditing is then skipped.
func NewFollowUpService(repo interfaces.FollowUpRepository, audit interfaces.AuditLogService) interfaces.FollowUpService {
	return newFollowUpService(repo, audit)
}

// newFollowUpService returns the concrete type so tests can reach the clock.
func newFollowUpService(repo interfaces.FollowUpRepository, audit interfaces.AuditLogService) *followUpService {
	return &followUpService{repo: repo, audit: audit, now: time.Now}
}

var _ interfaces.FollowUpService = (*followUpService)(nil)

// record writes one audit row. Details carry ids only, never the
// follow-up text. Auditing is best-effort: a failing audit write is
// logged and ignored.
func (s *followUpService) record(
	ctx context.Context,
	tenantID uint64,
	customerID, followUpID string,
	action types.AuditAction,
	details map[string]any,
) {
	if s.audit == nil || tenantID == 0 || customerID == "" || followUpID == "" {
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
		TargetType:  "follow_up",
		TargetID:    followUpID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     detailJSON,
	}); err != nil {
		logger.Warnf(ctx, "follow-up audit %s for %s failed: %v", action, followUpID, err)
	}
}

// checkParentCustomerAccess enforces the parent-customer ownership
// check (US-09) before any follow-up under that customer is touched:
// owner/admin read the whole tenant, anyone else must own the parent
// customer. A missing or foreign-owned parent behaves like a missing
// row (ErrCustomerNotFound, never 403) so its existence, name, contact
// and amount are not revealed. The error is ErrCustomerNotFound — not
// ErrFollowUpNotFound — because the guarded resource is the parent
// customer; this matches CreateFollowUp's long-standing missing-parent
// convention, and the handler maps both to 404.
func (s *followUpService) checkParentCustomerAccess(ctx context.Context, tenantID uint64, userID, customerID string) error {
	if enterpriseSeesAllTenants(ctx) {
		return nil
	}
	ownerID, err := s.repo.GetParentCustomerOwnerID(ctx, tenantID, customerID)
	if err != nil {
		// The parent does not exist in this tenant: a plain 404, not
		// a denial, so nothing is audited.
		return err
	}
	if ownerID != userID {
		// The parent exists but belongs to another salesperson: a real
		// denial, audited (US-09). The guarded resource is the parent
		// customer, so that is the audit target.
		recordDeniedAccess(ctx, s.audit, "customer", customerID)
		return types.ErrCustomerNotFound
	}
	return nil
}

func (s *followUpService) CreateFollowUp(ctx context.Context, customerID string, req *types.CreateFollowUpRequest) (*types.FollowUp, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.checkParentCustomerAccess(ctx, tenantID, userID, customerID); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, types.ErrFollowUpInvalidInput
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	f := &types.FollowUp{
		TenantID:     tenantID,
		CustomerID:   customerID,
		AuthorID:     userID,
		Result:       req.Result,
		NextFollowAt: req.NextFollowAt,
		Note:         req.Note,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	// The repository verifies the parent customer exists in this tenant
	// (ErrCustomerNotFound otherwise) and stamps its follow-up dates in
	// the same transaction as the insert.
	if err := s.repo.CreateFollowUp(ctx, f); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, customerID, f.ID, types.AuditActionFollowUpCreated, nil)
	return s.GetFollowUp(ctx, customerID, f.ID)
}

func (s *followUpService) ListFollowUps(ctx context.Context, customerID string, filter *types.FollowUpListFilter) (*types.FollowUpListResult, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.checkParentCustomerAccess(ctx, tenantID, userID, customerID); err != nil {
		return nil, err
	}
	if filter == nil {
		filter = &types.FollowUpListFilter{}
	}
	if err := filter.Validate(); err != nil {
		return nil, err
	}
	items, total, err := s.repo.ListFollowUps(ctx, tenantID, customerID, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.FollowUpListItem{}
	}
	return &types.FollowUpListResult{Items: items, Total: total, Page: filter.Page, PageSize: filter.Limit()}, nil
}

func (s *followUpService) GetFollowUp(ctx context.Context, customerID, id string) (*types.FollowUp, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.checkParentCustomerAccess(ctx, tenantID, userID, customerID); err != nil {
		return nil, err
	}
	return s.repo.GetFollowUp(ctx, tenantID, customerID, id)
}

func (s *followUpService) UpdateFollowUp(ctx context.Context, customerID, id string, req *types.UpdateFollowUpRequest) (*types.FollowUp, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.checkParentCustomerAccess(ctx, tenantID, userID, customerID); err != nil {
		return nil, err
	}
	if req == nil {
		return nil, types.ErrFollowUpInvalidInput
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	// Load tenant- and customer-scoped first: a row of another tenant
	// (or under another customer) is a 404 here, and the update must not
	// touch fields the request leaves alone.
	f, err := s.repo.GetFollowUp(ctx, tenantID, customerID, id)
	if err != nil {
		return nil, err
	}
	if req.Result != nil {
		f.Result = *req.Result
	}
	if req.Note != nil {
		f.Note = *req.Note
	}
	if req.NextFollowAt != nil {
		f.NextFollowAt = req.NextFollowAt
	}
	if req.ClearNextFollowAt {
		f.NextFollowAt = nil
	}
	// The merged row must still carry both a result and a next date.
	if err := f.CheckContact(); err != nil {
		return nil, err
	}
	f.UpdatedAt = s.now().UTC()
	if err := s.repo.UpdateFollowUp(ctx, f); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, customerID, f.ID, types.AuditActionFollowUpUpdated, nil)
	return s.GetFollowUp(ctx, customerID, f.ID)
}

func (s *followUpService) DeleteFollowUp(ctx context.Context, customerID, id string) error {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return err
	}
	if err := s.checkParentCustomerAccess(ctx, tenantID, userID, customerID); err != nil {
		return err
	}
	if err := s.repo.DeleteFollowUp(ctx, tenantID, customerID, id); err != nil {
		return err
	}
	s.record(ctx, tenantID, customerID, id, types.AuditActionFollowUpDeleted, nil)
	return nil
}
