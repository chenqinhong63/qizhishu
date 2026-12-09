package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// fakeFollowUpRepo is an in-memory FollowUpRepository for the service
// seam: it enforces the same tenant/customer isolation the real
// repository must enforce (a row of another tenant behaves like a missing
// row), and it keeps a registry of parent customers so the create path
// can verify the customer exists and stamp its follow-up timestamps,
// exactly like the production transaction does.
type fakeFollowUpRepo struct {
	mu        sync.Mutex
	rows      map[string]*types.FollowUp
	customers map[string]*types.Customer
	seq       int
}

func newFakeFollowUpRepo() *fakeFollowUpRepo {
	return &fakeFollowUpRepo{
		rows:      map[string]*types.FollowUp{},
		customers: map[string]*types.Customer{},
	}
}

func (f *fakeFollowUpRepo) key(tenantID uint64, customerID, id string) string {
	return strings.Join([]string{itoaU64(tenantID), customerID, id}, "/")
}

func (f *fakeFollowUpRepo) customerKey(tenantID uint64, customerID string) string {
	return strings.Join([]string{itoaU64(tenantID), customerID}, "/")
}

// addCustomer registers a parent customer the fake treats as existing.
func (f *fakeFollowUpRepo) addCustomer(c *types.Customer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *c
	f.customers[f.customerKey(c.TenantID, c.ID)] = &cp
}

// customer returns a copy of the registered parent customer, or nil.
func (f *fakeFollowUpRepo) customer(tenantID uint64, customerID string) *types.Customer {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.customers[f.customerKey(tenantID, customerID)]
	if !ok {
		return nil
	}
	cp := *c
	return &cp
}

func (f *fakeFollowUpRepo) CreateFollowUp(_ context.Context, fu *types.FollowUp) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if fu == nil || fu.TenantID == 0 {
		return types.ErrFollowUpInvalidInput
	}
	cust, ok := f.customers[f.customerKey(fu.TenantID, fu.CustomerID)]
	if !ok {
		return types.ErrCustomerNotFound
	}
	if fu.ID == "" {
		f.seq++
		fu.ID = "fu-" + itoa(f.seq)
	}
	cp := *fu
	f.rows[f.key(fu.TenantID, fu.CustomerID, fu.ID)] = &cp
	// Stamp the parent customer, like the production transaction.
	stamped := *cust
	stamped.LastFollowedAt = &cp.CreatedAt
	if cp.NextFollowAt != nil {
		stamped.NextFollowAt = cp.NextFollowAt
	}
	f.customers[f.customerKey(fu.TenantID, fu.CustomerID)] = &stamped
	return nil
}

func (f *fakeFollowUpRepo) GetFollowUp(_ context.Context, tenantID uint64, customerID, id string) (*types.FollowUp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fu, ok := f.rows[f.key(tenantID, customerID, id)]
	if !ok {
		return nil, types.ErrFollowUpNotFound
	}
	cp := *fu
	return &cp, nil
}

func (f *fakeFollowUpRepo) ListFollowUps(_ context.Context, tenantID uint64, customerID string, filter *types.FollowUpListFilter) ([]*types.FollowUpListItem, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if filter == nil {
		filter = &types.FollowUpListFilter{}
	}
	var all []*types.FollowUpListItem
	for _, fu := range f.rows {
		if fu.TenantID != tenantID || fu.CustomerID != customerID {
			continue
		}
		if filter.AuthorID != "" && fu.AuthorID != filter.AuthorID {
			continue
		}
		all = append(all, &types.FollowUpListItem{
			ID: fu.ID, CustomerID: fu.CustomerID, AuthorID: fu.AuthorID,
			Result: fu.Result, NextFollowAt: fu.NextFollowAt, Note: fu.Note,
			CreatedAt: fu.CreatedAt, UpdatedAt: fu.UpdatedAt,
		})
	}
	total := int64(len(all))
	start := filter.Offset()
	if start >= len(all) {
		return []*types.FollowUpListItem{}, total, nil
	}
	end := start + filter.Limit()
	if end > len(all) {
		end = len(all)
	}
	return all[start:end], total, nil
}

func (f *fakeFollowUpRepo) UpdateFollowUp(_ context.Context, fu *types.FollowUp) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if fu == nil || fu.TenantID == 0 {
		return types.ErrFollowUpInvalidInput
	}
	k := f.key(fu.TenantID, fu.CustomerID, fu.ID)
	if _, ok := f.rows[k]; !ok {
		return types.ErrFollowUpNotFound
	}
	cp := *fu
	f.rows[k] = &cp
	return nil
}

