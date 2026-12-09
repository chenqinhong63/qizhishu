package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
)

func onboardingTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.OnboardingTask{}))
	return db
}

func onboardingTask(tenant uint64, employee, item string) *types.OnboardingTask {
	return &types.OnboardingTask{
		TenantID:     tenant,
		EmployeeName: employee,
		JoinDate:     types.NewDateOnly(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)),
		Item:         item,
		OwnerID:      "owner-1",
		DueDate:      types.NewDateOnly(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)),
	}
}

func TestOnboardingRepositoryTenantIsolation(t *testing.T) {
	ctx := context.Background()
	repo := NewOnboardingRepository(onboardingTestDB(t))

	task := onboardingTask(10001, "张三", "提交身份证复印件")
	require.NoError(t, repo.CreateTask(ctx, task))
	require.NotEmpty(t, task.ID)

	// Same tenant sees it; another tenant gets NotFound, never the row.
	got, err := repo.GetTask(ctx, 10001, task.ID)
	require.NoError(t, err)
	assert.Equal(t, "张三", got.EmployeeName)

	_, err = repo.GetTask(ctx, 10002, task.ID)
	assert.ErrorIs(t, err, types.ErrOnboardingTaskNotFound)

	items, total, err := repo.ListTasks(ctx, 10001, &types.OnboardingTaskListFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	assert.Len(t, items, 1)

	items, total, err = repo.ListTasks(ctx, 10002, &types.OnboardingTaskListFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, int64(0), total)
	assert.Empty(t, items)
}

func TestOnboardingRepositorySetDoneAndDelete(t *testing.T) {
	ctx := context.Background()
	repo := NewOnboardingRepository(onboardingTestDB(t))

	task := onboardingTask(10001, "李四", "签署劳动合同")
	require.NoError(t, repo.CreateTask(ctx, task))
	assert.False(t, task.Done)
	assert.Nil(t, task.DoneAt)

	doneAt := time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC)
	done, err := repo.SetTaskDone(ctx, 10001, task.ID, true, doneAt)
	require.NoError(t, err)
	assert.True(t, done.Done)
	require.NotNil(t, done.DoneAt)
	assert.True(t, done.DoneAt.Equal(doneAt))

	// Reopen clears done_at.
	reopened, err := repo.SetTaskDone(ctx, 10001, task.ID, false, doneAt)
	require.NoError(t, err)
	assert.False(t, reopened.Done)
	assert.Nil(t, reopened.DoneAt)

	// Cross-tenant set-done must not touch the row.
	_, err = repo.SetTaskDone(ctx, 10002, task.ID, true, doneAt)
	assert.ErrorIs(t, err, types.ErrOnboardingTaskNotFound)

	require.NoError(t, repo.DeleteTask(ctx, 10001, task.ID))
	_, err = repo.GetTask(ctx, 10001, task.ID)
	assert.ErrorIs(t, err, types.ErrOnboardingTaskNotFound)

	// Deleting again is NotFound, not success.
	assert.ErrorIs(t, repo.DeleteTask(ctx, 10001, task.ID), types.ErrOnboardingTaskNotFound)
}

func TestOnboardingRepositoryListFilters(t *testing.T) {
	ctx := context.Background()
	repo := NewOnboardingRepository(onboardingTestDB(t))

	overdue := onboardingTask(10001, "王五", "提交身份证复印件")
	overdue.DueDate = types.NewDateOnly(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, repo.CreateTask(ctx, overdue))

	future := onboardingTask(10001, "王五", "完成入职培训")
	future.DueDate = types.NewDateOnly(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	require.NoError(t, repo.CreateTask(ctx, future))

	// Keyword matches employee name.
	items, total, err := repo.ListTasks(ctx, 10001, &types.OnboardingTaskListFilter{Keyword: "王五", Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	assert.Len(t, items, 2)

	// Overdue filter only returns the past-due, undone item.
	items, total, err = repo.ListTasks(ctx, 10001, &types.OnboardingTaskListFilter{Overdue: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, items, 1)
	assert.Equal(t, "提交身份证复印件", items[0].Item)

	// Marking it done removes it from the overdue list.
	_, err = repo.SetTaskDone(ctx, 10001, overdue.ID, true, time.Now().UTC())
	require.NoError(t, err)
	_, total, err = repo.ListTasks(ctx, 10001, &types.OnboardingTaskListFilter{Overdue: true, Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, int64(0), total)
}
