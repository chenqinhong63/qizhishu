package service

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestListSessionsFiltersOneIMChannel(t *testing.T) {
	svc, db := newTestSessionService(t)
	require.NoError(t, db.AutoMigrate(&testListSessionsIMChannelSession{}, &types.Message{}))

	first := &types.Session{TenantID: 1, Title: "渠道一"}
	second := &types.Session{TenantID: 1, Title: "渠道二"}
	require.NoError(t, db.Create(first).Error)
	require.NoError(t, db.Create(second).Error)
	require.NoError(t, db.Create(&testListSessionsIMChannelSession{SessionID: first.ID, Platform: "feishu", IMChannelID: "ch-1", UserID: "u1"}).Error)
	require.NoError(t, db.Create(&testListSessionsIMChannelSession{SessionID: second.ID, Platform: "feishu", IMChannelID: "ch-2", UserID: "u2"}).Error)
	require.NoError(t, db.Create(&types.Message{
		ID: "fb-1", SessionID: first.ID, Role: "assistant", Content: "兜底", IsCompleted: true, IsFallback: true, CreatedAt: time.Now(),
	}).Error)
	require.NoError(t, db.Create(&types.Message{
		ID: "ok-2", SessionID: second.ID, Role: "assistant", Content: "命中", IsCompleted: true, CreatedAt: time.Now(),
	}).Error)

	admin := context.WithValue(testSessionScopeContext(1, "alice"), types.TenantRoleContextKey, types.TenantRoleAdmin)
	result, err := svc.ListSessions(admin, &types.SessionListQuery{Source: "im:ch-1"})
	require.NoError(t, err)
	require.EqualValues(t, 1, result.Total)
	require.Equal(t, first.ID, result.Data.([]*types.SessionListItem)[0].ID)

	fallback, err := svc.ListSessions(admin, &types.SessionListQuery{Source: types.SessionSourceAll, HasFallback: true})
	require.NoError(t, err)
	require.EqualValues(t, 1, fallback.Total)
	require.Equal(t, first.ID, fallback.Data.([]*types.SessionListItem)[0].ID)

	viewer := testSessionScopeContext(1, "alice")
	_, err = svc.ListSessions(viewer, &types.SessionListQuery{Source: "im:ch-1"})
	var appErr *apperrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, apperrors.ErrForbidden, appErr.Code)
}
