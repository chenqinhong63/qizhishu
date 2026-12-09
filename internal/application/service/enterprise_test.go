package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// fakeEnterpriseAudit captures audit entries in memory so the denied-access
// helper can be tested without a database.
type fakeEnterpriseAudit struct {
	interfaces.AuditLogService
	entries []*types.AuditLog
}

func (f *fakeEnterpriseAudit) Log(_ context.Context, entry *types.AuditLog) error {
	f.entries = append(f.entries, entry)
	return nil
}

func (f *fakeEnterpriseAudit) LogDenied(
	_ context.Context, _ *gin.Context, _ uint64, _, _ string, _ types.TenantRole,
) error {
	return nil
}

func (f *fakeEnterpriseAudit) List(
	_ context.Context, _ uint64, _ *interfaces.AuditLogQuery,
) ([]*types.AuditLog, error) {
	return nil, nil
}

func (f *fakeEnterpriseAudit) Purge(_ context.Context, _ int) (int64, error) {
	return 0, nil
}

// deniedEntries returns the rbac.access_denied entries captured by the
// fake audit, ignoring the success rows the service writes for creates
// and updates.
func deniedEntries(t *testing.T, audit *fakeEnterpriseAudit) []*types.AuditLog {
	t.Helper()
	var out []*types.AuditLog
	for _, e := range audit.entries {
		if e.Action == types.AuditActionAccessDenied {
			out = append(out, e)
		}
	}
	return out
}

func enterpriseCtx(tenantID uint64, user string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID,
		UserID:   user,
		Role:     role,
	})
}

func requireUnauthorized(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	var appErr *apperrors.AppError
	require.True(t, errors.As(err, &appErr), "error should be an *AppError, got %T", err)
	require.Equal(t, 401, appErr.HTTPCode)
}

func TestEnterpriseIdentityReturnsTenantAndUser(t *testing.T) {
	tenantID, userID, err := enterpriseIdentity(
		enterpriseCtx(10000, "seller-1", types.TenantRoleContributor),
	)
	require.NoError(t, err)
	require.Equal(t, uint64(10000), tenantID)
	require.Equal(t, "seller-1", userID)
}

func TestEnterpriseIdentityRejectsZeroTenant(t *testing.T) {
	_, _, err := enterpriseIdentity(
		enterpriseCtx(0, "seller-1", types.TenantRoleContributor),
	)
	requireUnauthorized(t, err)
}

func TestEnterpriseIdentityRejectsEmptyUser(t *testing.T) {
	_, _, err := enterpriseIdentity(
		enterpriseCtx(10000, "", types.TenantRoleContributor),
	)
	requireUnauthorized(t, err)
}

func TestEnterpriseIdentityRejectsMissingCaller(t *testing.T) {
	_, _, err := enterpriseIdentity(context.Background())
	requireUnauthorized(t, err)
}

func TestLogEnterpriseDeniedWritesFullEntry(t *testing.T) {
	audit := &fakeEnterpriseAudit{}
	ctx := enterpriseCtx(10000, "seller-1", types.TenantRoleAdmin)
	err := logEnterpriseDenied(ctx, audit, "customer", "cust-1", "/api/v1/customers/cust-1", "PUT")
	require.NoError(t, err)
	require.Len(t, audit.entries, 1)
	entry := audit.entries[0]
	require.Equal(t, uint64(10000), entry.TenantID)
	require.Equal(t, "seller-1", entry.ActorUserID)
	require.Equal(t, "admin", entry.ActorRole)
	require.Equal(t, types.AuditActionAccessDenied, entry.Action)
	require.Equal(t, types.AuditOutcomeDenied, entry.Outcome)
	require.Equal(t, "customer", entry.TargetType)
	require.Equal(t, "cust-1", entry.TargetID)
	require.Equal(t, "/api/v1/customers/cust-1", entry.RequestPath)
	require.Equal(t, "PUT", entry.RequestMethod)
}

func TestLogEnterpriseDeniedNilAuditIsNoop(t *testing.T) {
	ctx := enterpriseCtx(10000, "seller-1", types.TenantRoleAdmin)
	err := logEnterpriseDenied(ctx, nil, "customer", "cust-1", "/api/v1/customers/cust-1", "PUT")
	require.NoError(t, err)
}

func TestLogEnterpriseDeniedWithoutTenantWritesNothing(t *testing.T) {
	audit := &fakeEnterpriseAudit{}
	err := logEnterpriseDenied(context.Background(), audit, "customer", "cust-1", "/api/v1/customers/cust-1", "PUT")
	require.NoError(t, err)
	require.Empty(t, audit.entries)
}
