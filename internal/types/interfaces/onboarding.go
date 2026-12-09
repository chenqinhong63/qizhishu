package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// OnboardingRepository persists onboarding checklist items.
//
// Isolation contract: every method takes tenantID and must add
// "tenant_id = ?" to every statement. A row owned by another tenant
// behaves exactly like a missing row (ErrOnboardingTaskNotFound), so
// cross-tenant existence is never revealed. tenantID comes from the
// authenticated context, never from the request body.
type OnboardingRepository interface {
	// CreateTask inserts one item. The caller sets TenantID; the id is
	// assigned by BeforeCreate when empty.
	CreateTask(ctx context.Context, t *types.OnboardingTask) error

	// CreateTasks inserts a whole checklist in one transaction: either
	// every template item lands or none does.
	CreateTasks(ctx context.Context, tasks []*types.OnboardingTask) error

	// GetTask returns one live item, or ErrOnboardingTaskNotFound.
	GetTask(ctx context.Context, tenantID uint64, id string) (*types.OnboardingTask, error)

	// ListTasks returns one page plus the unpaged total, newest first
	// (created_at, id, both descending). Filter fields left empty are
	// ignored; Overdue selects undone items whose due date has passed.
	ListTasks(ctx context.Context, tenantID uint64, filter *types.OnboardingTaskListFilter) ([]*types.OnboardingTask, int64, error)

	// UpdateTask writes the editable fields of one live item.
	UpdateTask(ctx context.Context, t *types.OnboardingTask) error

	// SetTaskDone flips Done on one live item. When done is true DoneAt
	// is stamped with at; when false DoneAt is cleared. The returned row
	// is the updated item.
	SetTaskDone(ctx context.Context, tenantID uint64, id string, done bool, at time.Time) (*types.OnboardingTask, error)

	// DeleteTask soft-deletes one live item.
	DeleteTask(ctx context.Context, tenantID uint64, id string) error
}

// OnboardingService is the business layer behind the onboarding REST
// API. Tenant and user come from ctx (types.CallerFromContext), never
// from arguments. Each method corresponds to one endpoint under
// /api/v1/employee-onboarding; the sentinel errors in
// internal/types/onboarding.go carry the HTTP mapping.
type OnboardingService interface {
	CreateOnboardingTask(ctx context.Context, req *types.CreateOnboardingTaskRequest) (*types.OnboardingTask, error)

	// CreateOnboardingChecklist builds a whole checklist for one new
	// employee from DefaultOnboardingChecklistTemplate.
	CreateOnboardingChecklist(ctx context.Context, req *types.CreateOnboardingChecklistRequest) ([]*types.OnboardingTask, error)

	ListOnboardingTasks(ctx context.Context, filter *types.OnboardingTaskListFilter) (*types.OnboardingTaskListResult, error)

	// ListMyOnboardingTasks lists only the items the caller owns
	// (owner_id = caller user id): the employee self-service view.
	ListMyOnboardingTasks(ctx context.Context, filter *types.OnboardingTaskListFilter) (*types.OnboardingTaskListResult, error)

	GetOnboardingTask(ctx context.Context, id string) (*types.OnboardingTask, error)
	UpdateOnboardingTask(ctx context.Context, id string, req *types.UpdateOnboardingTaskRequest) (*types.OnboardingTask, error)

	// SetOnboardingTaskDone checks one item off (done=true stamps
	// done_at) or reopens it (done=false clears done_at).
	SetOnboardingTaskDone(ctx context.Context, id string, done bool) (*types.OnboardingTask, error)

	DeleteOnboardingTask(ctx context.Context, id string) error
}
