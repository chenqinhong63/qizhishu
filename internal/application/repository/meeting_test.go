package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// These tests run the REAL migrations and then the repository, so SQL that only
// one dialect accepts cannot slip through. SQLite always runs; PostgreSQL runs
// when WEKNORA_MIGRATION_TEST_POSTGRES_DSN points at a disposable database
// (the same variable the migration tests use). Every test works inside its own
// freshly allocated tenants, so a shared database needs no cleanup.

var meetingTenantSeq atomic.Uint64

func init() {
	meetingTenantSeq.Store(uint64(time.Now().UnixNano()%1_000_000_000) + 1_000_000)
}

type meetingTestEnv struct {
	t      *testing.T
	db     *gorm.DB
	repo   interfaces.MeetingRepository
	tenant uint64 // the tenant under test
	other  uint64 // a second tenant that must never see tenant's data
	ctx    context.Context
}

func meetingRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "go.mod not found above the test directory")
		dir = parent
	}
}

func openMeetingSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	t.Chdir(meetingRepoRoot(t))
	dbPath := filepath.Join(t.TempDir(), "meeting-repo.db")
	require.NoError(t, database.RunMigrationsWithOptions("sqlite3://unused", database.MigrationOptions{SQLiteDBPath: dbPath}))

	// Same pragmas as the Lite container: WAL plus a busy timeout.
	db, err := gorm.Open(sqlite.Open(dbPath+"?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func openMeetingPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to run the PostgreSQL meeting repository tests")
	}
	t.Chdir(meetingRepoRoot(t))
	require.NoError(t, database.RunMigrationsWithOptions(dsn, database.MigrationOptions{}))

	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := gorm.Open(postgres.Open(dsn+sep+"TimeZone=UTC"), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// onMeetingDBs runs fn once per available dialect.
func onMeetingDBs(t *testing.T, fn func(env *meetingTestEnv)) {
	t.Helper()
	for name, open := range map[string]func(*testing.T) *gorm.DB{
		"sqlite":   openMeetingSQLite,
		"postgres": openMeetingPostgres,
	} {
		open := open
		t.Run(name, func(t *testing.T) {
			db := open(t)
			fn(&meetingTestEnv{
				t:      t,
				db:     db,
				repo:   NewMeetingRepository(db),
				tenant: meetingTenantSeq.Add(2),
				other:  meetingTenantSeq.Add(2) + 1,
				ctx:    context.Background(),
			})
		})
	}
}

func mustDate(t *testing.T, s string) types.DateOnly {
	t.Helper()
	d, err := types.ParseDateOnly(s)
	require.NoError(t, err)
	return d
}

func (e *meetingTestEnv) newMeeting(title string) *types.Meeting {
	e.t.Helper()
	m := &types.Meeting{
		TenantID:      e.tenant,
		Title:         title,
		MeetingDate:   mustDate(e.t, "2026-12-03"),
		RawTranscript: "张三：我们开始。\n李四：好的。",
		CreatedBy:     "user-1",
		UpdatedBy:     "user-1",
	}
	require.NoError(e.t, e.repo.CreateMeeting(e.ctx, m))
	return m
}

// setStatus moves a meeting to a state without going through the repository,
// to build fixtures for state-machine tests.
func (e *meetingTestEnv) setStatus(id string, status types.MeetingStatus, archive types.MeetingArchiveStatus) {
	e.t.Helper()
	require.NoError(e.t, e.db.Model(&types.Meeting{}).Where("id = ?", id).
		UpdateColumns(map[string]any{"status": string(status), "archive_status": string(archive)}).Error)
}

func (e *meetingTestEnv) get(id string) *types.Meeting {
	e.t.Helper()
	m, err := e.repo.GetMeeting(e.ctx, e.tenant, id)
	require.NoError(e.t, err)
	return m
}

func (e *meetingTestEnv) newAction(meetingID, title string) *types.MeetingActionItem {
	e.t.Helper()
	item := &types.MeetingActionItem{TenantID: e.tenant, MeetingID: meetingID, Title: title}
	require.NoError(e.t, e.repo.CreateActionItem(e.ctx, item))
	return item
}

func (e *meetingTestEnv) newRisk(meetingID, title string) *types.MeetingRisk {
	e.t.Helper()
	risk := &types.MeetingRisk{TenantID: e.tenant, MeetingID: meetingID, Title: title}
	require.NoError(e.t, e.repo.CreateRisk(e.ctx, risk))
	return risk
}

func (e *meetingTestEnv) startGeneration(id string) *types.Meeting {
	e.t.Helper()
	now := time.Now().UTC()
	m, err := e.repo.BeginGeneration(e.ctx, &types.MeetingGenerationStart{
		TenantID: e.tenant, MeetingID: id, ModelID: "model-a", UpdatedBy: "user-1",
		Now: now, StaleBefore: now.Add(-types.MeetingGenerationStaleAfter),
	})
	require.NoError(e.t, err)
	return m
}

func (e *meetingTestEnv) countUnscoped(model any, where string, args ...any) int64 {
	e.t.Helper()
	var n int64
	require.NoError(e.t, e.db.Unscoped().Model(model).Where(where, args...).Count(&n).Error)
	return n
}

// ---------------------------------------------------------------------------

func TestMeetingRepository_CreateAndGet(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("需求评审会")
		assert.NotEmpty(t, m.ID)
		assert.Len(t, m.TranscriptHash, 64)
		assert.Equal(t, len([]rune(m.RawTranscript)), m.TranscriptLength)

		got := e.get(m.ID)
		assert.Equal(t, "需求评审会", got.Title)
		assert.Equal(t, "2026-12-03", got.MeetingDate.String())
		assert.Equal(t, types.MeetingStatusDraft, got.Status)
		assert.Equal(t, types.MeetingArchiveNotArchived, got.ArchiveStatus)
		assert.Equal(t, 0, got.GenerationVersion)
		assert.Equal(t, m.RawTranscript, got.RawTranscript)
		assert.Empty(t, got.Participants)

		empty := &types.Meeting{TenantID: e.tenant, Title: "空会议", MeetingDate: mustDate(t, "2026-12-03")}
		require.NoError(t, e.repo.CreateMeeting(e.ctx, empty))
		assert.Equal(t, "", empty.TranscriptHash)
		assert.Equal(t, 0, empty.TranscriptLength)

		detail, err := e.repo.GetMeetingDetail(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		require.NotNil(t, detail.ActionItems)
		require.NotNil(t, detail.Risks)
		assert.Empty(t, detail.ActionItems)
		assert.Empty(t, detail.Risks)

		_, err = e.repo.GetMeeting(e.ctx, e.tenant, "does-not-exist")
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)

		bad := &types.Meeting{Title: "no tenant", MeetingDate: mustDate(t, "2026-12-03")}
		assert.ErrorIs(t, e.repo.CreateMeeting(e.ctx, bad), types.ErrMeetingInvalidInput)
		noDate := &types.Meeting{TenantID: e.tenant, Title: "no date"}
		assert.ErrorIs(t, e.repo.CreateMeeting(e.ctx, noDate), types.ErrMeetingInvalidInput)
	})
}

