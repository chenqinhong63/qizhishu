package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// fakeOnboardingRepo is an in-memory OnboardingRepository scoped by
// tenant, so service behaviour is tested without a database.
type fakeOnboardingRepo struct {
	mu    sync.Mutex
	tasks map[string]*types.OnboardingTask
}

func newFakeOnboardingRepo() *fakeOnboardingRepo {
	return &fakeOnboardingRepo{tasks: map[string]*types.OnboardingTask{}}
}

func (f *fakeOnboardingRepo) key(tenantID uint64, id string) string {
	return fmt.Sprintf("%d/%s", tenantID, id)
}

func (f *fakeOnboardingRepo) CreateTask(_ context.Context, t *types.OnboardingTask) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t.ID == "" {
		t.ID = "task-" + t.EmployeeName + "-" + t.Item
	}
	cp := *t
	f.tasks[f.key(t.TenantID, t.ID)] = &cp
	return nil
}

func (f *fakeOnboardingRepo) CreateTasks(ctx context.Context, tasks []*types.OnboardingTask) error {
	for _, t := range tasks {
		if err := f.CreateTask(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeOnboardingRepo) GetTask(_ context.Context, tenantID uint64, id string) (*types.OnboardingTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tasks[f.key(tenantID, id)]
	if !ok {
		return nil, types.ErrOnboardingTaskNotFound
	}
	cp := *t
	return &cp, nil
}

func (f *fakeOnboardingRepo) ListTasks(_ context.Context, tenantID uint64, filter *types.OnboardingTaskListFilter) ([]*types.OnboardingTask, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*types.OnboardingTask
	for _, t := range f.tasks {
		if t.TenantID != tenantID {
			continue
		}
		if filter != nil {
			if filter.EmployeeName != "" && t.EmployeeName != filter.EmployeeName {
				continue
			}
			if filter.OwnerID != "" && t.OwnerID != filter.OwnerID {
				continue
			}
			if filter.Done != nil && t.Done != *filter.Done {
				continue
			}
			if filter.Keyword != "" && !containsFold(t.EmployeeName+" "+t.Item, filter.Keyword) {
				continue
			}
		}
		cp := *t
		out = append(out, &cp)
	}
	return out, int64(len(out)), nil
}

func (f *fakeOnboardingRepo) UpdateTask(ctx context.Context, t *types.OnboardingTask) error {
	if _, err := f.GetTask(ctx, t.TenantID, t.ID); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *t
	f.tasks[f.key(t.TenantID, t.ID)] = &cp
	return nil
}

func (f *fakeOnboardingRepo) SetTaskDone(ctx context.Context, tenantID uint64, id string, done bool, at time.Time) (*types.OnboardingTask, error) {
	t, err := f.GetTask(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	t.Done = done
	if done {
		t.DoneAt = &at
	} else {
		t.DoneAt = nil
	}
	if err := f.UpdateTask(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

func (f *fakeOnboardingRepo) DeleteTask(ctx context.Context, tenantID uint64, id string) error {
	if _, err := f.GetTask(ctx, tenantID, id); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tasks, f.key(tenantID, id))
	return nil
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func TestOnboardingServiceCreateRequiresTenant(t *testing.T) {
	repo := newFakeOnboardingRepo()
	svc := NewOnboardingService(repo, nil)
	_, err := svc.CreateOnboardingTask(context.Background(), &types.CreateOnboardingTaskRequest{
		EmployeeName: "张三", Item: "提交身份证复印件",
	})
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.True(t, errors.As(err, &appErr))
	require.Equal(t, 401, appErr.HTTPCode)
}

func TestOnboardingServiceCreateValidatesInput(t *testing.T) {
	repo := newFakeOnboardingRepo()
	svc := NewOnboardingService(repo, nil)
	ctx := enterpriseCtx(10000, "hr-1", types.TenantRoleContributor)
	_, err := svc.CreateOnboardingTask(ctx, &types.CreateOnboardingTaskRequest{Item: "提交身份证复印件"})
	require.ErrorIs(t, err, types.ErrOnboardingInvalidInput)
	_, err = svc.CreateOnboardingTask(ctx, &types.CreateOnboardingTaskRequest{EmployeeName: "张三"})
	require.ErrorIs(t, err, types.ErrOnboardingInvalidInput)
}

func TestOnboardingServiceCreateTaskDefaultsOwnerToCaller(t *testing.T) {
	repo := newFakeOnboardingRepo()
	audit := &fakeEnterpriseAudit{}
	svc := NewOnboardingService(repo, audit)
	ctx := enterpriseCtx(10000, "hr-1", types.TenantRoleContributor)
	task, err := svc.CreateOnboardingTask(ctx, &types.CreateOnboardingTaskRequest{
		EmployeeName: "张三", Item: "提交身份证复印件",
		JoinDate: mustOnboardingDate(t, "2026-12-15"),
		DueDate:  mustOnboardingDate(t, "2026-12-12"),
	})
	require.NoError(t, err)
	require.Equal(t, "hr-1", task.OwnerID)
	require.False(t, task.Done)
	require.Nil(t, task.DoneAt)
	require.Equal(t, uint64(10000), task.TenantID)
	require.Len(t, audit.entries, 1)
	require.Equal(t, types.AuditActionOnboardingTaskCreated, audit.entries[0].Action)
	require.Equal(t, "onboarding_task", audit.entries[0].TargetType)
}

func TestOnboardingServiceChecklistBuildsWholeTemplate(t *testing.T) {
	repo := newFakeOnboardingRepo()
	audit := &fakeEnterpriseAudit{}
	svc := NewOnboardingService(repo, audit)
	ctx := enterpriseCtx(10000, "hr-1", types.TenantRoleContributor)
	join := mustOnboardingDate(t, "2026-12-15")
	items, err := svc.CreateOnboardingChecklist(ctx, &types.CreateOnboardingChecklistRequest{
		EmployeeName: "李四", JoinDate: join,
	})
	require.NoError(t, err)
	require.Len(t, items, len(types.DefaultOnboardingChecklistTemplate))
	for i, item := range items {
		tmpl := types.DefaultOnboardingChecklistTemplate[i]
		require.Equal(t, tmpl.Item, item.Item)
		require.Equal(t, "李四", item.EmployeeName)
		require.False(t, item.Done)
		wantDue := join.Time.AddDate(0, 0, tmpl.DueOffsetDays)
		require.Equal(t, types.NewDateOnly(wantDue), item.DueDate)
	}
	// Materials are due 3 days before joining, so the scan can find them.
	require.Equal(t, "2026-12-12", items[0].DueDate.String())
	require.Len(t, audit.entries, 1)
	require.Equal(t, types.AuditActionOnboardingChecklistCreated, audit.entries[0].Action)
}

func TestOnboardingServiceChecklistRequiresJoinDate(t *testing.T) {
	repo := newFakeOnboardingRepo()
	svc := NewOnboardingService(repo, nil)
	ctx := enterpriseCtx(10000, "hr-1", types.TenantRoleContributor)
	items, err := svc.CreateOnboardingChecklist(ctx, &types.CreateOnboardingChecklistRequest{EmployeeName: "李四"})
	require.ErrorIs(t, err, types.ErrOnboardingInvalidInput)
	require.Empty(t, items)
}

func TestOnboardingServiceSetDoneStampsAndClearsDoneAt(t *testing.T) {
	repo := newFakeOnboardingRepo()
	svc := NewOnboardingService(repo, nil)
	ctx := enterpriseCtx(10000, "hr-1", types.TenantRoleContributor)
	task, err := svc.CreateOnboardingTask(ctx, &types.CreateOnboardingTaskRequest{
		EmployeeName: "张三", Item: "提交身份证复印件",
	})
	require.NoError(t, err)

	done, err := svc.SetOnboardingTaskDone(ctx, task.ID, true)
	require.NoError(t, err)
	require.True(t, done.Done)
	require.NotNil(t, done.DoneAt)

	reopened, err := svc.SetOnboardingTaskDone(ctx, task.ID, false)
	require.NoError(t, err)
	require.False(t, reopened.Done)
	require.Nil(t, reopened.DoneAt)
}

func TestOnboardingServiceCrossTenantTaskIsNotFound(t *testing.T) {
	repo := newFakeOnboardingRepo()
	svc := NewOnboardingService(repo, nil)
	ctxA := enterpriseCtx(10000, "hr-1", types.TenantRoleContributor)
	task, err := svc.CreateOnboardingTask(ctxA, &types.CreateOnboardingTaskRequest{
		EmployeeName: "张三", Item: "提交身份证复印件",
	})
	require.NoError(t, err)

	ctxB := enterpriseCtx(10001, "hr-2", types.TenantRoleContributor)
	_, err = svc.GetOnboardingTask(ctxB, task.ID)
	require.ErrorIs(t, err, types.ErrOnboardingTaskNotFound)
}

func TestOnboardingServiceListMineOnlyReturnsOwnItems(t *testing.T) {
	repo := newFakeOnboardingRepo()
	svc := NewOnboardingService(repo, nil)
	ctxHR := enterpriseCtx(10000, "hr-1", types.TenantRoleContributor)
	ctxOther := enterpriseCtx(10000, "hr-2", types.TenantRoleContributor)
	_, err := svc.CreateOnboardingTask(ctxHR, &types.CreateOnboardingTaskRequest{
		EmployeeName: "张三", Item: "提交身份证复印件",
	})
	require.NoError(t, err)
	_, err = svc.CreateOnboardingTask(ctxOther, &types.CreateOnboardingTaskRequest{
		EmployeeName: "李四", Item: "签署劳动合同",
	})
	require.NoError(t, err)

	res, err := svc.ListMyOnboardingTasks(ctxHR, &types.OnboardingTaskListFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(1), res.Total)
	require.Equal(t, "张三", res.Items[0].EmployeeName)
}

func mustOnboardingDate(t *testing.T, s string) types.DateOnly {
	t.Helper()
	d, err := types.ParseDateOnly(s)
	require.NoError(t, err)
	return d
}

var _ interfaces.OnboardingRepository = (*fakeOnboardingRepo)(nil)
