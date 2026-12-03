package database

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/Tencent/WeKnora/internal/types"
)

// The meeting GORM models are hand-written next to hand-written SQL
// migrations, so nothing but a test keeps the two in step. These tests run the
// real migrations, then check the models against the real tables column by
// column and exercise a read/write round trip, on SQLite (always) and on
// PostgreSQL (when WEKNORA_MIGRATION_TEST_POSTGRES_DSN points at a disposable
// database, like the other PostgreSQL migration tests).

func TestMeetingModelsMatchSQLiteSchema(t *testing.T) {
	chdirAndRestore(t, sqliteRepoRoot(t))
	dbPath := filepath.Join(t.TempDir(), "meeting-model.db")
	require.NoError(t, RunMigrationsWithOptions("sqlite3://unused", MigrationOptions{SQLiteDBPath: dbPath}))

	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	assertMeetingModelsMatchTables(t, db)
	assertMeetingModelRoundTrip(t, db)
}

func TestMeetingModelsMatchPostgresSchema(t *testing.T) {
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to run PostgreSQL migration tests")
	}
	chdirAndRestore(t, sqliteRepoRoot(t))
	require.NoError(t, RunMigrationsWithOptions(dsn, MigrationOptions{}))

	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := gorm.Open(postgres.Open(dsn+sep+"TimeZone=UTC"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	assertMeetingModelsMatchTables(t, db)
	assertMeetingModelRoundTrip(t, db)
}

// assertMeetingModelsMatchTables fails when a model has a column the table
// lacks, or the table has a column no model maps (drift in either direction).
func assertMeetingModelsMatchTables(t *testing.T, db *gorm.DB) {
	t.Helper()
	for table, model := range map[string]any{
		"meetings":             &types.Meeting{},
		"meeting_action_items": &types.MeetingActionItem{},
		"meeting_risks":        &types.MeetingRisk{},
	} {
		parsed, err := schema.Parse(model, &sync.Map{}, db.Config.NamingStrategy)
		require.NoError(t, err, table)
		assert.Equal(t, table, parsed.Table)

		columnTypes, err := db.Migrator().ColumnTypes(table)
		require.NoError(t, err, table)
		var dbColumns []string
		for _, c := range columnTypes {
			dbColumns = append(dbColumns, c.Name())
		}
		modelColumns := append([]string(nil), parsed.DBNames...)
		sort.Strings(dbColumns)
		sort.Strings(modelColumns)
		assert.Equalf(t, dbColumns, modelColumns, "model and table %s must have the same columns", table)
	}
}

func assertMeetingModelRoundTrip(t *testing.T, db *gorm.DB) {
	t.Helper()
	const tenant, otherTenant = uint64(701), uint64(702)

	date := mustMeetingDate(t, "2026-12-03")
	generatedAt := time.Date(2026, 12, 3, 10, 5, 0, 0, time.UTC)
	m := &types.Meeting{
		TenantID:         tenant,
		Title:            "Q4 评审会",
		MeetingDate:      date,
		ProjectName:      "项目A",
		CustomerName:     "客户B",
		DepartmentName:   "研发部",
		Participants:     types.StringArray{"张三", "李四"},
		RawTranscript:    "张三：开始\n李四：接口周五前出完",
		TranscriptHash:   strings.Repeat("a", 64),
		TranscriptLength: 18,
		Summary:          "对齐排期",
		Discussions: types.MeetingDiscussions{{
			Topic: "排期", Points: []string{"周五前联调"},
			MeetingEvidence: types.MeetingEvidence{Quote: "周五前出完", LineStart: 2, LineEnd: 2},
		}},
		Conclusions:       types.MeetingConclusions{{ID: "c-1", Content: "周五联调", HasConflict: true, ConflictNote: "后改下周"}},
		Status:            types.MeetingStatusGenerated,
		GenerationVersion: 2,
		ModelID:           "builtin-deepseek-chat",
		GeneratedAt:       &generatedAt,
		RawAIOutput:       types.JSON(`{"summary":"对齐排期"}`),
		CreatedBy:         "user-1",
	}
	require.NoError(t, db.Create(m).Error)
	require.NotEmpty(t, m.ID, "BeforeCreate must assign the id")

	var got types.Meeting
	require.NoError(t, db.Where("tenant_id = ? AND id = ?", tenant, m.ID).First(&got).Error)
	assert.Equal(t, "Q4 评审会", got.Title)
	assert.Equal(t, "2026-12-03", got.MeetingDate.String())
	assert.Equal(t, types.StringArray{"张三", "李四"}, got.Participants)
	assert.Equal(t, m.Discussions, got.Discussions)
	assert.Equal(t, m.Conclusions, got.Conclusions)
	assert.Equal(t, types.MeetingStatusGenerated, got.Status)
	assert.Equal(t, types.MeetingArchiveNotArchived, got.ArchiveStatus, "archive status must default")
	assert.Equal(t, 2, got.GenerationVersion)
	require.NotNil(t, got.GeneratedAt)
	assert.WithinDuration(t, generatedAt, *got.GeneratedAt, time.Second)
	assert.Nil(t, got.GenerationStartedAt)
	assert.Nil(t, got.ConfirmedAt)
	assert.JSONEq(t, `{"summary":"对齐排期"}`, string(got.RawAIOutput))
	assert.Empty(t, got.ArchivedKBID)
	assert.Equal(t, "user-1", got.CreatedBy)
	assert.False(t, got.CreatedAt.IsZero())

	// A meeting without optional JSON must still satisfy the NOT NULL columns.
	bare := &types.Meeting{TenantID: tenant, Title: "草稿", MeetingDate: date}
	require.NoError(t, db.Create(bare).Error)
	var bareGot types.Meeting
	require.NoError(t, db.First(&bareGot, "id = ?", bare.ID).Error)
	assert.Equal(t, types.MeetingStatusDraft, bareGot.Status)
	assert.Empty(t, bareGot.Participants)
	assert.Empty(t, bareGot.Discussions)
	assert.Empty(t, bareGot.RawAIOutput)

	// Children: one item with a due date, one without (stored as NULL).
	due := mustMeetingDate(t, "2026-12-05")
	withDue := &types.MeetingActionItem{
		TenantID: tenant, MeetingID: m.ID, SortOrder: 1, Title: "出接口文档",
		AssigneeName: "李四", AssigneeStatus: types.MeetingAssigneeAssigned,
		DueDate: &due, DueDateRaw: "周五前", DueDateStatus: types.MeetingDueDateSpecified,
		Priority: types.MeetingLevelHigh, EvidenceQuote: "接口周五前出完", EvidenceLineStart: 2, EvidenceLineEnd: 2,
	}
	noDue := &types.MeetingActionItem{TenantID: tenant, MeetingID: m.ID, SortOrder: 2, Title: "确认 UI 规范"}
	require.NoError(t, db.Create(withDue).Error)
	require.NoError(t, db.Create(noDue).Error)

	var items []types.MeetingActionItem
	require.NoError(t, db.Where("tenant_id = ? AND meeting_id = ?", tenant, m.ID).Order("sort_order").Find(&items).Error)
	require.Len(t, items, 2)
	require.NotNil(t, items[0].DueDate)
	assert.Equal(t, "2026-12-05", items[0].DueDate.String())
	assert.Equal(t, types.MeetingDueDateSpecified, items[0].DueDateStatus)
	assert.Nil(t, items[1].DueDate, "an unspecified deadline must stay NULL")
	assert.Equal(t, types.MeetingAssigneeUnassigned, items[1].AssigneeStatus)
	assert.Equal(t, types.MeetingDueDateUnspecified, items[1].DueDateStatus)
	assert.Equal(t, types.MeetingLevelMedium, items[1].Priority)
	assert.Equal(t, types.MeetingActionOpen, items[1].Status)
	assert.Equal(t, types.MeetingItemSourceAI, items[1].Source)
	assert.False(t, items[1].IsEdited)

	risk := &types.MeetingRisk{
		TenantID: tenant, MeetingID: m.ID, SortOrder: 1, Kind: types.MeetingRiskKindDispute,
		Title: "上线时间分歧", Description: "周三还是周五", Impact: "各方立场不同", Mitigation: "下次会议确认",
	}
	require.NoError(t, db.Create(risk).Error)
	var riskGot types.MeetingRisk
	require.NoError(t, db.Where("tenant_id = ? AND id = ?", tenant, risk.ID).First(&riskGot).Error)
	assert.Equal(t, types.MeetingRiskKindDispute, riskGot.Kind)
	assert.Equal(t, types.MeetingLevelMedium, riskGot.Severity)
	assert.Equal(t, types.MeetingRiskOpen, riskGot.Status)

	// Date range filters must be inclusive on both ends, in either dialect.
	for _, d := range []string{"2026-11-30", "2026-12-01", "2026-12-15", "2026-12-31", "2027-01-01"} {
		require.NoError(t, db.Create(&types.Meeting{
			TenantID: otherTenant, Title: "范围-" + d, MeetingDate: mustMeetingDate(t, d),
		}).Error)
	}
	var inRange []types.Meeting
	require.NoError(t, db.Where("tenant_id = ? AND meeting_date >= ? AND meeting_date <= ?",
		otherTenant, mustMeetingDate(t, "2026-12-01"), mustMeetingDate(t, "2026-12-31")).
		Order("meeting_date").Find(&inRange).Error)
	require.Len(t, inRange, 3)
	assert.Equal(t, "2026-12-01", inRange[0].MeetingDate.String())
	assert.Equal(t, "2026-12-31", inRange[2].MeetingDate.String())

	// Tenant scoping: another tenant cannot see this tenant's rows.
	var foreign types.Meeting
	err := db.Where("tenant_id = ? AND id = ?", otherTenant, m.ID).First(&foreign).Error
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	// Soft delete hides the row from normal queries but keeps it in the table.
	require.NoError(t, db.Where("tenant_id = ?", tenant).Delete(&types.Meeting{}, "id = ?", bare.ID).Error)
	err = db.Where("tenant_id = ? AND id = ?", tenant, bare.ID).First(&types.Meeting{}).Error
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	var kept types.Meeting
	require.NoError(t, db.Unscoped().Where("id = ?", bare.ID).First(&kept).Error)
	assert.True(t, kept.DeletedAt.Valid)
}

func mustMeetingDate(t *testing.T, s string) types.DateOnly {
	t.Helper()
	d, err := types.ParseDateOnly(s)
	require.NoError(t, err)
	return d
}
