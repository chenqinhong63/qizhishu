package service

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// fakeCustomerRepo is an in-memory CustomerRepository for the service seam:
// it enforces the same tenant isolation the real repository must enforce
// (a row of another tenant behaves like a missing row), so the service
// tests assert behaviour, not implementation.
type fakeCustomerRepo struct {
	mu   sync.Mutex
	rows map[string]*types.Customer
	seq  int
}

func newFakeCustomerRepo() *fakeCustomerRepo {
	return &fakeCustomerRepo{rows: map[string]*types.Customer{}}
}

func (f *fakeCustomerRepo) key(tenantID uint64, id string) string {
	return strings.Join([]string{itoaU64(tenantID), id}, "/")
}

func (f *fakeCustomerRepo) CreateCustomer(_ context.Context, c *types.Customer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c == nil || c.TenantID == 0 {
		return types.ErrCustomerInvalidInput
	}
	if c.ID == "" {
		f.seq++
		c.ID = "cust-" + itoa(f.seq)
	}
	if c.Stage == "" {
		c.Stage = types.CustomerStageLead
	}
	if c.ValueLevel == "" {
		c.ValueLevel = types.CustomerValueMedium
	}
	cp := *c
	f.rows[f.key(c.TenantID, c.ID)] = &cp
	return nil
}

func (f *fakeCustomerRepo) GetCustomer(_ context.Context, tenantID uint64, id string) (*types.Customer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.rows[f.key(tenantID, id)]
	if !ok {
		return nil, types.ErrCustomerNotFound
	}
	cp := *c
	return &cp, nil
}

func (f *fakeCustomerRepo) ListCustomers(_ context.Context, tenantID uint64, filter *types.CustomerListFilter) ([]*types.CustomerListItem, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if filter == nil {
		filter = &types.CustomerListFilter{}
	}
	var all []*types.CustomerListItem
	for _, c := range f.rows {
		if c.TenantID != tenantID {
			continue
		}
		if filter.Stage != "" && c.Stage != filter.Stage {
			continue
		}
		if filter.ValueLevel != "" && c.ValueLevel != filter.ValueLevel {
			continue
		}
		if filter.OwnerID != "" && c.OwnerID != filter.OwnerID {
			continue
		}
		if kw := strings.TrimSpace(filter.Keyword); kw != "" &&
			!strings.Contains(strings.ToLower(c.Name), strings.ToLower(kw)) &&
			!strings.Contains(strings.ToLower(c.ContactName), strings.ToLower(kw)) {
			continue
		}
		all = append(all, &types.CustomerListItem{
			ID: c.ID, Name: c.Name, ContactName: c.ContactName, ContactWay: c.ContactWay,
			OwnerID: c.OwnerID, Stage: c.Stage, ValueLevel: c.ValueLevel, Amount: c.Amount,
			LastFollowedAt: c.LastFollowedAt, NextFollowAt: c.NextFollowAt,
			CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		})
	}
	total := int64(len(all))
	start := filter.Offset()
	if start >= len(all) {
		return []*types.CustomerListItem{}, total, nil
	}
	end := start + filter.Limit()
	if end > len(all) {
		end = len(all)
	}
	return all[start:end], total, nil
}

func (f *fakeCustomerRepo) UpdateCustomer(_ context.Context, c *types.Customer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c == nil || c.TenantID == 0 {
		return types.ErrCustomerInvalidInput
	}
	k := f.key(c.TenantID, c.ID)
	if _, ok := f.rows[k]; !ok {
		return types.ErrCustomerNotFound
	}
	cp := *c
	f.rows[k] = &cp
	return nil
}

func (f *fakeCustomerRepo) DeleteCustomer(_ context.Context, tenantID uint64, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := f.key(tenantID, id)
	if _, ok := f.rows[k]; !ok {
		return types.ErrCustomerNotFound
	}
	delete(f.rows, k)
	return nil
}

