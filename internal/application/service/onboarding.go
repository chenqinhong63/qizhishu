package service

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// onboardingService is the business layer behind the employee-onboarding
// REST API. Tenant and user come from ctx (enterpriseIdentity, TASK-A3),
// never from arguments; every repository call is tenant scoped.
type onboardingService struct {
	repo  interfaces.OnboardingRepository
	audit interfaces.AuditLogService
	now   func() time.Time
}

// NewOnboardingService builds the service. audit may be nil: auditing
// is best-effort and never breaks the business operation.
func NewOnboardingService(
	repo interfaces.OnboardingRepository,
	audit interfaces.AuditLogService,
) interfaces.OnboardingService {
	return &onboardingService{repo: repo, audit: audit, now: time.Now}
}

var _ interfaces.OnboardingService = (*onboardingService)(nil)

// record writes one audit row. Best-effort by design: a failing audit
// table must not undo or block the business operation.
func (s *onboardingService) record(
	ctx context.Context,
	tenantID uint64,
	taskID string,
	action types.AuditAction,
) {
	if s.audit == nil || tenantID == 0 || taskID == "" {
		return
	}
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: auditActor(ctx),
		ActorRole:   auditActorRole(ctx),
		Action:      action,
		TargetType:  "onboarding_task",
		TargetID:    taskID,
		Outcome:     types.AuditOutcomeSuccess,
	})
}

func normalizeOnboardingFilter(filter *types.OnboardingTaskListFilter) *types.OnboardingTaskListFilter {
	if filter == nil {
		filter = &types.OnboardingTaskListFilter{}
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 || filter.PageSize > 100 {
		filter.PageSize = 20
	}
	return filter
}

func (s *onboardingService) CreateOnboardingTask(ctx context.Context, req *types.CreateOnboardingTaskRequest) (*types.OnboardingTask, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	ownerID := strings.TrimSpace(req.OwnerID)
	if ownerID == "" {
		ownerID = userID
	}
	task := &types.OnboardingTask{
		TenantID:     tenantID,
		EmployeeName: strings.TrimSpace(req.EmployeeName),
		JoinDate:     req.JoinDate,
		Item:         strings.TrimSpace(req.Item),
		OwnerID:      ownerID,
		DueDate:      req.DueDate,
	}
	if err := s.repo.CreateTask(ctx, task); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, task.ID, types.AuditActionOnboardingTaskCreated)
	return task, nil
}

func (s *onboardingService) CreateOnboardingChecklist(ctx context.Context, req *types.CreateOnboardingChecklistRequest) ([]*types.OnboardingTask, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	ownerID := strings.TrimSpace(req.OwnerID)
	if ownerID == "" {
		ownerID = userID
	}
	tasks := make([]*types.OnboardingTask, 0, len(types.DefaultOnboardingChecklistTemplate))
	for _, tmpl := range types.DefaultOnboardingChecklistTemplate {
		due := req.JoinDate.Time.AddDate(0, 0, tmpl.DueOffsetDays)
		tasks = append(tasks, &types.OnboardingTask{
			TenantID:     tenantID,
			EmployeeName: strings.TrimSpace(req.EmployeeName),
			JoinDate:     req.JoinDate,
			Item:         tmpl.Item,
			OwnerID:      ownerID,
			DueDate:      types.NewDateOnly(due),
		})
	}
	if err := s.repo.CreateTasks(ctx, tasks); err != nil {
		return nil, err
	}
	if len(tasks) > 0 {
		s.record(ctx, tenantID, tasks[0].ID, types.AuditActionOnboardingChecklistCreated)
	}
	return tasks, nil
}

func (s *onboardingService) ListOnboardingTasks(ctx context.Context, filter *types.OnboardingTaskListFilter) (*types.OnboardingTaskListResult, error) {
	tenantID, _, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	filter = normalizeOnboardingFilter(filter)
	items, total, err := s.repo.ListTasks(ctx, tenantID, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.OnboardingTask{}
	}
	return &types.OnboardingTaskListResult{Items: items, Total: total, Page: filter.Page, PageSize: filter.PageSize}, nil
}

// ListMyOnboardingTasks lists only the items the caller owns
// (owner_id = caller user id): the employee self-service view.
func (s *onboardingService) ListMyOnboardingTasks(ctx context.Context, filter *types.OnboardingTaskListFilter) (*types.OnboardingTaskListResult, error) {
	tenantID, userID, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	filter = normalizeOnboardingFilter(filter)
	mine := *filter
	mine.OwnerID = userID
	items, total, err := s.repo.ListTasks(ctx, tenantID, &mine)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.OnboardingTask{}
	}
	return &types.OnboardingTaskListResult{Items: items, Total: total, Page: filter.Page, PageSize: filter.PageSize}, nil
}

func (s *onboardingService) GetOnboardingTask(ctx context.Context, id string) (*types.OnboardingTask, error) {
	tenantID, _, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.GetTask(ctx, tenantID, id)
}

func (s *onboardingService) UpdateOnboardingTask(ctx context.Context, id string, req *types.UpdateOnboardingTaskRequest) (*types.OnboardingTask, error) {
	tenantID, _, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	task, err := s.repo.GetTask(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if req.EmployeeName != nil {
		task.EmployeeName = strings.TrimSpace(*req.EmployeeName)
	}
	if req.JoinDate != nil {
		task.JoinDate = *req.JoinDate
	}
	if req.Item != nil {
		task.Item = strings.TrimSpace(*req.Item)
	}
	if req.OwnerID != nil {
		task.OwnerID = strings.TrimSpace(*req.OwnerID)
	}
	if req.DueDate != nil {
		task.DueDate = *req.DueDate
	}
	if err := s.repo.UpdateTask(ctx, task); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, task.ID, types.AuditActionOnboardingTaskUpdated)
	return task, nil
}

func (s *onboardingService) SetOnboardingTaskDone(ctx context.Context, id string, done bool) (*types.OnboardingTask, error) {
	tenantID, _, err := enterpriseIdentity(ctx)
	if err != nil {
		return nil, err
	}
	task, err := s.repo.SetTaskDone(ctx, tenantID, id, done, s.now().UTC())
	if err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, task.ID, types.AuditActionOnboardingTaskUpdated)
	return task, nil
}

func (s *onboardingService) DeleteOnboardingTask(ctx context.Context, id string) error {
	tenantID, _, err := enterpriseIdentity(ctx)
	if err != nil {
		return err
	}
	if _, err := s.repo.GetTask(ctx, tenantID, id); err != nil {
		return err
	}
	if err := s.repo.DeleteTask(ctx, tenantID, id); err != nil {
		return err
	}
	s.record(ctx, tenantID, id, types.AuditActionOnboardingTaskDeleted)
	return nil
}
