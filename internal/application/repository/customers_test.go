package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// The customer repository tests run against the real repository and a real
// database (SQLite always, PostgreSQL when the DSN env var is set), using
// the meeting test harness. The customers table comes from migration
// 000141 (PostgreSQL only; there is no SQLite mirror for the enterprise
// MVP), so the test creates it with AutoMigrate instead of relying on the
// migration runner: this test proves the repository SQL, not the
// migration file itself.
type customerTestEnv struct {
	t      *testing.T
	repo   interfaces.CustomerRepository
	tenant uint64
	other  uint64
	ctx    context.Context
}

func onCustomerDBs(t *testing.T, fn func(env *customerTestEnv)) {
	t.Helper()
	onMeetingDBs(t, func(env *meetingTestEnv) {
		require.NoError(t, env.db.AutoMigrate(&types.Customer{}))
		fn(&customerTestEnv{
			t:      t,
			repo:   NewCustomerRepository(env.db),
			tenant: env.tenant,
			other:  env.other,
			ctx:    env.ctx,
		})
	})
}

func (e *customerTestEnv) create(name, stage string) *types.Customer {
	e.t.Helper()
	now := time.Now().UTC()
	c := &types.Customer{
		ID: uuid.NewString(), TenantID: e.tenant, Name: name,
		Stage: types.CustomerStage(stage), ValueLevel: types.CustomerValueMedium,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(e.t, e.repo.CreateCustomer(e.ctx, c))
	return c
}

func (e *customerTestEnv) createOwned(name, stage, ownerID string) *types.Customer {
	e.t.Helper()
	now := time.Now().UTC()
	c := &types.Customer{
		ID: uuid.NewString(), TenantID: e.tenant, Name: name, OwnerID: ownerID,
		Stage: types.CustomerStage(stage), ValueLevel: types.CustomerValueMedium,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(e.t, e.repo.CreateCustomer(e.ctx, c))
	return c
}

func TestCustomerRepositoryListFiltersByOwner(t *testing.T) {
	onCustomerDBs(t, func(env *customerTestEnv) {
		env.createOwned("A", "lead", "seller-a")
		env.createOwned("B", "lead", "seller-b")
		items, total, err := env.repo.ListCustomers(env.ctx, env.tenant, &types.CustomerListFilter{OwnerID: "seller-a"})
		require.NoError(t, err)
		require.Equal(t, int64(1), total)
		require.Len(t, items, 1)
		require.Equal(t, "A", items[0].Name)
		// No owner filter lists the whole tenant.
		_, total, err = env.repo.ListCustomers(env.ctx, env.tenant, &types.CustomerListFilter{})
		require.NoError(t, err)
		require.Equal(t, int64(2), total)
	})
}

func TestCustomerRepositoryIsolatesTenants(t *testing.T) {
	onCustomerDBs(t, func(env *customerTestEnv) {
		created := env.create("A", "lead")
		got, err := env.repo.GetCustomer(env.ctx, env.tenant, created.ID)
		require.NoError(t, err)
		require.Equal(t, created.ID, got.ID)
		_, err = env.repo.GetCustomer(env.ctx, env.other, created.ID)
		require.ErrorIs(t, err, types.ErrCustomerNotFound)
		_, err = env.repo.GetCustomer(env.ctx, env.tenant, uuid.NewString())
		require.ErrorIs(t, err, types.ErrCustomerNotFound)
	})
}

func TestCustomerRepositoryListFiltersAndPages(t *testing.T) {
	onCustomerDBs(t, func(env *customerTestEnv) {
		env.create("Alpha", "lead")
		env.create("Beta", "won")
		env.create("Gamma", "lead")
		items, total, err := env.repo.ListCustomers(env.ctx, env.tenant, &types.CustomerListFilter{Stage: types.CustomerStageLead})
		require.NoError(t, err)
		require.Equal(t, int64(2), total)
		require.Len(t, items, 2)
		// The other tenant's rows never appear, whatever the filter.
		other := &types.Customer{
			ID: uuid.NewString(), TenantID: env.other, Name: "Other",
			Stage: types.CustomerStageLead, ValueLevel: types.CustomerValueMedium,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.NoError(t, env.repo.CreateCustomer(env.ctx, other))
		items, total, err = env.repo.ListCustomers(env.ctx, env.tenant, &types.CustomerListFilter{Stage: types.CustomerStageLead})
		require.NoError(t, err)
		require.Equal(t, int64(2), total)
		// Paging: page 2 of size 2 over 2 lead rows is empty, total stays 2.
		items, total, err = env.repo.ListCustomers(env.ctx, env.tenant, &types.CustomerListFilter{Stage: types.CustomerStageLead, Page: 2, PageSize: 2})
		require.NoError(t, err)
		require.Equal(t, int64(2), total)
		require.Empty(t, items)
	})
}

func TestCustomerRepositoryUpdateAndDeleteAreTenantScoped(t *testing.T) {
	onCustomerDBs(t, func(env *customerTestEnv) {
		created := env.create("A", "lead")
		created.Stage = types.CustomerStageQuoted
		require.NoError(t, env.repo.UpdateCustomer(env.ctx, created))
		got, err := env.repo.GetCustomer(env.ctx, env.tenant, created.ID)
		require.NoError(t, err)
		require.Equal(t, types.CustomerStageQuoted, got.Stage)
		// Cross-tenant update / delete behave like "not found".
		foreign := *created
		foreign.TenantID = env.other
		foreign.Stage = types.CustomerStageWon
		require.ErrorIs(t, env.repo.UpdateCustomer(env.ctx, &foreign), types.ErrCustomerNotFound)
		require.ErrorIs(t, env.repo.DeleteCustomer(env.ctx, env.other, created.ID), types.ErrCustomerNotFound)
		require.NoError(t, env.repo.DeleteCustomer(env.ctx, env.tenant, created.ID))
		_, err = env.repo.GetCustomer(env.ctx, env.tenant, created.ID)
		require.ErrorIs(t, err, types.ErrCustomerNotFound)
	})
}