var _ interfaces.CustomerRepository = (*fakeCustomerRepo)(nil)

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func itoaU64(n uint64) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func customerTestCtx(tenantID uint64, userID string) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: types.TenantRoleContributor,
	})
}

func customerTestCtxAs(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: role,
	})
}

func TestCustomerServiceListIsOwnerScoped(t *testing.T) {
	repo := newFakeCustomerRepo()
	svc := NewCustomerService(repo, nil)
	ctxA := customerTestCtx(10000, "seller-a")
	ctxB := customerTestCtx(10000, "seller-b")
	_, err := svc.CreateCustomer(ctxA, &types.CreateCustomerRequest{Name: "A"})
	require.NoError(t, err)
	_, err = svc.CreateCustomer(ctxB, &types.CreateCustomerRequest{Name: "B"})
	require.NoError(t, err)
	// A contributor lists only their own rows, even when the request
	// asks for another owner's rows: the service forces the filter.
	res, err := svc.ListCustomers(ctxA, &types.CustomerListFilter{OwnerID: "seller-b"})
	require.NoError(t, err)
	require.Equal(t, int64(1), res.Total)
	require.Equal(t, "A", res.Items[0].Name)
	// An admin sees the whole tenant.
	res, err = svc.ListCustomers(customerTestCtxAs(10000, "boss", types.TenantRoleAdmin), &types.CustomerListFilter{})
	require.NoError(t, err)
	require.Equal(t, int64(2), res.Total)
	// So does the owner.
	res, err = svc.ListCustomers(customerTestCtxAs(10000, "boss", types.TenantRoleOwner), &types.CustomerListFilter{})
	require.NoError(t, err)
	require.Equal(t, int64(2), res.Total)
}

func TestCustomerServiceGetIsOwnerScoped(t *testing.T) {
	repo := newFakeCustomerRepo()
	svc := NewCustomerService(repo, nil)
	created, err := svc.CreateCustomer(customerTestCtx(10000, "seller-a"), &types.CreateCustomerRequest{Name: "A"})
	require.NoError(t, err)
	_, err = svc.GetCustomer(customerTestCtx(10000, "seller-b"), created.ID)
	require.ErrorIs(t, err, types.ErrCustomerNotFound, "another salesperson must see a missing row, never the row")
	// Admin and owner may open it.
	_, err = svc.GetCustomer(customerTestCtxAs(10000, "boss", types.TenantRoleAdmin), created.ID)
	require.NoError(t, err)
	_, err = svc.GetCustomer(customerTestCtxAs(10000, "boss", types.TenantRoleOwner), created.ID)
	require.NoError(t, err)
}

func TestCustomerServiceUpdateAndDeleteAreOwnerScoped(t *testing.T) {
	repo := newFakeCustomerRepo()
	svc := NewCustomerService(repo, nil)
	ctxA := customerTestCtx(10000, "seller-a")
	created, err := svc.CreateCustomer(ctxA, &types.CreateCustomerRequest{Name: "A"})
	require.NoError(t, err)
	stage := types.CustomerStageQuoted
	ctxB := customerTestCtx(10000, "seller-b")
	_, err = svc.UpdateCustomer(ctxB, created.ID, &types.UpdateCustomerRequest{Stage: &stage})
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	got, err := svc.GetCustomer(ctxA, created.ID)
	require.NoError(t, err)
	require.Equal(t, types.CustomerStageLead, got.Stage, "a rejected update must not mutate the row")
	err = svc.DeleteCustomer(ctxB, created.ID)
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	_, err = svc.GetCustomer(ctxA, created.ID)
	require.NoError(t, err, "a rejected delete must not remove the row")
	// Admin may update and delete another salesperson's row.
	adminCtx := customerTestCtxAs(10000, "boss", types.TenantRoleAdmin)
	updated, err := svc.UpdateCustomer(adminCtx, created.ID, &types.UpdateCustomerRequest{Stage: &stage})
	require.NoError(t, err)
	require.Equal(t, types.CustomerStageQuoted, updated.Stage)
	require.NoError(t, svc.DeleteCustomer(adminCtx, created.ID))
}

