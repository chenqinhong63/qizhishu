package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestOverviewSnapshotCountsWindowAnswers(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:overview-test?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Session{}, &types.Message{}, &types.KnowledgeBase{}, &types.Knowledge{}, &types.Chunk{}, &types.MeetingActionItem{},
	))
	require.NoError(t, db.Exec(`CREATE TABLE im_channel_sessions (
		id TEXT PRIMARY KEY, session_id TEXT, platform TEXT, user_id TEXT, im_channel_id TEXT
	)`).Error)

	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	require.NoError(t, db.Create(&types.KnowledgeBase{ID: "kb-1", Name: "手册", TenantID: 1}).Error)
	require.NoError(t, db.Create(&types.KnowledgeBase{ID: "kb-temp", Name: "临时", TenantID: 1, IsTemporary: true}).Error)
	require.NoError(t, db.Create(&types.Knowledge{ID: "doc-1", TenantID: 1, KnowledgeBaseID: "kb-1", Type: "file", Title: "制度", Source: "upload", ParseStatus: "completed", EnableStatus: "enabled"}).Error)
	require.NoError(t, db.Create(&types.Chunk{ID: "chunk-1", TenantID: 1, KnowledgeID: "doc-1", KnowledgeBaseID: "kb-1", Content: "正文"}).Error)

	web := &types.Session{TenantID: 1, UserID: "alice", Title: "网页"}
	feishu := &types.Session{TenantID: 1, UserID: "im-owner", Title: "飞书"}
	old := &types.Session{TenantID: 1, UserID: "alice", Title: "过期"}
	require.NoError(t, db.Create(web).Error)
	require.NoError(t, db.Create(feishu).Error)
	require.NoError(t, db.Create(old).Error)
	require.NoError(t, db.Exec(`INSERT INTO im_channel_sessions (id, session_id, platform, user_id, im_channel_id) VALUES ('m1', ?, 'feishu', 'ou-1', 'ch-1')`, feishu.ID).Error)

	require.NoError(t, db.Create(&types.Message{
		SessionID: web.ID, Role: "assistant", Content: "答", IsCompleted: true,
		KnowledgeReferences: types.References{{ID: "chunk-1"}}, CreatedAt: now.Add(-2 * time.Hour),
	}).Error)
	require.NoError(t, db.Create(&types.Message{
		SessionID: feishu.ID, Role: "assistant", Content: "兜底", IsCompleted: true, IsFallback: true,
		CreatedAt: now.Add(-time.Hour),
	}).Error)
	require.NoError(t, db.Create(&types.Message{
		SessionID: old.ID, Role: "assistant", Content: "旧", IsCompleted: true,
		CreatedAt: now.AddDate(0, 0, -40),
	}).Error)

	due := types.DateOnly{}
	require.NoError(t, due.UnmarshalJSON([]byte(`"2026-12-01"`)))
	require.NoError(t, db.Create(&types.MeetingActionItem{
		TenantID: 1, MeetingID: "meet-1", Title: "跟进",
		AssigneeUserID: "u1", AssigneeName: "张三", AssigneeStatus: "assigned",
		DueDate: &due, DueDateStatus: "set", Priority: types.MeetingLevelMedium,
		Status: types.MeetingActionOpen, Source: types.MeetingItemSourceAI,
	}).Error)

	snap, err := NewOverviewService(db).Snapshot(context.Background(), 1, 30, now)
	require.NoError(t, err)
	require.EqualValues(t, 1, snap.KnowledgeBases)
	require.EqualValues(t, 1, snap.Documents)
	require.EqualValues(t, 1, snap.Chunks)
	require.EqualValues(t, 2, snap.Questions)
	require.EqualValues(t, 2, snap.Sessions)
	require.EqualValues(t, 1, snap.FallbackAnswers)
	require.NotNil(t, snap.FallbackRate)
	require.InDelta(t, 0.5, *snap.FallbackRate, 0.001)
	require.EqualValues(t, 1, snap.CitedAnswers)
	require.EqualValues(t, 2, snap.ActiveUsers)
	require.EqualValues(t, 1, snap.OverdueActions)
	require.Len(t, snap.DailyQuestions, 30)

	sources := map[string]int64{}
	for _, share := range snap.SourceShares {
		sources[share.Source] = share.Sessions
	}
	require.EqualValues(t, 1, sources["web"])
	require.EqualValues(t, 1, sources["feishu"])
}