func TestMeetingRepository_TenantIsolation(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("机密会议")
		item := e.newAction(m.ID, "待办")
		risk := e.newRisk(m.ID, "风险")
		now := time.Now().UTC()

		// A foreign tenant sees nothing, exactly like a missing row.
		_, err := e.repo.GetMeeting(e.ctx, e.other, m.ID)
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)
		_, err = e.repo.GetMeetingDetail(e.ctx, e.other, m.ID)
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)

		items, total, err := e.repo.ListMeetings(e.ctx, e.other, &types.MeetingListFilter{})
		require.NoError(t, err)
		assert.Zero(t, total)
		assert.Empty(t, items)

		edit := *m
		edit.TenantID = e.other
		edit.Title = "被篡改"
		assert.ErrorIs(t, e.repo.UpdateMeetingContent(e.ctx, &edit), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.DeleteMeeting(e.ctx, e.other, m.ID), types.ErrMeetingNotFound)

		_, err = e.repo.BeginGeneration(e.ctx, &types.MeetingGenerationStart{
			TenantID: e.other, MeetingID: m.ID, Now: now, StaleBefore: now,
		})
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.ConfirmMeeting(e.ctx, e.other, m.ID, "u", now), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.UnconfirmMeeting(e.ctx, e.other, m.ID, "u"), types.ErrMeetingNotFound)
		_, err = e.repo.BeginArchive(e.ctx, e.other, m.ID, "u", now)
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)
		_, err = e.repo.HasManualEdits(e.ctx, e.other, m.ID)
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.FailGeneration(e.ctx, e.other, m.ID, 1, "x"), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.SetGenerationTaskID(e.ctx, e.other, m.ID, 1, "x"), types.ErrMeetingNotFound)

		// Children: reads, writes and deletes through the foreign tenant all miss.
		_, err = e.repo.GetActionItem(e.ctx, e.other, m.ID, item.ID)
		assert.ErrorIs(t, err, types.ErrMeetingActionItemNotFound)
		_, err = e.repo.GetRisk(e.ctx, e.other, m.ID, risk.ID)
		assert.ErrorIs(t, err, types.ErrMeetingRiskNotFound)
		listed, err := e.repo.ListActionItems(e.ctx, e.other, m.ID)
		require.NoError(t, err)
		assert.Empty(t, listed)

		foreignItem := *item
		foreignItem.TenantID = e.other
		foreignItem.Title = "被篡改"
		assert.ErrorIs(t, e.repo.UpdateActionItem(e.ctx, &foreignItem), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.DeleteActionItem(e.ctx, e.other, m.ID, item.ID), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.DeleteRisk(e.ctx, e.other, m.ID, risk.ID), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.CreateActionItem(e.ctx,
			&types.MeetingActionItem{TenantID: e.other, MeetingID: m.ID, Title: "注入"}), types.ErrMeetingNotFound)

		// Nothing of the owner's data changed.
		assert.Equal(t, "机密会议", e.get(m.ID).Title)
		got, err := e.repo.GetActionItem(e.ctx, e.tenant, m.ID, item.ID)
		require.NoError(t, err)
		assert.Equal(t, "待办", got.Title)
		assert.EqualValues(t, 1, e.countUnscoped(&types.MeetingActionItem{}, "meeting_id = ?", m.ID))
	})
}

func TestMeetingRepository_UpdateMeetingContent(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("原标题")
		before := e.get(m.ID)

		edit := e.get(m.ID)
		edit.Title = "新标题"
		edit.MeetingDate = mustDate(t, "2026-12-05")
		edit.ProjectName = "WeKnora"
		edit.Participants = types.StringArray{"张三", "李四"}
		edit.RawTranscript = "全新的转写文本"
		edit.Summary = "摘要"
		edit.Discussions = types.MeetingDiscussions{{Topic: "议题", Points: []string{"点1"}}}
		edit.Conclusions = types.MeetingConclusions{{ID: "c-1", Content: "结论"}}
		edit.UpdatedBy = "user-2"
		require.NoError(t, e.repo.UpdateMeetingContent(e.ctx, edit))

		got := e.get(m.ID)
		assert.Equal(t, "新标题", got.Title)
		assert.Equal(t, "2026-12-05", got.MeetingDate.String())
		assert.Equal(t, "WeKnora", got.ProjectName)
		assert.Equal(t, types.StringArray{"张三", "李四"}, got.Participants)
		assert.Equal(t, "全新的转写文本", got.RawTranscript)
		assert.NotEqual(t, before.TranscriptHash, got.TranscriptHash, "hash follows the transcript")
		assert.Equal(t, 7, got.TranscriptLength)
		assert.Equal(t, "摘要", got.Summary)
		require.Len(t, got.Discussions, 1)
		assert.Equal(t, []string{"点1"}, got.Discussions[0].Points)
		require.Len(t, got.Conclusions, 1)
		assert.Equal(t, "user-2", got.UpdatedBy)
		assert.Equal(t, types.MeetingStatusDraft, got.Status, "content edits never change the status")

		// Clearing lists works (an empty slice is a real value, not "unchanged").
		edit = e.get(m.ID)
		edit.Participants = nil
		edit.Discussions = nil
		require.NoError(t, e.repo.UpdateMeetingContent(e.ctx, edit))
		got = e.get(m.ID)
		assert.Empty(t, got.Participants)
		assert.Empty(t, got.Discussions)

		// Locked states reject the write and keep the row untouched.
		for _, status := range []types.MeetingStatus{
			types.MeetingStatusGenerating, types.MeetingStatusConfirmed, types.MeetingStatusArchived,
		} {
			e.setStatus(m.ID, status, types.MeetingArchiveNotArchived)
			locked := e.get(m.ID)
			locked.Title = "不应写入"
			assert.ErrorIs(t, e.repo.UpdateMeetingContent(e.ctx, locked), types.ErrMeetingInvalidState, string(status))
			assert.Equal(t, "新标题", e.get(m.ID).Title)
		}
		for _, status := range []types.MeetingStatus{types.MeetingStatusGenerated, types.MeetingStatusFailed} {
			e.setStatus(m.ID, status, types.MeetingArchiveNotArchived)
			ok := e.get(m.ID)
			ok.Summary = "状态 " + string(status)
			assert.NoError(t, e.repo.UpdateMeetingContent(e.ctx, ok), string(status))
		}

		gone := e.get(m.ID)
		gone.ID = "does-not-exist"
		assert.ErrorIs(t, e.repo.UpdateMeetingContent(e.ctx, gone), types.ErrMeetingNotFound)
	})
}

func TestMeetingRepository_DeleteCascadesAndSoftDeletes(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("待删除")
		keep := e.newMeeting("保留")
		e.newAction(m.ID, "a")
		e.newRisk(m.ID, "r")
		keptItem := e.newAction(keep.ID, "keep-a")

		require.NoError(t, e.repo.DeleteMeeting(e.ctx, e.tenant, m.ID))

		_, err := e.repo.GetMeeting(e.ctx, e.tenant, m.ID)
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.DeleteMeeting(e.ctx, e.tenant, m.ID), types.ErrMeetingNotFound, "second delete")
		items, err := e.repo.ListActionItems(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		assert.Empty(t, items)

		// Soft delete: rows are still there for audit/recovery, but flagged.
		assert.EqualValues(t, 1, e.countUnscoped(&types.Meeting{}, "id = ?", m.ID))
		assert.EqualValues(t, 1, e.countUnscoped(&types.MeetingActionItem{}, "meeting_id = ? AND deleted_at IS NOT NULL", m.ID))
		assert.EqualValues(t, 1, e.countUnscoped(&types.MeetingRisk{}, "meeting_id = ? AND deleted_at IS NOT NULL", m.ID))

		// The neighbour is untouched.
		_, err = e.repo.GetActionItem(e.ctx, e.tenant, keep.ID, keptItem.ID)
		assert.NoError(t, err)

		page, total, err := e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{})
		require.NoError(t, err)
		assert.EqualValues(t, 1, total)
		require.Len(t, page, 1)
		assert.Equal(t, keep.ID, page[0].ID)
	})
}

