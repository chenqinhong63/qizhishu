package service

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestGapKeyCollapsesPunctuationAndCase(t *testing.T) {
	require.Equal(t, "报销流程是什么", gapKey("报销流程是什么？"))
	require.Equal(t, "报销 流程", gapKey("  报销，流程  "))
	require.Equal(t, gapKey("How to reset"), gapKey("how to reset!"))
}

func TestMeetingBoardFiltersOverdueAndDepartment(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:board?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE meetings (
		id TEXT PRIMARY KEY, tenant_id INTEGER, title TEXT, department_name TEXT, deleted_at DATETIME
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE meeting_action_items (
		id TEXT PRIMARY KEY, tenant_id INTEGER, meeting_id TEXT, title TEXT,
		assignee_name TEXT, assignee_user_id TEXT, due_date TEXT, status TEXT,
		updated_at DATETIME, deleted_at DATETIME
	)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO meetings (id, tenant_id, title, department_name) VALUES ('m1', 1, '周会', '销售')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO meetings (id, tenant_id, title, department_name) VALUES ('m2', 1, '复盘', '研发')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO meeting_action_items
		(id, tenant_id, meeting_id, title, assignee_name, assignee_user_id, due_date, status, updated_at)
		VALUES ('a1', 1, 'm1', '报价', '张三', 'u1', '2026-12-01', 'open', '2026-12-01')`).Error)
	require.NoError(t, db.Exec(`INSERT INTO meeting_action_items
		(id, tenant_id, meeting_id, title, assignee_name, assignee_user_id, due_date, status, updated_at)
		VALUES ('a2', 1, 'm2', '修复', '李四', 'u2', '2026-12-10', 'done', '2026-12-02')`).Error)

	svc := NewMeetingBoardService(db)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.Local)
	items, total, err := svc.List(t.Context(), 1, types.MeetingActionBoardFilter{Overdue: true, Department: "销售"}, now)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Equal(t, "a1", items[0].ID)
	require.True(t, items[0].Overdue)

	items, total, err = svc.List(t.Context(), 1, types.MeetingActionBoardFilter{Assignee: "李四", Status: "done"}, now)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Equal(t, "a2", items[0].ID)
	require.False(t, items[0].Overdue)
}
