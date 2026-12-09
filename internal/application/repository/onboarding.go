package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// onboardingRepository persists onboarding checklist items.
//
// It behaves the same on PostgreSQL and SQLite (Lite edition):
//   - every statement carries "tenant_id = ?";
//   - a row of another tenant behaves like a missing row
//     (ErrOnboardingTaskNotFound), so cross-tenant existence is never
//     revealed;
//   - every timestamp compared in SQL is written and compared in UTC;
//   - dates are compared as YYYY-MM-DD strings (see DateOnly.Value).
type onboardingRepository struct {
	db  *gorm.DB
	now func() time.Time
}

// NewOnboardingRepository constructs the production onboarding
// repository backed by the shared GORM connection.
func NewOnboardingRepository(db *gorm.DB) interfaces.OnboardingRepository {
	return &onboardingRepository{db: db, now: func() time.Time { return time.Now().UTC() }}
}

var _ interfaces.OnboardingRepository = (*onboardingRepository)(nil)

func (r *onboardingRepository) CreateTask(ctx context.Context, t *types.OnboardingTask) error {
	if t == nil || t.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrOnboardingInvalidInput)
	}
	if err := r.db.WithContext(ctx).Create(t).Error; err != nil {
		return fmt.Errorf("create onboarding task: %w", err)
	}
	return nil
}

func (r *onboardingRepository) CreateTasks(ctx context.Context, tasks []*types.OnboardingTask) error {
	if len(tasks) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, t := range tasks {
			if t == nil || t.TenantID == 0 {
				return fmt.Errorf("%w: tenant is required", types.ErrOnboardingInvalidInput)
			}
			if err := tx.Create(t).Error; err != nil {
				return fmt.Errorf("create onboarding task: %w", err)
			}
		}
		return nil
	})
}

func (r *onboardingRepository) GetTask(ctx context.Context, tenantID uint64, id string) (*types.OnboardingTask, error) {
	var t types.OnboardingTask
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Take(&t).Error
	if isMissing(err) {
		return nil, types.ErrOnboardingTaskNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get onboarding task: %w", err)
	}
	return &t, nil
}

func (r *onboardingRepository) ListTasks(ctx context.Context, tenantID uint64, filter *types.OnboardingTaskListFilter) ([]*types.OnboardingTask, int64, error) {
	q := r.db.WithContext(ctx).Model(&types.OnboardingTask{}).
		Where("tenant_id = ?", tenantID)
	if filter != nil {
		if kw := strings.TrimSpace(filter.Keyword); kw != "" {
			like := "%" + escapeLike(kw) + "%"
			q = q.Where("(employee_name LIKE ? ESCAPE '\\' OR item LIKE ? ESCAPE '\\')", like, like)
		}
		if filter.EmployeeName != "" {
			q = q.Where("employee_name = ?", filter.EmployeeName)
		}
		if filter.OwnerID != "" {
			q = q.Where("owner_id = ?", filter.OwnerID)
		}
		if filter.Done != nil {
			q = q.Where("done = ?", *filter.Done)
		}
		if filter.Overdue {
			today := types.NewDateOnly(r.now()).String()
			q = q.Where("done = ? AND due_date IS NOT NULL AND due_date < ?", false, today)
		}
		if filter.JoinDateFrom != "" {
			q = q.Where("join_date >= ?", filter.JoinDateFrom)
		}
		if filter.JoinDateTo != "" {
			q = q.Where("join_date <= ?", filter.JoinDateTo)
		}
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count onboarding tasks: %w", err)
	}
	page, pageSize := 1, 20
	if filter != nil {
		if filter.Page > 0 {
			page = filter.Page
		}
		if filter.PageSize > 0 {
			pageSize = filter.PageSize
		}
	}
	var items []*types.OnboardingTask
	err := q.Order("created_at DESC").Order("id DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).
		Find(&items).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list onboarding tasks: %w", err)
	}
	if items == nil {
		items = []*types.OnboardingTask{}
	}
	return items, total, nil
}

func (r *onboardingRepository) UpdateTask(ctx context.Context, t *types.OnboardingTask) error {
	if t == nil || t.TenantID == 0 {
		return fmt.Errorf("%w: tenant is required", types.ErrOnboardingInvalidInput)
	}
	res := r.db.WithContext(ctx).Model(&types.OnboardingTask{}).
		Where("tenant_id = ? AND id = ?", t.TenantID, t.ID).
		Updates(map[string]any{
			"employee_name": t.EmployeeName,
			"join_date":     t.JoinDate,
			"item":          t.Item,
			"owner_id":      t.OwnerID,
			"due_date":      t.DueDate,
			"updated_at":    r.now(),
		})
	if res.Error != nil {
		return fmt.Errorf("update onboarding task: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		if _, err := r.GetTask(ctx, t.TenantID, t.ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *onboardingRepository) SetTaskDone(ctx context.Context, tenantID uint64, id string, done bool, at time.Time) (*types.OnboardingTask, error) {
	var doneAt *time.Time
	if done {
		doneAt = &at
	}
	res := r.db.WithContext(ctx).Model(&types.OnboardingTask{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]any{
			"done":       done,
			"done_at":    doneAt,
			"updated_at": r.now(),
		})
	if res.Error != nil {
		return nil, fmt.Errorf("set onboarding task done: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		if _, err := r.GetTask(ctx, tenantID, id); err != nil {
			return nil, err
		}
	}
	return r.GetTask(ctx, tenantID, id)
}

func (r *onboardingRepository) DeleteTask(ctx context.Context, tenantID uint64, id string) error {
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Delete(&types.OnboardingTask{})
	if res.Error != nil {
		return fmt.Errorf("delete onboarding task: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return types.ErrOnboardingTaskNotFound
	}
	return nil
}