func TestMeetingRepository_ListFiltersPaginationAndCounts(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		mk := func(title, date, project, customer, dept string) *types.Meeting {
			m := &types.Meeting{
				TenantID: e.tenant, Title: title, MeetingDate: mustDate(t, date),
				ProjectName: project, CustomerName: customer, DepartmentName: dept, CreatedBy: "u1",
			}
			require.NoError(t, e.repo.CreateMeeting(e.ctx, m))
			time.Sleep(20 * time.Millisecond) // distinct created_at even on coarse clocks
			return m
		}
		a := mk("Alpha 周会", "2026-12-01", "P1", "C1", "D1")
		b := mk("100% 完成复盘", "2026-12-03", "P1", "C2", "D1")
		c := mk("100x 方案评审", "2026-12-03", "P2", "C1", "D2")
		d := mk("snake_case 讨论", "2026-12-10", "P2", "C2", "D2")
		mk("别的月份", "2027-01-15", "P3", "C3", "D3")

		// Same tenant+date: later created sorts first.
		ids := func(items []*types.MeetingListItem) []string {
			out := make([]string, len(items))
			for i, it := range items {
				out[i] = it.Title
			}
			return out
		}
		items, total, err := e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{})
		require.NoError(t, err)
		assert.EqualValues(t, 5, total)
		assert.Equal(t, []string{"别的月份", "snake_case 讨论", "100x 方案评审", "100% 完成复盘", "Alpha 周会"}, ids(items))

		// Pagination: total stays the unpaged count.
		items, total, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Page: 2, PageSize: 2})
		require.NoError(t, err)
		assert.EqualValues(t, 5, total)
		assert.Equal(t, []string{"100x 方案评审", "100% 完成复盘"}, ids(items))
		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Page: 3, PageSize: 2})
		require.NoError(t, err)
		assert.Equal(t, []string{"Alpha 周会"}, ids(items))
		items, total, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Page: 9, PageSize: 2})
		require.NoError(t, err)
		assert.EqualValues(t, 5, total)
		assert.Empty(t, items)

		// Date range is inclusive on both ends.
		items, total, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{DateFrom: "2026-12-03", DateTo: "2026-12-10"})
		require.NoError(t, err)
		assert.EqualValues(t, 3, total)
		assert.ElementsMatch(t, []string{b.ID, c.ID, d.ID}, []string{items[0].ID, items[1].ID, items[2].ID})

		// Dimension filters.
		_, total, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{ProjectName: "P1"})
		require.NoError(t, err)
		assert.EqualValues(t, 2, total)
		_, total, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{ProjectName: "P1", CustomerName: "C2", DepartmentName: "D1"})
		require.NoError(t, err)
		assert.EqualValues(t, 1, total)

		// Keyword: case-insensitive, and % / _ are literal, never wildcards.
		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Keyword: "alpha"})
		require.NoError(t, err)
		assert.Equal(t, []string{"Alpha 周会"}, ids(items))
		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Keyword: "100%"})
		require.NoError(t, err)
		assert.Equal(t, []string{"100% 完成复盘"}, ids(items))
		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Keyword: "snake_"})
		require.NoError(t, err)
		assert.Equal(t, []string{"snake_case 讨论"}, ids(items))
		_, total, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Keyword: "%"})
		require.NoError(t, err)
		assert.EqualValues(t, 1, total, "a lone % matches only the title that really contains it")
		_, total, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Keyword: `\`})
		require.NoError(t, err)
		assert.Zero(t, total)

		// Keyword also searches the summary.
		withSummary := e.get(a.ID)
		withSummary.Summary = "讨论了灰度发布策略"
		require.NoError(t, e.repo.UpdateMeetingContent(e.ctx, withSummary))
		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Keyword: "灰度"})
		require.NoError(t, err)
		assert.Equal(t, []string{"Alpha 周会"}, ids(items))

		// Status / archive_status filters.
		e.setStatus(b.ID, types.MeetingStatusConfirmed, types.MeetingArchiveFailed)
		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Status: types.MeetingStatusConfirmed})
		require.NoError(t, err)
		assert.Equal(t, []string{"100% 完成复盘"}, ids(items))
		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{ArchiveStatus: types.MeetingArchiveFailed})
		require.NoError(t, err)
		assert.Equal(t, []string{"100% 完成复盘"}, ids(items))

		// Bad dates are an input error, not a SQL error.
		_, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{DateFrom: "2026/12/01"})
		assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)

		// Counters come from grouped queries and ignore deleted children.
		first := e.newAction(c.ID, "已分配")
		first.AssigneeStatus = types.MeetingAssigneeAssigned
		first.AssigneeName = "张三"
		require.NoError(t, e.repo.UpdateActionItem(e.ctx, first))
		e.newAction(c.ID, "未分配")
		amb := e.newAction(c.ID, "多人候选")
		amb.AssigneeStatus = types.MeetingAssigneeAmbiguous
		require.NoError(t, e.repo.UpdateActionItem(e.ctx, amb))
		gone := e.newAction(c.ID, "已删除")
		require.NoError(t, e.repo.DeleteActionItem(e.ctx, e.tenant, c.ID, gone.ID))
		e.newRisk(c.ID, "风险")
		oq := &types.MeetingRisk{TenantID: e.tenant, MeetingID: c.ID, Title: "待确认", Kind: types.MeetingRiskKindOpenQuestion}
		require.NoError(t, e.repo.CreateRisk(e.ctx, oq))

		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{ProjectName: "P2", CustomerName: "C1"})
		require.NoError(t, err)
		require.Len(t, items, 1)
		assert.Equal(t, c.ID, items[0].ID)
		assert.Equal(t, 3, items[0].ActionItemCount)
		assert.Equal(t, 2, items[0].UnassignedActionCount, "unassigned + ambiguous both lack a confirmed owner")
		assert.Equal(t, 2, items[0].RiskCount, "risk_count covers risks, disputes and open questions")

		items, _, err = e.repo.ListMeetings(e.ctx, e.tenant, &types.MeetingListFilter{Keyword: "alpha"})
		require.NoError(t, err)
		assert.Zero(t, items[0].ActionItemCount)
		assert.Zero(t, items[0].UnassignedActionCount)
		assert.Zero(t, items[0].RiskCount)

		// A nil filter is the same as the empty one.
		_, total, err = e.repo.ListMeetings(e.ctx, e.tenant, nil)
		require.NoError(t, err)
		assert.EqualValues(t, 5, total)
	})
}

func TestMeetingRepository_GenerationLifecycle(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("生成流程")

		// draft -> generating, version 1.
		claimed := e.startGeneration(m.ID)
		assert.Equal(t, types.MeetingStatusGenerating, claimed.Status)
		assert.Equal(t, 1, claimed.GenerationVersion)
		assert.Equal(t, "model-a", claimed.ModelID)
		require.NotNil(t, claimed.GenerationStartedAt)
		assert.Empty(t, claimed.GenerationError)

		// A second, fresh claim is refused; so is editing while generating.
		now := time.Now().UTC()
		_, err := e.repo.BeginGeneration(e.ctx, &types.MeetingGenerationStart{
			TenantID: e.tenant, MeetingID: m.ID, Now: now, StaleBefore: now.Add(-time.Hour),
		})
		assert.ErrorIs(t, err, types.ErrMeetingGenerating)
		assert.ErrorIs(t, e.repo.CreateActionItem(e.ctx,
			&types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: "x"}), types.ErrMeetingInvalidState)

		// The task id is recorded only for the running version.
		require.NoError(t, e.repo.SetGenerationTaskID(e.ctx, e.tenant, m.ID, 1, types.MeetingExtractTaskID(m.ID, 1)))
		assert.Equal(t, types.MeetingExtractTaskID(m.ID, 1), e.get(m.ID).LastTaskID)
		assert.ErrorIs(t, e.repo.SetGenerationTaskID(e.ctx, e.tenant, m.ID, 7, "x"), types.ErrMeetingStaleGeneration)

		// A stale generating meeting may be taken over: version 2.
		takeover, err := e.repo.BeginGeneration(e.ctx, &types.MeetingGenerationStart{
			TenantID: e.tenant, MeetingID: m.ID, ModelID: "model-b", UpdatedBy: "user-2",
			Now: now, StaleBefore: now.Add(time.Hour),
		})
		require.NoError(t, err)
		assert.Equal(t, 2, takeover.GenerationVersion)
		assert.Equal(t, "model-b", takeover.ModelID)
		assert.Empty(t, takeover.LastTaskID, "a new run starts without the old task id")

		// The superseded worker can neither apply nor fail anything any more.
		stale := &types.MeetingGenerationResult{
			TenantID: e.tenant, MeetingID: m.ID, GenerationVersion: 1, Summary: "旧结果",
			ActionItems: []*types.MeetingActionItem{{Title: "旧待办"}},
		}
		assert.ErrorIs(t, e.repo.ApplyGeneration(e.ctx, stale), types.ErrMeetingStaleGeneration)
		assert.ErrorIs(t, e.repo.FailGeneration(e.ctx, e.tenant, m.ID, 1, "旧失败"), types.ErrMeetingStaleGeneration)
		got := e.get(m.ID)
		assert.Equal(t, types.MeetingStatusGenerating, got.Status)
		assert.Empty(t, got.Summary)
		assert.EqualValues(t, 0, e.countUnscoped(&types.MeetingActionItem{}, "meeting_id = ?", m.ID))

		// The current worker applies its result.
		result := &types.MeetingGenerationResult{
			TenantID: e.tenant, MeetingID: m.ID, GenerationVersion: 2, ModelID: "model-b",
			Summary:     "新摘要",
			Discussions: types.MeetingDiscussions{{Topic: "议题"}},
			Conclusions: types.MeetingConclusions{{ID: "c-1", Content: "结论"}},
			RawAIOutput: types.JSON(`{"summary":"新摘要"}`),
			ActionItems: []*types.MeetingActionItem{{Title: "待办1"}, {Title: "待办2"}, {Title: "待办3"}},
			Risks: []*types.MeetingRisk{
				{Title: "风险1", Kind: types.MeetingRiskKindRisk},
				{Title: "争议1", Kind: types.MeetingRiskKindDispute},
			},
			GeneratedAt: now,
		}
		require.NoError(t, e.repo.ApplyGeneration(e.ctx, result))

		detail, err := e.repo.GetMeetingDetail(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		assert.Equal(t, types.MeetingStatusGenerated, detail.Status)
		assert.Equal(t, "新摘要", detail.Summary)
		assert.Equal(t, "model-b", detail.ModelID)
		assert.JSONEq(t, `{"summary":"新摘要"}`, string(detail.RawAIOutput))
		require.NotNil(t, detail.GeneratedAt)
		require.Len(t, detail.Discussions, 1)
		require.Len(t, detail.Conclusions, 1)
		require.Len(t, detail.ActionItems, 3)
		for i, it := range detail.ActionItems {
			assert.Equal(t, i+1, it.SortOrder)
			assert.Equal(t, e.tenant, it.TenantID)
			assert.Equal(t, m.ID, it.MeetingID)
			assert.Equal(t, types.MeetingItemSourceAI, it.Source)
		}
		assert.Equal(t, "待办1", detail.ActionItems[0].Title)
		require.Len(t, detail.Risks, 2)
		assert.Equal(t, types.MeetingRiskKindDispute, detail.Risks[1].Kind)
		assert.Equal(t, 2, detail.Risks[1].SortOrder)

		// A late duplicate of the same result is refused: the state moved on.
		assert.ErrorIs(t, e.repo.ApplyGeneration(e.ctx, result), types.ErrMeetingStaleGeneration)

		// Regenerating replaces the children atomically (old rows soft-deleted).
		again := e.startGeneration(m.ID)
		assert.Equal(t, 3, again.GenerationVersion)
		require.NoError(t, e.repo.ApplyGeneration(e.ctx, &types.MeetingGenerationResult{
			TenantID: e.tenant, MeetingID: m.ID, GenerationVersion: 3, Summary: "第三版",
			ActionItems: []*types.MeetingActionItem{{Title: "只剩一条"}},
		}))
		detail, err = e.repo.GetMeetingDetail(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		require.Len(t, detail.ActionItems, 1)
		assert.Empty(t, detail.Risks)
		assert.Equal(t, "只剩一条", detail.ActionItems[0].Title)
		assert.EqualValues(t, 4, e.countUnscoped(&types.MeetingActionItem{}, "meeting_id = ?", m.ID), "3 old (soft-deleted) + 1 new")

		// Failure path: failed -> generating again is allowed, with the error cleared.
		e.startGeneration(m.ID)
		require.NoError(t, e.repo.FailGeneration(e.ctx, e.tenant, m.ID, 4, "模型超时"))
		failed := e.get(m.ID)
		assert.Equal(t, types.MeetingStatusFailed, failed.Status)
		assert.Equal(t, "模型超时", failed.GenerationError)
		retry := e.startGeneration(m.ID)
		assert.Equal(t, 5, retry.GenerationVersion)
		assert.Empty(t, retry.GenerationError)

		// Confirmed and archived meetings cannot be regenerated.
		for _, status := range []types.MeetingStatus{types.MeetingStatusConfirmed, types.MeetingStatusArchived} {
			e.setStatus(m.ID, status, types.MeetingArchiveNotArchived)
			_, err = e.repo.BeginGeneration(e.ctx, &types.MeetingGenerationStart{
				TenantID: e.tenant, MeetingID: m.ID, Now: now, StaleBefore: now.Add(time.Hour),
			})
			assert.ErrorIs(t, err, types.ErrMeetingInvalidState, string(status))
		}

		_, err = e.repo.BeginGeneration(e.ctx, &types.MeetingGenerationStart{
			TenantID: e.tenant, MeetingID: "does-not-exist", Now: now, StaleBefore: now,
		})
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	})
}

func TestMeetingRepository_ApplyGenerationRollsBackAsOneTransaction(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("事务回滚")
		oldItem := e.newAction(m.ID, "旧待办")
		e.newRisk(m.ID, "旧风险")
		claimed := e.startGeneration(m.ID)

		// Make the LAST insert (risks) fail after the meeting row was updated,
		// the old children were deleted and the new action items were inserted.
		const cbName = "meeting_test:fail_risk_insert"
		require.NoError(t, e.db.Callback().Create().Before("gorm:create").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement.Table == "meeting_risks" {
				_ = tx.AddError(errors.New("injected failure"))
			}
		}))
		defer func() { _ = e.db.Callback().Create().Remove(cbName) }()

		err := e.repo.ApplyGeneration(e.ctx, &types.MeetingGenerationResult{
			TenantID: e.tenant, MeetingID: m.ID, GenerationVersion: claimed.GenerationVersion, Summary: "不应落库",
			ActionItems: []*types.MeetingActionItem{{Title: "新待办"}},
			Risks:       []*types.MeetingRisk{{Title: "新风险"}},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "injected failure")

		// Everything is exactly as before: still generating, old children alive,
		// no new children, empty summary.
		got := e.get(m.ID)
		assert.Equal(t, types.MeetingStatusGenerating, got.Status)
		assert.Empty(t, got.Summary)
		assert.EqualValues(t, 1, e.countUnscoped(&types.MeetingActionItem{}, "meeting_id = ?", m.ID))
		assert.EqualValues(t, 1, e.countUnscoped(&types.MeetingActionItem{}, "meeting_id = ? AND deleted_at IS NULL AND id = ?", m.ID, oldItem.ID))
		assert.EqualValues(t, 1, e.countUnscoped(&types.MeetingRisk{}, "meeting_id = ? AND deleted_at IS NULL", m.ID))
	})
}

func TestMeetingRepository_ConcurrentBeginGenerationHasOneWinner(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("并发生成")
		const workers = 8

		var wg sync.WaitGroup
		var wins, losers atomic.Int32
		errs := make(chan error, workers)
		start := make(chan struct{})
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				now := time.Now().UTC()
				_, err := e.repo.BeginGeneration(e.ctx, &types.MeetingGenerationStart{
					TenantID: e.tenant, MeetingID: m.ID, ModelID: "m", Now: now,
					StaleBefore: now.Add(-types.MeetingGenerationStaleAfter),
				})
				switch {
				case err == nil:
					wins.Add(1)
				case errors.Is(err, types.ErrMeetingGenerating):
					losers.Add(1)
				default:
					errs <- err
				}
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("unexpected error: %v", err)
		}

		assert.EqualValues(t, 1, wins.Load(), "exactly one caller claims the generation")
		assert.EqualValues(t, workers-1, losers.Load())
		assert.Equal(t, 1, e.get(m.ID).GenerationVersion, "the version was bumped exactly once")
	})
}

func TestMeetingRepository_ConcurrentChildCreatesGetDistinctSortOrders(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("并发新增")
		const workers = 8

		var wg sync.WaitGroup
		errs := make(chan error, workers)
		start := make(chan struct{})
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				errs <- e.repo.CreateActionItem(e.ctx,
					&types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: fmt.Sprintf("t%d", i)})
			}(i)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}

		items, err := e.repo.ListActionItems(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		require.Len(t, items, workers)
		for i, it := range items {
			assert.Equal(t, i+1, it.SortOrder, "sort orders are 1..n with no duplicates or gaps")
		}
	})
}

func TestMeetingRepository_ChildEditRacesAgainstConfirm(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		// Whatever the interleaving, a confirmed meeting never gains a child
		// that was written after the confirmation.
		for round := 0; round < 5; round++ {
			m := e.newMeeting(fmt.Sprintf("确认竞态-%d", round))
			e.setStatus(m.ID, types.MeetingStatusGenerated, types.MeetingArchiveNotArchived)

			var wg sync.WaitGroup
			var createErr, confirmErr error
			wg.Add(2)
			go func() {
				defer wg.Done()
				createErr = e.repo.CreateActionItem(e.ctx,
					&types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: "竞态待办"})
			}()
			go func() {
				defer wg.Done()
				confirmErr = e.repo.ConfirmMeeting(e.ctx, e.tenant, m.ID, "u1", time.Now())
			}()
			wg.Wait()

			require.NoError(t, confirmErr)
			if createErr != nil {
				assert.ErrorIs(t, createErr, types.ErrMeetingInvalidState)
			}
			// After confirmation, further edits are always rejected.
			err := e.repo.CreateActionItem(e.ctx, &types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: "晚到"})
			assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
		}
	})
}

func TestMeetingRepository_ConfirmUnconfirmAndArchiveStateMachine(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("状态机")
		at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
		long := time.Now().UTC().Add(time.Hour)

		// Not generated yet: confirm and archive are both refused.
		assert.ErrorIs(t, e.repo.ConfirmMeeting(e.ctx, e.tenant, m.ID, "u1", at), types.ErrMeetingInvalidState)
		_, err := e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", long)
		assert.ErrorIs(t, err, types.ErrMeetingNotConfirmed)
		for _, status := range []types.MeetingStatus{
			types.MeetingStatusGenerating, types.MeetingStatusGenerated, types.MeetingStatusFailed,
		} {
			e.setStatus(m.ID, status, types.MeetingArchiveNotArchived)
			_, err = e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", long)
			assert.ErrorIs(t, err, types.ErrMeetingNotConfirmed, string(status))
		}
		assert.ErrorIs(t, e.repo.UnconfirmMeeting(e.ctx, e.tenant, m.ID, "u1"), types.ErrMeetingInvalidState)

		// generated -> confirmed.
		e.setStatus(m.ID, types.MeetingStatusGenerated, types.MeetingArchiveNotArchived)
		require.NoError(t, e.repo.ConfirmMeeting(e.ctx, e.tenant, m.ID, "user-9", at))
		got := e.get(m.ID)
		assert.Equal(t, types.MeetingStatusConfirmed, got.Status)
		assert.Equal(t, "user-9", got.ConfirmedBy)
		require.NotNil(t, got.ConfirmedAt)
		assert.True(t, got.ConfirmedAt.Equal(at), "confirmed_at keeps the instant: %v", got.ConfirmedAt)
		assert.ErrorIs(t, e.repo.ConfirmMeeting(e.ctx, e.tenant, m.ID, "u1", at), types.ErrMeetingInvalidState, "double confirm")

		// confirmed -> archiving; a second run is refused; stale ones are taken over.
		claimed, err := e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", time.Now().UTC().Add(-time.Hour))
		require.NoError(t, err)
		assert.Equal(t, types.MeetingArchiveArchiving, claimed.ArchiveStatus)
		_, err = e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", time.Now().UTC().Add(-time.Hour))
		assert.ErrorIs(t, err, types.ErrMeetingArchiving)
		retake, err := e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", long)
		require.NoError(t, err)
		assert.Equal(t, types.MeetingArchiveArchiving, retake.ArchiveStatus)

		// While archiving, withdrawing the confirmation is refused.
		assert.ErrorIs(t, e.repo.UnconfirmMeeting(e.ctx, e.tenant, m.ID, "u1"), types.ErrMeetingArchiving)
		assert.Equal(t, types.MeetingStatusConfirmed, e.get(m.ID).Status)

		// A failed archive leaves the meeting confirmed and retryable.
		require.NoError(t, e.repo.FailArchive(e.ctx, e.tenant, m.ID, strings.Repeat("错", 5000)))
		got = e.get(m.ID)
		assert.Equal(t, types.MeetingStatusConfirmed, got.Status)
		assert.Equal(t, types.MeetingArchiveFailed, got.ArchiveStatus)
		assert.Len(t, []rune(got.ArchiveError), meetingErrorTextMaxRunes, "error text is bounded")
		assert.ErrorIs(t, e.repo.FailArchive(e.ctx, e.tenant, m.ID, "again"), types.ErrMeetingInvalidState, "no longer archiving")
		assert.ErrorIs(t, e.repo.CompleteArchive(e.ctx, &types.MeetingArchiveCompletion{
			TenantID: e.tenant, MeetingID: m.ID, KnowledgeBaseID: "kb", KnowledgeID: "k",
		}), types.ErrMeetingInvalidState, "cannot complete a run that is not in progress")

		retry, err := e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", time.Now().UTC().Add(-time.Hour))
		require.NoError(t, err)
		assert.Empty(t, retry.ArchiveError, "a new run clears the previous error")

		// archiving -> archived.
		archivedAt := time.Date(2026, 12, 3, 10, 20, 0, 0, time.UTC)
		require.NoError(t, e.repo.CompleteArchive(e.ctx, &types.MeetingArchiveCompletion{
			TenantID: e.tenant, MeetingID: m.ID, KnowledgeBaseID: "kb-1", KnowledgeID: "know-1", ArchivedAt: archivedAt,
		}))
		got = e.get(m.ID)
		assert.Equal(t, types.MeetingStatusArchived, got.Status)
		assert.Equal(t, types.MeetingArchiveArchived, got.ArchiveStatus)
		assert.Equal(t, "kb-1", got.ArchivedKBID)
		assert.Equal(t, "know-1", got.ArchivedKnowledgeID)
		require.NotNil(t, got.ArchivedAt)
		assert.True(t, got.ArchivedAt.Equal(archivedAt))
		assert.Empty(t, got.ArchiveError)

		// An archived meeting is read-only until unconfirmed, and cannot be archived again.
		assert.ErrorIs(t, e.repo.CreateActionItem(e.ctx,
			&types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: "x"}), types.ErrMeetingInvalidState)
		_, err = e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", long)
		assert.ErrorIs(t, err, types.ErrMeetingInvalidState)

		// Unconfirm: back to generated; the knowledge reference is kept so the
		// next archive updates the same document.
		require.NoError(t, e.repo.UnconfirmMeeting(e.ctx, e.tenant, m.ID, "user-3"))
		got = e.get(m.ID)
		assert.Equal(t, types.MeetingStatusGenerated, got.Status)
		assert.Equal(t, types.MeetingArchiveNotArchived, got.ArchiveStatus)
		assert.Empty(t, got.ConfirmedBy)
		assert.Nil(t, got.ConfirmedAt)
		assert.Equal(t, "kb-1", got.ArchivedKBID)
		assert.Equal(t, "know-1", got.ArchivedKnowledgeID)
		assert.Equal(t, "user-3", got.UpdatedBy)
		assert.NoError(t, e.repo.CreateActionItem(e.ctx,
			&types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: "反确认后可编辑"}))

		// A silent (stale) archive no longer blocks unconfirm.
		e.setStatus(m.ID, types.MeetingStatusConfirmed, types.MeetingArchiveArchiving)
		require.NoError(t, e.db.Model(&types.Meeting{}).Where("id = ?", m.ID).
			UpdateColumn("updated_at", time.Now().UTC().Add(-2*types.MeetingArchiveStaleAfter)).Error)
		assert.NoError(t, e.repo.UnconfirmMeeting(e.ctx, e.tenant, m.ID, "u1"))
	})
}

func TestMeetingRepository_ConcurrentBeginArchiveHasOneWinner(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("并发归档")
		e.setStatus(m.ID, types.MeetingStatusConfirmed, types.MeetingArchiveNotArchived)
		const workers = 8

		var wg sync.WaitGroup
		var wins, losers atomic.Int32
		errs := make(chan error, workers)
		start := make(chan struct{})
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", time.Now().UTC().Add(-time.Hour))
				switch {
				case err == nil:
					wins.Add(1)
				case errors.Is(err, types.ErrMeetingArchiving):
					losers.Add(1)
				default:
					errs <- err
				}
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Errorf("unexpected error: %v", err)
		}
		assert.EqualValues(t, 1, wins.Load())
		assert.EqualValues(t, workers-1, losers.Load())
	})
}

func TestMeetingRepository_SetArchiveTarget(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("记录归档目标")
		past := time.Now().UTC().Add(-time.Hour)

		// Only a running archive may record a target.
		for _, status := range []types.MeetingStatus{
			types.MeetingStatusDraft, types.MeetingStatusGenerated, types.MeetingStatusArchived,
		} {
			e.setStatus(m.ID, status, types.MeetingArchiveNotArchived)
			assert.ErrorIs(t, e.repo.SetArchiveTarget(e.ctx, e.tenant, m.ID, "kb-1", "know-1"),
				types.ErrMeetingInvalidState, string(status))
		}
		e.setStatus(m.ID, types.MeetingStatusConfirmed, types.MeetingArchiveNotArchived)
		assert.ErrorIs(t, e.repo.SetArchiveTarget(e.ctx, e.tenant, m.ID, "kb-1", "know-1"),
			types.ErrMeetingInvalidState, "confirmed but not archiving")
		assert.Empty(t, e.get(m.ID).ArchivedKnowledgeID)

		// Bad arguments never reach the database.
		assert.ErrorIs(t, e.repo.SetArchiveTarget(e.ctx, e.tenant, m.ID, "", "know-1"), types.ErrMeetingInvalidInput)
		assert.ErrorIs(t, e.repo.SetArchiveTarget(e.ctx, e.tenant, m.ID, "kb-1", ""), types.ErrMeetingInvalidInput)
		assert.ErrorIs(t, e.repo.SetArchiveTarget(e.ctx, 0, m.ID, "kb-1", "know-1"), types.ErrMeetingInvalidInput)

		// While archiving the target is recorded, the state is untouched and
		// updated_at moves forward (the heartbeat).
		_, err := e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", past)
		require.NoError(t, err)
		require.NoError(t, e.db.Model(&types.Meeting{}).Where("id = ?", m.ID).
			UpdateColumn("updated_at", past).Error)
		require.NoError(t, e.repo.SetArchiveTarget(e.ctx, e.tenant, m.ID, "kb-1", "know-1"))
		got := e.get(m.ID)
		assert.Equal(t, types.MeetingStatusConfirmed, got.Status)
		assert.Equal(t, types.MeetingArchiveArchiving, got.ArchiveStatus)
		assert.Equal(t, "kb-1", got.ArchivedKBID)
		assert.Equal(t, "know-1", got.ArchivedKnowledgeID)
		assert.True(t, got.UpdatedAt.After(past.Add(30*time.Minute)), "updated_at is refreshed: %v", got.UpdatedAt)

		// The target survives a failed run, so the retry updates the same document.
		require.NoError(t, e.repo.FailArchive(e.ctx, e.tenant, m.ID, "boom"))
		got = e.get(m.ID)
		assert.Equal(t, types.MeetingArchiveFailed, got.ArchiveStatus)
		assert.Equal(t, "know-1", got.ArchivedKnowledgeID)
		retry, err := e.repo.BeginArchive(e.ctx, e.tenant, m.ID, "u1", past)
		require.NoError(t, err)
		assert.Equal(t, "know-1", retry.ArchivedKnowledgeID)

		// Another tenant behaves as if the meeting did not exist.
		assert.ErrorIs(t, e.repo.SetArchiveTarget(e.ctx, e.tenant+1, m.ID, "kb-x", "know-x"), types.ErrMeetingNotFound)
		assert.Equal(t, "know-1", e.get(m.ID).ArchivedKnowledgeID)
	})
}

func TestMeetingRepository_HasManualEdits(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("人工修改检测")
		now := time.Now().UTC()

		// Fill with AI output: untouched AI rows are not manual edits.
		claimed := e.startGeneration(m.ID)
		require.NoError(t, e.repo.ApplyGeneration(e.ctx, &types.MeetingGenerationResult{
			TenantID: e.tenant, MeetingID: m.ID, GenerationVersion: claimed.GenerationVersion, GeneratedAt: now,
			ActionItems: []*types.MeetingActionItem{{Title: "ai-a", Source: types.MeetingItemSourceAI}},
			Risks:       []*types.MeetingRisk{{Title: "ai-r", Source: types.MeetingItemSourceAI}},
		}))
		edited, err := e.repo.HasManualEdits(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		assert.False(t, edited)

		// Editing an AI action item flags it.
		items, err := e.repo.ListActionItems(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		items[0].Title = "ai-a (改)"
		items[0].IsEdited = true
		require.NoError(t, e.repo.UpdateActionItem(e.ctx, items[0]))
		edited, err = e.repo.HasManualEdits(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		assert.True(t, edited)

		// A deleted edited row no longer counts; a manual risk does.
		require.NoError(t, e.repo.DeleteActionItem(e.ctx, e.tenant, m.ID, items[0].ID))
		edited, err = e.repo.HasManualEdits(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		assert.False(t, edited)
		require.NoError(t, e.repo.CreateRisk(e.ctx, &types.MeetingRisk{
			TenantID: e.tenant, MeetingID: m.ID, Title: "手工风险", Source: types.MeetingItemSourceManual,
		}))
		edited, err = e.repo.HasManualEdits(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		assert.True(t, edited)

		_, err = e.repo.HasManualEdits(e.ctx, e.tenant, "does-not-exist")
		assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	})
}

func TestMeetingRepository_ActionItemCRUD(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("待办 CRUD")
		other := e.newMeeting("另一场会")

		a := e.newAction(m.ID, "第一条")
		b := e.newAction(m.ID, "第二条")
		assert.Equal(t, 1, a.SortOrder)
		assert.Equal(t, 2, b.SortOrder, "sort_order 0 appends")
		explicit := &types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: "指定 10", SortOrder: 10}
		require.NoError(t, e.repo.CreateActionItem(e.ctx, explicit))
		assert.Equal(t, 11, e.newAction(m.ID, "追加").SortOrder, "append goes after the current max")

		// Defaults come from the BeforeCreate hook.
		got, err := e.repo.GetActionItem(e.ctx, e.tenant, m.ID, a.ID)
		require.NoError(t, err)
		assert.Equal(t, types.MeetingAssigneeUnassigned, got.AssigneeStatus)
		assert.Equal(t, types.MeetingDueDateUnspecified, got.DueDateStatus)
		assert.Equal(t, types.MeetingLevelMedium, got.Priority)
		assert.Equal(t, types.MeetingActionOpen, got.Status)
		assert.Nil(t, got.DueDate)
		assert.False(t, got.IsEdited)

		// Update every kind of field, including a real date.
		due := mustDate(t, "2026-12-20")
		got.Title = "改过的标题"
		got.AssigneeName = "王五"
		got.AssigneeStatus = types.MeetingAssigneeAssigned
		got.DueDate = &due
		got.DueDateRaw = "下周五"
		got.DueDateStatus = types.MeetingDueDateSpecified
		got.Priority = types.MeetingLevelHigh
		got.Status = types.MeetingActionInProgress
		got.EvidenceQuote = "原话"
		got.EvidenceLineStart, got.EvidenceLineEnd = 3, 4
		got.IsEdited = true
		require.NoError(t, e.repo.UpdateActionItem(e.ctx, got))

		reread, err := e.repo.GetActionItem(e.ctx, e.tenant, m.ID, a.ID)
		require.NoError(t, err)
		assert.Equal(t, "改过的标题", reread.Title)
		assert.Equal(t, "王五", reread.AssigneeName)
		require.NotNil(t, reread.DueDate)
		assert.Equal(t, "2026-12-20", reread.DueDate.String())
		assert.Equal(t, types.MeetingLevelHigh, reread.Priority)
		assert.Equal(t, types.MeetingActionInProgress, reread.Status)
		assert.Equal(t, 3, reread.EvidenceLineStart)
		assert.True(t, reread.IsEdited)
		assert.Equal(t, types.MeetingItemSourceAI, reread.Source, "update never rewrites the source")

		// Clearing the date writes NULL.
		reread.DueDate = nil
		reread.DueDateStatus = types.MeetingDueDateUnspecified
		require.NoError(t, e.repo.UpdateActionItem(e.ctx, reread))
		cleared, err := e.repo.GetActionItem(e.ctx, e.tenant, m.ID, a.ID)
		require.NoError(t, err)
		assert.Nil(t, cleared.DueDate)

		// Editing a child touches the meeting's updated_at (list "last changed").
		before := e.get(m.ID).UpdatedAt
		time.Sleep(20 * time.Millisecond)
		cleared.Detail = "补充说明"
		require.NoError(t, e.repo.UpdateActionItem(e.ctx, cleared))
		assert.True(t, e.get(m.ID).UpdatedAt.After(before))

		// Ownership: the item belongs to ITS meeting only.
		_, err = e.repo.GetActionItem(e.ctx, e.tenant, other.ID, a.ID)
		assert.ErrorIs(t, err, types.ErrMeetingActionItemNotFound)
		wrong := *cleared
		wrong.MeetingID = other.ID
		assert.ErrorIs(t, e.repo.UpdateActionItem(e.ctx, &wrong), types.ErrMeetingActionItemNotFound)
		assert.ErrorIs(t, e.repo.DeleteActionItem(e.ctx, e.tenant, other.ID, a.ID), types.ErrMeetingActionItemNotFound)

		// Delete is a soft delete; the second delete misses.
		require.NoError(t, e.repo.DeleteActionItem(e.ctx, e.tenant, m.ID, a.ID))
		assert.ErrorIs(t, e.repo.DeleteActionItem(e.ctx, e.tenant, m.ID, a.ID), types.ErrMeetingActionItemNotFound)
		_, err = e.repo.GetActionItem(e.ctx, e.tenant, m.ID, a.ID)
		assert.ErrorIs(t, err, types.ErrMeetingActionItemNotFound)
		assert.EqualValues(t, 1, e.countUnscoped(&types.MeetingActionItem{}, "id = ? AND deleted_at IS NOT NULL", a.ID))

		listed, err := e.repo.ListActionItems(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		require.Len(t, listed, 3)
		assert.Equal(t, []int{2, 10, 11}, []int{listed[0].SortOrder, listed[1].SortOrder, listed[2].SortOrder})

		// A meeting that does not exist.
		assert.ErrorIs(t, e.repo.CreateActionItem(e.ctx,
			&types.MeetingActionItem{TenantID: e.tenant, MeetingID: "does-not-exist", Title: "x"}), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.CreateActionItem(e.ctx, &types.MeetingActionItem{Title: "no ids"}), types.ErrMeetingInvalidInput)
		assert.ErrorIs(t, e.repo.UpdateActionItem(e.ctx, &types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID}), types.ErrMeetingInvalidInput)

		// Locked meetings reject every child write.
		for _, status := range []types.MeetingStatus{
			types.MeetingStatusGenerating, types.MeetingStatusConfirmed, types.MeetingStatusArchived,
		} {
			e.setStatus(m.ID, status, types.MeetingArchiveNotArchived)
			assert.ErrorIs(t, e.repo.CreateActionItem(e.ctx,
				&types.MeetingActionItem{TenantID: e.tenant, MeetingID: m.ID, Title: "x"}), types.ErrMeetingInvalidState, string(status))
			assert.ErrorIs(t, e.repo.UpdateActionItem(e.ctx, reread), types.ErrMeetingInvalidState, string(status))
			assert.ErrorIs(t, e.repo.DeleteActionItem(e.ctx, e.tenant, m.ID, b.ID), types.ErrMeetingInvalidState, string(status))
		}
		_, err = e.repo.GetActionItem(e.ctx, e.tenant, m.ID, b.ID)
		assert.NoError(t, err, "reads stay allowed on a locked meeting")
	})
}

func TestMeetingRepository_UpdateActionItemProgress(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("进度更新")
		other := e.newMeeting("另一场会")
		item := e.newAction(m.ID, "写接口文档")
		otherItem := e.newAction(other.ID, "别的会议的待办")

		// Allowed in every state except generating, locked or not.
		for _, status := range []types.MeetingStatus{
			types.MeetingStatusDraft, types.MeetingStatusGenerated, types.MeetingStatusFailed,
			types.MeetingStatusConfirmed, types.MeetingStatusArchived,
		} {
			e.setStatus(m.ID, status, types.MeetingArchiveNotArchived)
			before := e.get(m.ID)
			require.NoError(t, e.repo.UpdateActionItemProgress(e.ctx, e.tenant, m.ID, item.ID, types.MeetingActionInProgress), string(status))
			got, err := e.repo.GetActionItem(e.ctx, e.tenant, m.ID, item.ID)
			require.NoError(t, err)
			assert.Equal(t, types.MeetingActionInProgress, got.Status, string(status))
			assert.True(t, got.IsEdited, "progress counts as a human edit: %s", status)
			after := e.get(m.ID)
			assert.Equal(t, status, after.Status, "progress never moves the meeting state")
			assert.True(t, before.UpdatedAt.Equal(after.UpdatedAt), "progress is not an edit of the minutes: %s", status)
		}

		// A generating meeting is about to lose all its action items.
		e.setStatus(m.ID, types.MeetingStatusGenerating, types.MeetingArchiveNotArchived)
		assert.ErrorIs(t, e.repo.UpdateActionItemProgress(e.ctx, e.tenant, m.ID, item.ID, types.MeetingActionDone), types.ErrMeetingInvalidState)
		got, err := e.repo.GetActionItem(e.ctx, e.tenant, m.ID, item.ID)
		require.NoError(t, err)
		assert.Equal(t, types.MeetingActionInProgress, got.Status, "the rejected write changed nothing")

		// Scope: item of another meeting, other tenant, unknown ids, bad status.
		e.setStatus(m.ID, types.MeetingStatusConfirmed, types.MeetingArchiveNotArchived)
		assert.ErrorIs(t, e.repo.UpdateActionItemProgress(e.ctx, e.tenant, m.ID, otherItem.ID, types.MeetingActionDone), types.ErrMeetingActionItemNotFound)
		assert.ErrorIs(t, e.repo.UpdateActionItemProgress(e.ctx, e.other, m.ID, item.ID, types.MeetingActionDone), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.UpdateActionItemProgress(e.ctx, e.tenant, "no-such-meeting", item.ID, types.MeetingActionDone), types.ErrMeetingNotFound)
		assert.ErrorIs(t, e.repo.UpdateActionItemProgress(e.ctx, e.tenant, m.ID, "no-such-item", types.MeetingActionDone), types.ErrMeetingActionItemNotFound)
		assert.ErrorIs(t, e.repo.UpdateActionItemProgress(e.ctx, e.tenant, m.ID, item.ID, "bogus"), types.ErrMeetingInvalidInput)
		assert.ErrorIs(t, e.repo.UpdateActionItemProgress(e.ctx, 0, m.ID, item.ID, types.MeetingActionDone), types.ErrMeetingInvalidInput)

		// Every other child write stays locked on the confirmed meeting.
		assert.ErrorIs(t, e.repo.UpdateActionItem(e.ctx, got), types.ErrMeetingInvalidState)
	})
}

func TestMeetingRepository_RiskCRUD(t *testing.T) {
	onMeetingDBs(t, func(e *meetingTestEnv) {
		m := e.newMeeting("风险 CRUD")

		r1 := e.newRisk(m.ID, "风险一")
		dispute := &types.MeetingRisk{TenantID: e.tenant, MeetingID: m.ID, Title: "争议一", Kind: types.MeetingRiskKindDispute}
		require.NoError(t, e.repo.CreateRisk(e.ctx, dispute))
		assert.Equal(t, 1, r1.SortOrder)
		assert.Equal(t, 2, dispute.SortOrder, "sort order spans all kinds of one meeting")

		got, err := e.repo.GetRisk(e.ctx, e.tenant, m.ID, r1.ID)
		require.NoError(t, err)
		assert.Equal(t, types.MeetingRiskKindRisk, got.Kind)
		assert.Equal(t, types.MeetingLevelMedium, got.Severity)
		assert.Equal(t, types.MeetingRiskOpen, got.Status)

		got.Kind = types.MeetingRiskKindOpenQuestion
		got.Severity = types.MeetingLevelHigh
		got.Status = types.MeetingRiskMitigated
		got.Description = "描述"
		got.Impact = "影响"
		got.Mitigation = "措施"
		got.OwnerName = "赵六"
		got.IsEdited = true
		require.NoError(t, e.repo.UpdateRisk(e.ctx, got))
		reread, err := e.repo.GetRisk(e.ctx, e.tenant, m.ID, r1.ID)
		require.NoError(t, err)
		assert.Equal(t, types.MeetingRiskKindOpenQuestion, reread.Kind)
		assert.Equal(t, types.MeetingLevelHigh, reread.Severity)
		assert.Equal(t, types.MeetingRiskMitigated, reread.Status)
		assert.Equal(t, "赵六", reread.OwnerName)
		assert.True(t, reread.IsEdited)

		require.NoError(t, e.repo.DeleteRisk(e.ctx, e.tenant, m.ID, r1.ID))
		assert.ErrorIs(t, e.repo.DeleteRisk(e.ctx, e.tenant, m.ID, r1.ID), types.ErrMeetingRiskNotFound)
		_, err = e.repo.GetRisk(e.ctx, e.tenant, m.ID, r1.ID)
		assert.ErrorIs(t, err, types.ErrMeetingRiskNotFound)
		assert.ErrorIs(t, e.repo.UpdateRisk(e.ctx, reread), types.ErrMeetingRiskNotFound)

		listed, err := e.repo.ListRisks(e.ctx, e.tenant, m.ID)
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Equal(t, dispute.ID, listed[0].ID)

		e.setStatus(m.ID, types.MeetingStatusConfirmed, types.MeetingArchiveNotArchived)
		assert.ErrorIs(t, e.repo.DeleteRisk(e.ctx, e.tenant, m.ID, dispute.ID), types.ErrMeetingInvalidState)
		assert.ErrorIs(t, e.repo.UpdateRisk(e.ctx, listed[0]), types.ErrMeetingInvalidState)
	})
}

func TestMeetingTranscriptDigestAndLikeEscape(t *testing.T) {
	hash, n := meetingTranscriptDigest("")
	assert.Empty(t, hash)
	assert.Zero(t, n)

	hash, n = meetingTranscriptDigest("你好")
	assert.Len(t, hash, 64)
	assert.Equal(t, 2, n, "length counts characters, not bytes")
	again, _ := meetingTranscriptDigest("你好")
	assert.Equal(t, hash, again)
	other, _ := meetingTranscriptDigest("你好!")
	assert.NotEqual(t, hash, other)

	assert.Equal(t, `100\%`, escapeLike("100%"))
	assert.Equal(t, `a\_b`, escapeLike("a_b"))
	assert.Equal(t, `a\\b`, escapeLike(`a\b`))

	assert.Equal(t, "short", truncateMeetingError("short"))
	assert.Len(t, []rune(truncateMeetingError(strings.Repeat("字", 3000))), meetingErrorTextMaxRunes)
}