func TestCustomerServiceDeniedAccessIsAudited(t *testing.T) {
	repo := newFakeCustomerRepo()
	audit := &fakeEnterpriseAudit{}
	svc := NewCustomerService(repo, audit)
	ctxA := customerTestCtx(10000, "seller-a")
	ctxB := customerTestCtx(10000, "seller-b")
	created, err := svc.CreateCustomer(ctxA, &types.CreateCustomerRequest{Name: "A"})
	require.NoError(t, err)
	require.Empty(t, deniedEntries(t, audit), "a plain create writes no denial")

	// Another salesperson opening the row: 404, plus one denied entry.
	_, err = svc.GetCustomer(ctxB, created.ID)
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	denied := deniedEntries(t, audit)
	require.Len(t, denied, 1)
	require.Equal(t, uint64(10000), denied[0].TenantID)
	require.Equal(t, "seller-b", denied[0].ActorUserID)
	require.Equal(t, "contributor", denied[0].ActorRole)
	require.Equal(t, types.AuditActionAccessDenied, denied[0].Action)
	require.Equal(t, types.AuditOutcomeDenied, denied[0].Outcome)
	require.Equal(t, "customer", denied[0].TargetType)
	require.Equal(t, created.ID, denied[0].TargetID)

	// A rejected update and a rejected delete each log one more denial,
	// and the row is untouched.
	stage := types.CustomerStageQuoted
	_, err = svc.UpdateCustomer(ctxB, created.ID, &types.UpdateCustomerRequest{Stage: &stage})
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	require.Len(t, deniedEntries(t, audit), 2)
	require.ErrorIs(t, svc.DeleteCustomer(ctxB, created.ID), types.ErrCustomerNotFound)
	require.Len(t, deniedEntries(t, audit), 3)

	// A missing row is a plain 404, not a denial: no new audit row.
	_, err = svc.GetCustomer(ctxB, "no-such-id")
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	require.Len(t, deniedEntries(t, audit), 3)

	// An admin opening the row is allowed and writes no denial.
	_, err = svc.GetCustomer(customerTestCtxAs(10000, "boss", types.TenantRoleAdmin), created.ID)
	require.NoError(t, err)
	require.Len(t, deniedEntries(t, audit), 3)

	// Listing is a forced filter, never a denial.
	_, err = svc.ListCustomers(ctxB, &types.CustomerListFilter{})
	require.NoError(t, err)
	require.Len(t, deniedEntries(t, audit), 3)
}

func TestCustomerServiceCreateDefaultsStageValueAndOwner(t *testing.T) {
	repo := newFakeCustomerRepo()
	svc := NewCustomerService(repo, nil)
	c, err := svc.CreateCustomer(customerTestCtx(10000, "seller-a"), &types.CreateCustomerRequest{Name: "  海外仓客户  "})
	require.NoError(t, err)
	require.Equal(t, "海外仓客户", c.Name)
	require.Equal(t, types.CustomerStageLead, c.Stage)
	require.Equal(t, types.CustomerValueMedium, c.ValueLevel)
	require.Equal(t, "seller-a", c.OwnerID, "empty owner defaults to the caller")
	require.Equal(t, uint64(10000), c.TenantID)
}

func TestCustomerServiceCreateRejectsEmptyName(t *testing.T) {
	svc := NewCustomerService(newFakeCustomerRepo(), nil)
	_, err := svc.CreateCustomer(customerTestCtx(10000, "seller-a"), &types.CreateCustomerRequest{Name: "   "})
	require.ErrorIs(t, err, types.ErrCustomerInvalidInput)
}

