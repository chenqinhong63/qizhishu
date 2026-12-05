package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestUsageMeterPricesOnlyConfiguredModels(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:usage-meter?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.ModelUsageEvent{}, &types.UsagePrice{}))
	require.NoError(t, db.Exec(`CREATE TABLE sessions (id TEXT PRIMARY KEY, tenant_id INTEGER, deleted_at DATETIME, kind TEXT, description TEXT)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE messages (id TEXT PRIMARY KEY, session_id TEXT, role TEXT, is_completed BOOLEAN, deleted_at DATETIME, created_at DATETIME, usage TEXT)`).Error)

	svc := NewUsageMeterService(db)
	now := time.Now()
	require.NoError(t, db.Create(&types.ModelUsageEvent{
		ID: "e1", TenantID: 7, Model: "chat-a", Kind: "chat",
		PromptTokens: 1_000_000, CompletionTokens: 500_000, TotalTokens: 1_500_000, CreatedAt: now,
	}).Error)
	require.NoError(t, db.Create(&types.ModelUsageEvent{
		ID: "e2", TenantID: 7, Model: "embed-b", Kind: "embedding",
		PromptTokens: 2000, TotalTokens: 2000, Estimated: true, CreatedAt: now,
	}).Error)
	_, err = svc.SavePrice(context.Background(), 7, "chat-a", 2, 4)
	require.NoError(t, err)

	snap, err := svc.Snapshot(context.Background(), 7, 7, now)
	require.NoError(t, err)
	require.Equal(t, int64(2), snap.Calls)
	require.Equal(t, int64(1_502_000), snap.TotalTokens)
	require.NotNil(t, snap.PricedCost)
	require.InDelta(t, 4.0, *snap.PricedCost, 0.0001)
	require.Equal(t, int64(2000), snap.UnpricedTokens)
}

func TestUsageMeterSkipsCallsWithoutTenant(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:usage-skip?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.ModelUsageEvent{}))
	svc := NewUsageMeterService(db)
	svc.Record(context.Background(), api.UsageRecord{
		Model: "chat-a", Kind: "chat", Usage: types.TokenUsage{PromptTokens: 3, TotalTokens: 3},
	})
	var count int64
	require.NoError(t, db.Model(&types.ModelUsageEvent{}).Count(&count).Error)
	require.Equal(t, int64(0), count)
}
