package im

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestListChannelOperatingStatsSeparatesChannels(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:channel-stats?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Session{}, &types.Message{}))
	require.NoError(t, db.Exec(`CREATE TABLE im_channels (
		id TEXT PRIMARY KEY, tenant_id INTEGER, agent_id TEXT, platform TEXT, name TEXT,
		enabled INTEGER, mode TEXT, output_mode TEXT, locale TEXT, knowledge_base_id TEXT,
		bot_identity TEXT, session_mode TEXT, credentials TEXT, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE im_channel_sessions (
		id TEXT PRIMARY KEY, platform TEXT, user_id TEXT, chat_id TEXT, thread_id TEXT,
		session_id TEXT, tenant_id INTEGER, agent_id TEXT, im_channel_id TEXT, status TEXT,
		metadata TEXT, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
	)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE custom_agents (id TEXT, tenant_id INTEGER, name TEXT, deleted_at DATETIME)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO custom_agents (id, tenant_id, name) VALUES ('agent-1', 1, '助手')`).Error)

	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	for _, ch := range []struct{ id, platform, name string }{
		{"ch-1", "feishu", "飞书一"}, {"ch-2", "feishu", "飞书二"}, {"ch-idle", "wecom", "闲置"},
	} {
		require.NoError(t, db.Exec(`INSERT INTO im_channels (id, tenant_id, agent_id, platform, name, enabled, mode, credentials) VALUES (?, 1, 'agent-1', ?, ?, 1, 'websocket', '{}')`, ch.id, ch.platform, ch.name).Error)
	}

	session := &types.Session{TenantID: 1, UserID: "owner", Title: "一"}
	require.NoError(t, db.Create(session).Error)
	require.NoError(t, db.Exec(`INSERT INTO im_channel_sessions (id, platform, user_id, chat_id, session_id, tenant_id, agent_id, im_channel_id, status) VALUES ('map-1', 'feishu', 'ou-1', 'c1', ?, 1, 'agent-1', 'ch-1', 'active')`, session.ID).Error)
	require.NoError(t, db.Create(&types.Message{SessionID: session.ID, Role: "assistant", Content: "答", IsCompleted: true, IsFallback: true, CreatedAt: now.Add(-time.Hour)}).Error)

	stats, err := (&Service{db: db}).ListChannelOperatingStats(context.Background(), 1, now)
	require.NoError(t, err)
	byID := map[string]types.ChannelOperatingStats{}
	for _, row := range stats {
		byID[row.ChannelID] = row
	}
	require.True(t, byID["ch-1"].EverUsed)
	require.NotNil(t, byID["ch-1"].Sessions7d)
	require.EqualValues(t, 1, *byID["ch-1"].Sessions7d)
	require.NotNil(t, byID["ch-1"].FallbackRate)
	require.InDelta(t, 1, *byID["ch-1"].FallbackRate, 0.001)
	require.Equal(t, types.ChannelHealthNormal, byID["ch-1"].Health)
	require.False(t, byID["ch-2"].EverUsed)
	require.Nil(t, byID["ch-2"].Sessions7d)
	require.Equal(t, types.ChannelHealthIdle, byID["ch-2"].Health)
	require.False(t, byID["ch-idle"].EverUsed)
}
