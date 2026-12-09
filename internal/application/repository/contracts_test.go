package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// The contract repository tests run against the real repository and a real
// database (SQLite always, PostgreSQL when the DSN env var is set), using
// the meeting test harness. The contracts table comes from migration
// 000141 (PostgreSQL only; there is no SQLite mirror for the enterprise
// MVP), so the test creates it with AutoMigrate instead of relying on the
// migration runner: this test proves the repository SQL, not the
// migration file itself.
type contractTestEnv struct {
	t      *testing.T
	repo   interfaces.ContractRepository
	tenant uint64
	other  uint64
	ctx    context.Context
}

func onContractDBs(t *testing.T, fn func(env *contractTestEnv)) {
	t.Helper()
	onMeetingDBs(t, func(env *meetingTestEnv) {
		require.NoError(t, env.db.AutoMigrate(&types.Contract{}))
		fn(&contractTestEnv{
			t:      t,
			repo:   NewContractRepository(env.db),
			tenant: env.tenant,
			other:  env.other,
			ctx:    env.ctx,
		})
	})
}

func (e *contractTestEnv) create(name, ownerID string) *types.Contract {
	e.t.Helper()
	end, err := types.ParseDateOnly("2027-06-30")
	require.NoError(e.t, err)
	c := &types.Contract{
		ID: uuid.NewString(), TenantID: e.tenant, Name: name,
		Counterparty: "Acme", EndDate: end, OwnerID: ownerID,
		Status: types.ContractStatusActive,
	}
	require.NoError(e.t, e.repo.CreateContract(e.ctx, c))
	return c
}

func TestContractRepositoryIsolatesTenants(t *testing.T) {
	onContractDBs(t, func(env *contractTestEnv) {
		created := env.create("A", "user-1")
		got, err := env.repo.GetContract(env.ctx, env.tenant, created.ID)
		require.NoError(t, err)
		require.Equal(t, created.ID, got.ID)
		_, err = env.repo.GetContract(env.ctx, env.other, created.ID)
		require.ErrorIs(t, err, types.ErrContractNotFound)
	})
}

func TestContractRepositoryListFiltersByOwner(t *testing.T) {
	onContractDBs(t, func(env *contractTestEnv) {
		env.create("A", "user-1")
		env.create("B", "user-2")
		items, total, err := env.repo.ListContracts(env.ctx, env.tenant, &types.ContractListFilter{OwnerID: "user-1"})
		require.NoError(t, err)
		require.Equal(t, int64(1), total)
		require.Len(t, items, 1)
		require.Equal(t, "A", items[0].Name)
		// No owner filter lists the whole tenant.
		_, total, err = env.repo.ListContracts(env.ctx, env.tenant, &types.ContractListFilter{})
		require.NoError(t, err)
		require.Equal(t, int64(2), total)
	})
}