func (f *fakeFollowUpRepo) DeleteFollowUp(_ context.Context, tenantID uint64, customerID, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := f.key(tenantID, customerID, id)
	if _, ok := f.rows[k]; !ok {
		return types.ErrFollowUpNotFound
	}
	delete(f.rows, k)
	return nil
}

var _ interfaces.FollowUpRepository = (*fakeFollowUpRepo)(nil)

func followUpTestSetup() (*fakeFollowUpRepo, *types.Customer) {
	repo := newFakeFollowUpRepo()
	cust := &types.Customer{
		ID: "cust-1", TenantID: 10000, Name: "A",
		Stage: types.CustomerStageLead, ValueLevel: types.CustomerValueMedium,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	repo.addCustomer(cust)
	return repo, cust
}

func TestFollowUpServiceCreateStampsCustomerLastFollowed(t *testing.T) {
	repo, cust := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	ctx := customerTestCtx(10000, "seller-a")
	next := time.Now().UTC().Add(3 * 24 * time.Hour)
	created, err := svc.CreateFollowUp(ctx, cust.ID, &types.CreateFollowUpRequest{
		Result: "电话聊过，客户要报价", NextFollowAt: &next, Note: "下周三前发报价",
	})
	require.NoError(t, err)
	require.Equal(t, "seller-a", created.AuthorID, "author defaults to the caller")
	require.Equal(t, cust.ID, created.CustomerID)
	require.Equal(t, "电话聊过，客户要报价", created.Result)
	// The parent customer must carry the stamp after the write.
	stamped := repo.customer(10000, cust.ID)
	require.NotNil(t, stamped)
	require.NotNil(t, stamped.LastFollowedAt, "last_followed_at must be stamped by the follow-up write")
	require.NotNil(t, stamped.NextFollowAt)
	require.True(t, stamped.NextFollowAt.Equal(next), "next_follow_at must follow the follow-up's next date")
}

func TestFollowUpServiceCreateRejectsDateOnlyAndResultOnly(t *testing.T) {
	repo, cust := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	next := time.Now().UTC().Add(24 * time.Hour)
	_, err := svc.CreateFollowUp(customerTestCtx(10000, "seller-a"), cust.ID,
		&types.CreateFollowUpRequest{NextFollowAt: &next})
	require.ErrorIs(t, err, types.ErrFollowUpInvalidInput, "a date without a result must be rejected")
	require.Contains(t, err.Error(), "result", "the error must name the missing field")
	_, err = svc.CreateFollowUp(customerTestCtx(10000, "seller-a"), cust.ID,
		&types.CreateFollowUpRequest{Result: "call"})
	require.ErrorIs(t, err, types.ErrFollowUpInvalidInput, "a result without a next date must be rejected")
	require.Contains(t, err.Error(), "next_follow_at", "the error must name the missing field")
}

func TestFollowUpServiceCreateRejectsEmptyContact(t *testing.T) {
	repo, cust := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	_, err := svc.CreateFollowUp(customerTestCtx(10000, "seller-a"), cust.ID,
		&types.CreateFollowUpRequest{Result: "   ", Note: "nothing else"})
	require.ErrorIs(t, err, types.ErrFollowUpInvalidInput, "neither result nor next date must be rejected")
	require.Contains(t, err.Error(), "result")
	require.Contains(t, err.Error(), "next_follow_at")
}

func TestFollowUpServiceCreateMissingCustomerIs404(t *testing.T) {
	repo, _ := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	next := time.Now().UTC().Add(24 * time.Hour)
	// A customer id that was never registered.
	_, err := svc.CreateFollowUp(customerTestCtx(10000, "seller-a"), "cust-missing",
		&types.CreateFollowUpRequest{Result: "hi", NextFollowAt: &next})
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	// A customer of another tenant behaves like a missing row.
	_, err = svc.CreateFollowUp(customerTestCtx(10001, "seller-b"), "cust-1",
		&types.CreateFollowUpRequest{Result: "hi", NextFollowAt: &next})
	require.ErrorIs(t, err, types.ErrCustomerNotFound, "cross-tenant customer must look missing, never leak")
}

func TestFollowUpServiceRequiresTenant(t *testing.T) {
	repo, cust := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	_, err := svc.CreateFollowUp(context.Background(), cust.ID, &types.CreateFollowUpRequest{Result: "hi"})
	require.Error(t, err, "no tenant in ctx must be 401, not a silent create")
	_, err = svc.ListFollowUps(context.Background(), cust.ID, &types.FollowUpListFilter{})
	require.Error(t, err)
	_, err = svc.GetFollowUp(context.Background(), cust.ID, "x")
	require.Error(t, err)
}

func TestFollowUpServiceListIsTenantAndCustomerScoped(t *testing.T) {
	repo, cust := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	ctxA := customerTestCtx(10000, "seller-a")
	other := &types.Customer{
		ID: "cust-2", TenantID: 10000, Name: "B",
		Stage: types.CustomerStageLead, ValueLevel: types.CustomerValueMedium,
	}
	repo.addCustomer(other)
	next := time.Now().UTC().Add(24 * time.Hour)
	_, err := svc.CreateFollowUp(ctxA, cust.ID, &types.CreateFollowUpRequest{Result: "first", NextFollowAt: &next})
	require.NoError(t, err)
	_, err = svc.CreateFollowUp(ctxA, other.ID, &types.CreateFollowUpRequest{Result: "second", NextFollowAt: &next})
	require.NoError(t, err)
	res, err := svc.ListFollowUps(ctxA, cust.ID, &types.FollowUpListFilter{})
	require.NoError(t, err)
	require.Equal(t, int64(1), res.Total)
	require.Equal(t, "first", res.Items[0].Result)
	// Another tenant sees nothing under the same customer id.
	res, err = svc.ListFollowUps(customerTestCtx(10001, "seller-b"), cust.ID, &types.FollowUpListFilter{})
	require.NoError(t, err)
	require.Equal(t, int64(0), res.Total)
}

func TestFollowUpServiceUpdateAndDeleteAreTenantScoped(t *testing.T) {
	repo, cust := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	ctxA := customerTestCtx(10000, "seller-a")
	next := time.Now().UTC().Add(24 * time.Hour)
	created, err := svc.CreateFollowUp(ctxA, cust.ID, &types.CreateFollowUpRequest{Result: "call", NextFollowAt: &next})
	require.NoError(t, err)
	result := "call again, sent quote"
	updated, err := svc.UpdateFollowUp(ctxA, cust.ID, created.ID, &types.UpdateFollowUpRequest{Result: &result})
	require.NoError(t, err)
	require.Equal(t, "call again, sent quote", updated.Result)
	_, err = svc.UpdateFollowUp(customerTestCtx(10001, "seller-b"), cust.ID, created.ID, &types.UpdateFollowUpRequest{Result: &result})
	require.ErrorIs(t, err, types.ErrFollowUpNotFound)
	err = svc.DeleteFollowUp(customerTestCtx(10001, "seller-b"), cust.ID, created.ID)
	require.ErrorIs(t, err, types.ErrFollowUpNotFound)
	require.NoError(t, svc.DeleteFollowUp(ctxA, cust.ID, created.ID))
	_, err = svc.GetFollowUp(ctxA, cust.ID, created.ID)
	require.ErrorIs(t, err, types.ErrFollowUpNotFound)
}

func TestFollowUpServiceUpdateRequiresBothContactFields(t *testing.T) {
	repo, cust := followUpTestSetup()
	svc := NewFollowUpService(repo, nil)
	ctxA := customerTestCtx(10000, "seller-a")
	next := time.Now().UTC().Add(24 * time.Hour)
	created, err := svc.CreateFollowUp(ctxA, cust.ID, &types.CreateFollowUpRequest{Result: "call", NextFollowAt: &next})
	require.NoError(t, err)
	// Clearing the result must fail: the merged row would have no result.
	empty := ""
	_, err = svc.UpdateFollowUp(ctxA, cust.ID, created.ID, &types.UpdateFollowUpRequest{Result: &empty})
	require.ErrorIs(t, err, types.ErrFollowUpInvalidInput)
	require.Contains(t, err.Error(), "result", "the error must name the missing field")
	// Clearing the next date must fail the same way.
	_, err = svc.UpdateFollowUp(ctxA, cust.ID, created.ID, &types.UpdateFollowUpRequest{ClearNextFollowAt: true})
	require.ErrorIs(t, err, types.ErrFollowUpInvalidInput)
	require.Contains(t, err.Error(), "next_follow_at", "the error must name the missing field")
	// Setting both at once is fine.
	result := "call again, sent quote"
	next2 := time.Now().UTC().Add(48 * time.Hour)
	updated, err := svc.UpdateFollowUp(ctxA, cust.ID, created.ID, &types.UpdateFollowUpRequest{Result: &result, NextFollowAt: &next2})
	require.NoError(t, err)
	require.Equal(t, "call again, sent quote", updated.Result)
	require.NotNil(t, updated.NextFollowAt)
}