func TestCustomerServiceCreateRejectsUnknownStageAndNegativeAmount(t *testing.T) {
	svc := NewCustomerService(newFakeCustomerRepo(), nil)
	_, err := svc.CreateCustomer(customerTestCtx(10000, "seller-a"), &types.CreateCustomerRequest{Name: "A", Stage: "maybe"})
	require.ErrorIs(t, err, types.ErrCustomerInvalidInput)
	neg := -1.0
	_, err = svc.CreateCustomer(customerTestCtx(10000, "seller-a"), &types.CreateCustomerRequest{Name: "A", Amount: &neg})
	require.ErrorIs(t, err, types.ErrCustomerInvalidInput)
}

func TestCustomerServiceRequiresTenant(t *testing.T) {
	svc := NewCustomerService(newFakeCustomerRepo(), nil)
	_, err := svc.CreateCustomer(context.Background(), &types.CreateCustomerRequest{Name: "A"})
	require.Error(t, err, "no tenant in ctx must be 401, not a silent create")
	_, err = svc.ListCustomers(context.Background(), &types.CustomerListFilter{})
	require.Error(t, err)
	_, err = svc.GetCustomer(context.Background(), "x")
	require.Error(t, err)
}

func TestCustomerServiceGetIsTenantScoped(t *testing.T) {
	repo := newFakeCustomerRepo()
	svc := NewCustomerService(repo, nil)
	created, err := svc.CreateCustomer(customerTestCtx(10000, "seller-a"), &types.CreateCustomerRequest{Name: "A"})
	require.NoError(t, err)
	got, err := svc.GetCustomer(customerTestCtx(10000, "seller-a"), created.ID)
	require.NoError(t, err)
	require.Equal(t, created.ID, got.ID)
	_, err = svc.GetCustomer(customerTestCtx(10001, "seller-b"), created.ID)
	require.ErrorIs(t, err, types.ErrCustomerNotFound, "another tenant must see a missing row, never the row")
}

func TestCustomerServiceListFiltersByStageAndTenant(t *testing.T) {
	repo := newFakeCustomerRepo()
	svc := NewCustomerService(repo, nil)
	ctxA := customerTestCtx(10000, "seller-a")
	_, err := svc.CreateCustomer(ctxA, &types.CreateCustomerRequest{Name: "A", Stage: types.CustomerStageLead})
	require.NoError(t, err)
	_, err = svc.CreateCustomer(ctxA, &types.CreateCustomerRequest{Name: "B", Stage: types.CustomerStageWon})
	require.NoError(t, err)
	_, err = svc.CreateCustomer(customerTestCtx(10001, "seller-b"), &types.CreateCustomerRequest{Name: "C", Stage: types.CustomerStageLead})
	require.NoError(t, err)
	res, err := svc.ListCustomers(ctxA, &types.CustomerListFilter{Stage: types.CustomerStageLead})
	require.NoError(t, err)
	require.Equal(t, int64(1), res.Total)
	require.Equal(t, "A", res.Items[0].Name)
}

func TestCustomerServiceUpdateAndDeleteAreTenantScoped(t *testing.T) {
	repo := newFakeCustomerRepo()
	svc := NewCustomerService(repo, nil)
	ctxA := customerTestCtx(10000, "seller-a")
	created, err := svc.CreateCustomer(ctxA, &types.CreateCustomerRequest{Name: "A"})
	require.NoError(t, err)
	stage := types.CustomerStageQuoted
	updated, err := svc.UpdateCustomer(ctxA, created.ID, &types.UpdateCustomerRequest{Stage: &stage})
	require.NoError(t, err)
	require.Equal(t, types.CustomerStageQuoted, updated.Stage)
	require.Equal(t, "A", updated.Name, "unspecified fields are left alone")
	_, err = svc.UpdateCustomer(customerTestCtx(10001, "seller-b"), created.ID, &types.UpdateCustomerRequest{Stage: &stage})
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	err = svc.DeleteCustomer(customerTestCtx(10001, "seller-b"), created.ID)
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
	require.NoError(t, svc.DeleteCustomer(ctxA, created.ID))
	_, err = svc.GetCustomer(ctxA, created.ID)
	require.ErrorIs(t, err, types.ErrCustomerNotFound)
}
