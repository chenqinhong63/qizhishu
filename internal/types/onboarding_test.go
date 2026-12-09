package types

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func onboardingTestTask(done bool, due, join time.Time) *OnboardingTask {
	t := &OnboardingTask{Done: done}
	if !due.IsZero() {
		t.DueDate = NewDateOnly(due)
	}
	if !join.IsZero() {
		t.JoinDate = NewDateOnly(join)
	}
	return t
}

func TestOnboardingTaskIsOverdueAt(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// Due today is not overdue yet.
	assert.False(t, onboardingTestTask(false, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), time.Time{}).IsOverdueAt(now))
	// Due yesterday is overdue.
	assert.True(t, onboardingTestTask(false, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), time.Time{}).IsOverdueAt(now))
	// A done item is never overdue.
	assert.False(t, onboardingTestTask(true, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), time.Time{}).IsOverdueAt(now))
	// No due date means nothing to be overdue about.
	assert.False(t, onboardingTestTask(false, time.Time{}, time.Time{}).IsOverdueAt(now))
}

func TestOnboardingTaskNeedsMaterialReminderAt(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	// Joining in 3 days: reminder.
	assert.True(t, onboardingTestTask(false, time.Time{}, time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)).NeedsMaterialReminderAt(now))
	// Joining in 4 days: too early.
	assert.False(t, onboardingTestTask(false, time.Time{}, time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)).NeedsMaterialReminderAt(now))
	// Already joined: no reminder.
	assert.False(t, onboardingTestTask(false, time.Time{}, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)).NeedsMaterialReminderAt(now))
	// Done: no reminder even inside the window.
	assert.False(t, onboardingTestTask(true, time.Time{}, time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)).NeedsMaterialReminderAt(now))
}

func TestSummarizeOnboardingTasks(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	zhang := onboardingTestTask(true, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC))
	zhang.EmployeeName = "张三"
	li := onboardingTestTask(false, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC))
	li.EmployeeName = "李四"
	li2 := onboardingTestTask(false, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC))
	li2.EmployeeName = "李四"

	summaries := SummarizeOnboardingTasks([]*OnboardingTask{zhang, li, li2}, now)
	require.Len(t, summaries, 2)
	// Grouped in first-seen order.
	assert.Equal(t, "张三", summaries[0].EmployeeName)
	assert.Equal(t, 1, summaries[0].Total)
	assert.Equal(t, 1, summaries[0].DoneCount)
	assert.Equal(t, 0, summaries[0].OverdueCount)
	assert.Equal(t, "李四", summaries[1].EmployeeName)
	assert.Equal(t, 2, summaries[1].Total)
	assert.Equal(t, 0, summaries[1].DoneCount)
	assert.Equal(t, 1, summaries[1].OverdueCount)

	assert.Empty(t, SummarizeOnboardingTasks(nil, now))
}
