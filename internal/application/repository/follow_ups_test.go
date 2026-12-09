package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// The follow-up repository tests run against the real repository and a
// real database (SQLite always, PostgreSQL when the DSN env var is set),
// using the meeting test harness. The follow_ups table comes from
// migration 000141 (PostgreSQL only; there is no SQLite mirror for the
// enterprise MVP), so the test creates it with AutoMigrate instead of
// relying on the migration runner: this test proves the repository SQL,
// not the migration file itself.
type followUpTestEnv struct {
	t      *testing.T
	db     *gorm.DB
	repo   interfaces.FollowUpRepository
	tenant uint64
	other  uint64
	ctx    context.Context
}

func onFollowUpDBs(t *testing.T, fn func(env *followUpTestEnv)) {
	t.Helper()
	onMeetingDBs(t, func(env *meetingTestEnv) {
		require.NoError(t, env.db.AutoMigrate(&types.Customer{}, &types.FollowUp{}))
		fn(&followUpTestEnv{
			t:      t,
			db:     env.db,
			repo:   NewFollowUpRepository(env.db),
			tenant: env.tenant,
			other:  env.other,
			ctx:    env.ctx,
		})
	})
}

func (e *followUpTestEnv) createCustomer(id string, tenant uint64) *types.Customer {
	e.t.Helper()
	now := time.Now().UTC()
	c := &types.Customer{
		ID: id, TenantID: tenant, Name: "A",
		Stage: types.CustomerStageLead, ValueLevel: types.CustomerValueMedium,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(e.t, NewCustomerRepository(e.db).CreateCustomer(e.ctx, c))
	return c
}

func (e *followUpTestEnv) create(customerID, result string) *types.FollowUp {
	e.t.Helper()
	now := time.Now().UTC()
	next := now.Add(3 * 24 * time.Hour)
	f := &types.FollowUp{
		ID: uuid.NewString(), TenantID: e.tenant, CustomerID: customerID,
		AuthorID: "seller-a", Result: result, NextFollowAt: &next,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(e.t, e.repo.CreateFollowUp(e.ctx, f))
	return f
}

func TestFollowUpRepositoryParentCustomerOwnerID(t *testing.T) {
	onFollowUpDBs(t, func(env *followUpTestEnv) {
		now := time.Now().UTC()
		cust := &types.Customer{
			ID: uuid.NewString(), TenantID: env.tenant, Name: "A", OwnerID: "seller-a",
			Stage: types.CustomerStageLead, ValueLevel: types.CustomerValueMedium,
			CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, NewCustomerRepository(env.db).CreateCustomer(env.ctx, cust))
		ownerID, err := env.repo.GetParentCustomerOwnerID(env.ctx, env.tenant, cust.ID)
		require.NoError(t, err)
		require.Equal(t, "seller-a", ownerID)
		// A customer of another tenant behaves like a missing row.
		_, err = env.repo.GetParentCustomerOwnerID(env.ctx, env.other, cust.ID)
		require.ErrorIs(t, err, types.ErrCustomerNotFound)
		// A customer id that does not exist at all is the same 404.
		_, err = env.repo.GetParentCustomerOwnerID(env.ctx, env.tenant, uuid.NewString())
		require.ErrorIs(t, err, types.ErrCustomerNotFound)
	})
}

func TestFollowUpRepositoryCreateStampsCustomer(t *testing.T) {
	onFollowUpDBs(t, func(env *followUpTestEnv) {
		cust := env.createCustomer(uuid.NewString(), env.tenant)
		next := time.Now().UTC().Add(3 * 24 * time.Hour).Truncate(time.Second)
		f := &types.FollowUp{
			ID: uuid.NewString(), TenantID: env.tenant, CustomerID: cust.ID,
			AuthorID: "seller-a", Result: "电话聊过", NextFollowAt: &next,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.NoError(t, env.repo.CreateFollowUp(env.ctx, f))
		got, err := NewCustomerRepository(env.db).GetCustomer(env.ctx, env.tenant, cust.ID)
		require.NoError(t, err)
		require.NotNil(t, got.LastFollowedAt, "last_followed_at must be stamped by the follow-up write")
		require.NotNil(t, got.NextFollowAt)
		require.True(t, got.NextFollowAt.Equal(next), "next_follow_at must follow the follow-up's next date")
	})
}

func TestFollowUpRepositoryCreateMissingCustomerIs404(t *testing.T) {
	onFollowUpDBs(t, func(env *followUpTestEnv) {
		next := time.Now().UTC().Add(24 * time.Hour)
		f := &types.FollowUp{
			ID: uuid.NewString(), TenantID: env.tenant, CustomerID: uuid.NewString(),
			AuthorID: "seller-a", Result: "hi", NextFollowAt: &next,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.ErrorIs(t, env.repo.CreateFollowUp(env.ctx, f), types.ErrCustomerNotFound)
		// A customer of another tenant behaves like a missing row.
		cust := env.createCustomer(uuid.NewString(), env.tenant)
		foreign := &types.FollowUp{
			ID: uuid.NewString(), TenantID: env.other, CustomerID: cust.ID,
			AuthorID: "seller-b", Result: "hi", NextFollowAt: &next,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		require.ErrorIs(t, env.repo.CreateFollowUp(env.ctx, foreign), types.ErrCustomerNotFound)
	})
}

func TestFollowUpRepositoryIsolatesTenantsAndCustomers(t *testing.T) {
	onFollowUpDBs(t, func(env *followUpTestEnv) {
		custA := env.createCustomer(uuid.NewString(), env.tenant)
		custB := env.createCustomer(uuid.NewString(), env.tenant)
		env.create(custA.ID, "first")
		env.create(custB.ID, "second")
		items, total, err := env.repo.ListFollowUps(env.ctx, env.tenant, custA.ID, &types.FollowUpListFilter{})
		require.NoError(t, err)
		require.Equal(t, int64(1), total)
		require.Equal(t, "first", items[0].Result)
		// Another tenant sees nothing under the same customer id.
		items, total, err = env.repo.ListFollowUps(env.ctx, env.other, custA.ID, &types.FollowUpListFilter{})
		require.NoError(t, err)
		require.Equal(t, int64(0), total)
		require.Empty(t, items)
		// A follow-up under another customer is a 404, not a leak.
		created := env.create(custA.ID, "third")
		_, err = env.repo.GetFollowUp(env.ctx, env.tenant, custB.ID, created.ID)
		require.ErrorIs(t, err, types.ErrFollowUpNotFound)
	})
}

func TestFollowUpRepositoryUpdateAndDeleteAreTenantScoped(t *testing.T) {
	onFollowUpDBs(t, func(env *followUpTestEnv) {
		cust := env.createCustomer(uuid.NewString(), env.tenant)
		created := env.create(cust.ID, "call")
		created.Result = "call again"
		require.NoError(t, env.repo.UpdateFollowUp(env.ctx, created))
		got, err := env.repo.GetFollowUp(env.ctx, env.tenant, cust.ID, created.ID)
		require.NoError(t, err)
		require.Equal(t, "call again", got.Result)
		// Cross-tenant update / delete behave like "not found".
		foreign := *created
		foreign.TenantID = env.other
		foreign.Result = "forged"
		require.ErrorIs(t, env.repo.UpdateFollowUp(env.ctx, &foreign), types.ErrFollowUpNotFound)
		require.ErrorIs(t, env.repo.DeleteFollowUp(env.ctx, env.other, cust.ID, created.ID), types.ErrFollowUpNotFound)
		require.NoError(t, env.repo.DeleteFollowUp(env.ctx, env.tenant, cust.ID, created.ID))
		_, err = env.repo.GetFollowUp(env.ctx, env.tenant, cust.ID, created.ID)
		require.ErrorIs(t, err, types.ErrFollowUpNotFound)
	})
}
