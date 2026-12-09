package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// TDD red first: the contract service is tested through its public
// interface only, against a fake repository. No database, no HTTP.
// The fake enforces tenant scoping the same way the real repository
// must: a row from another tenant is invisible (not found).

type fakeContractRepo struct {
	rows map[string]*types.Contract // key: tenantID + "/" + id
}

func newFakeContractRepo() *fakeContractRepo {
	return &fakeContractRepo{rows: map[string]*types.Contract{}}
}

func (f *fakeContractRepo) key(tenantID uint64, id string) string {
	return fmt.Sprintf("%d/%s", tenantID, id)
}

func (f *fakeContractRepo) CreateContract(_ context.Context, c *types.Contract) error {
	// Mirror the real repository: GORM's BeforeCreate on types.Contract
	// assigns the id, so the row is stored under a real id.
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	f.rows[f.key(c.TenantID, c.ID)] = c
	return nil
}

func (f *fakeContractRepo) GetContract(_ context.Context, tenantID uint64, id string) (*types.Contract, error) {
	c, ok := f.rows[f.key(tenantID, id)]
	if !ok {
		return nil, types.ErrContractNotFound
	}
	return c, nil
}

func (f *fakeContractRepo) ListContracts(_ context.Context, tenantID uint64, filter *types.ContractListFilter) ([]*types.Contract, int64, error) {
	var out []*types.Contract
	for _, c := range f.rows {
		if c.TenantID != tenantID {
			continue
		}
		if filter.Status != "" && c.Status != filter.Status {
			continue
		}
		if filter.OwnerID != "" && c.OwnerID != filter.OwnerID {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if filter.Order == "desc" {
			return out[i].EndDate.After(out[j].EndDate.Time)
		}
		return out[i].EndDate.Before(out[j].EndDate.Time)
	})
	return out, int64(len(out)), nil
}

func (f *fakeContractRepo) UpdateContract(_ context.Context, c *types.Contract) error {
	if _, ok := f.rows[f.key(c.TenantID, c.ID)]; !ok {
		return types.ErrContractNotFound
	}
	f.rows[f.key(c.TenantID, c.ID)] = c
	return nil
}

func (f *fakeContractRepo) DeleteContract(_ context.Context, tenantID uint64, id string) error {
	if _, ok := f.rows[f.key(tenantID, id)]; !ok {
		return types.ErrContractNotFound
	}
	delete(f.rows, f.key(tenantID, id))
	return nil
}

type fakeAuditService struct {
	actions []types.AuditAction
}

func (f *fakeAuditService) Log(_ context.Context, entry *types.AuditLog) error {
	f.actions = append(f.actions, entry.Action)
	return nil
}

func (f *fakeAuditService) LogDenied(_ context.Context, _ *gin.Context, _ uint64, _, _ string, _ types.TenantRole) error {
	return nil
}

func (f *fakeAuditService) List(_ context.Context, _ uint64, _ *interfaces.AuditLogQuery) ([]*types.AuditLog, error) {
	return nil, nil
}

func (f *fakeAuditService) Purge(_ context.Context, _ int) (int64, error) { return 0, nil }

func contractTestCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: 10000, UserID: "user-1", Role: types.TenantRoleContributor,
	})
}

func contractEndDate(t *testing.T, s string) types.DateOnly {
	t.Helper()
	d, err := types.ParseDateOnly(s)
	if err != nil {
		t.Fatalf("ParseDateOnly(%s): %v", s, err)
	}
	return d
}

func contractTestCtxAs(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: role,
	})
}

func TestContractServiceListIsOwnerScoped(t *testing.T) {
	repo := newFakeContractRepo()
	svc := NewContractService(repo, nil)
	ctxA := contractTestCtx()
	ctxB := contractTestCtxAs(10000, "user-2", types.TenantRoleContributor)
	_, err := svc.CreateContract(ctxA, &types.CreateContractRequest{
		Name: "合同甲", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-06-30"),
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	_, err = svc.CreateContract(ctxB, &types.CreateContractRequest{
		Name: "合同乙", Counterparty: "Beta", EndDate: contractEndDate(t, "2027-06-30"),
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	// A contributor lists only their own rows, even when the request
	// asks for another owner's rows: the service forces the filter.
	res, err := svc.ListContracts(ctxA, &types.ContractListFilter{OwnerID: "user-2"})
	if err != nil {
		t.Fatalf("ListContracts: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].Name != "合同甲" {
		t.Errorf("ListContracts as contributor = %d items, want only 合同甲", len(res.Items))
	}
	// An admin sees the whole tenant.
	adminCtx := contractTestCtxAs(10000, "boss", types.TenantRoleAdmin)
	res, err = svc.ListContracts(adminCtx, &types.ContractListFilter{})
	if err != nil {
		t.Fatalf("ListContracts: %v", err)
	}
	if len(res.Items) != 2 {
		t.Errorf("ListContracts as admin = %d items, want 2", len(res.Items))
	}
}

func TestContractServiceGetIsOwnerScoped(t *testing.T) {
	repo := newFakeContractRepo()
	svc := NewContractService(repo, nil)
	ctxA := contractTestCtx()
	created, err := svc.CreateContract(ctxA, &types.CreateContractRequest{
		Name: "NDA", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01"),
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	other := contractTestCtxAs(10000, "user-2", types.TenantRoleContributor)
	if _, err := svc.GetContract(other, created.ID); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("GetContract by another salesperson = %v, want ErrContractNotFound", err)
	}
	adminCtx := contractTestCtxAs(10000, "boss", types.TenantRoleAdmin)
	if _, err := svc.GetContract(adminCtx, created.ID); err != nil {
		t.Errorf("GetContract as admin = %v, want no error", err)
	}
}

func TestContractServiceUpdateAndDeleteAreOwnerScoped(t *testing.T) {
	repo := newFakeContractRepo()
	svc := NewContractService(repo, nil)
	ctxA := contractTestCtx()
	created, err := svc.CreateContract(ctxA, &types.CreateContractRequest{
		Name: "NDA", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01"),
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	status := types.ContractStatusTerminated
	other := contractTestCtxAs(10000, "user-2", types.TenantRoleContributor)
	if _, err := svc.UpdateContract(other, created.ID, &types.UpdateContractRequest{Status: &status}); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("UpdateContract by another salesperson = %v, want ErrContractNotFound", err)
	}
	got, err := svc.GetContract(ctxA, created.ID)
	if err != nil {
		t.Fatalf("GetContract: %v", err)
	}
	if got.Status != types.ContractStatusActive {
		t.Errorf("Status after rejected update = %q, want active (row must not mutate)", got.Status)
	}
	if err := svc.DeleteContract(other, created.ID); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("DeleteContract by another salesperson = %v, want ErrContractNotFound", err)
	}
	if _, err := svc.GetContract(ctxA, created.ID); err != nil {
		t.Errorf("GetContract after rejected delete = %v, want no error (row must stay)", err)
	}
	adminCtx := contractTestCtxAs(10000, "boss", types.TenantRoleAdmin)
	if _, err := svc.UpdateContract(adminCtx, created.ID, &types.UpdateContractRequest{Status: &status}); err != nil {
		t.Errorf("UpdateContract as admin = %v, want no error", err)
	}
	if err := svc.DeleteContract(adminCtx, created.ID); err != nil {
		t.Errorf("DeleteContract as admin = %v, want no error", err)
	}
}

func TestContractServiceDeniedAccessIsAudited(t *testing.T) {
	repo := newFakeContractRepo()
	audit := &fakeEnterpriseAudit{}
	svc := NewContractService(repo, audit)
	ctxA := contractTestCtx()
	created, err := svc.CreateContract(ctxA, &types.CreateContractRequest{
		Name: "NDA", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01"),
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	if len(deniedEntries(t, audit)) != 0 {
		t.Errorf("a plain create wrote %d denials, want 0", len(deniedEntries(t, audit)))
	}
	other := contractTestCtxAs(10000, "user-2", types.TenantRoleContributor)
	// Another salesperson opening the row: 404, plus one denied entry.
	if _, err := svc.GetContract(other, created.ID); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("GetContract by another salesperson = %v, want ErrContractNotFound", err)
	}
	denied := deniedEntries(t, audit)
	if len(denied) != 1 {
		t.Fatalf("denied entries = %d, want 1", len(denied))
	}
	if denied[0].TenantID != 10000 || denied[0].ActorUserID != "user-2" ||
		denied[0].Action != types.AuditActionAccessDenied ||
		denied[0].Outcome != types.AuditOutcomeDenied ||
		denied[0].TargetType != "contract" || denied[0].TargetID != created.ID {
		t.Errorf("denied entry = %+v, want a full rbac.access_denied row for the contract", denied[0])
	}
	// A rejected update and a rejected delete each log one more denial.
	status := types.ContractStatusTerminated
	if _, err := svc.UpdateContract(other, created.ID, &types.UpdateContractRequest{Status: &status}); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("UpdateContract by another salesperson = %v, want ErrContractNotFound", err)
	}
	if err := svc.DeleteContract(other, created.ID); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("DeleteContract by another salesperson = %v, want ErrContractNotFound", err)
	}
	if len(deniedEntries(t, audit)) != 3 {
		t.Errorf("denied entries = %d, want 3 after the three rejections", len(deniedEntries(t, audit)))
	}
	// A missing row is a plain 404, not a denial: no new audit row.
	if _, err := svc.GetContract(other, "no-such-id"); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("GetContract of a missing row = %v, want ErrContractNotFound", err)
	}
	if len(deniedEntries(t, audit)) != 3 {
		t.Errorf("denied entries = %d, want 3 (a missing row must not log a denial)", len(deniedEntries(t, audit)))
	}
	// An admin opening the row is allowed and writes no denial.
	adminCtx := contractTestCtxAs(10000, "boss", types.TenantRoleAdmin)
	if _, err := svc.GetContract(adminCtx, created.ID); err != nil {
		t.Errorf("GetContract as admin = %v, want no error", err)
	}
	if len(deniedEntries(t, audit)) != 3 {
		t.Errorf("denied entries = %d, want 3 (an allowed admin read must not log)", len(deniedEntries(t, audit)))
	}
	// Listing is a forced filter, never a denial.
	if _, err := svc.ListContracts(other, &types.ContractListFilter{}); err != nil {
		t.Errorf("ListContracts = %v, want no error", err)
	}
	if len(deniedEntries(t, audit)) != 3 {
		t.Errorf("denied entries = %d, want 3 (listing must not log a denial)", len(deniedEntries(t, audit)))
	}
}

func TestContractServiceCreateValidation(t *testing.T) {
	repo := newFakeContractRepo()
	audit := &fakeAuditService{}
	svc := NewContractService(repo, audit)
	ctx := contractTestCtx()

	// No identity at all: 401, before any validation or repository call.
	if _, err := svc.CreateContract(context.Background(), &types.CreateContractRequest{
		Name: "x", Counterparty: "y", EndDate: contractEndDate(t, "2027-01-01"),
	}); err == nil {
		t.Error("CreateContract without a caller succeeded, want an auth error")
	}

	cases := []struct {
		name string
		req  *types.CreateContractRequest
	}{
		{"empty name", &types.CreateContractRequest{Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01")}},
		{"empty counterparty", &types.CreateContractRequest{Name: "NDA", EndDate: contractEndDate(t, "2027-01-01")}},
		{"missing end date", &types.CreateContractRequest{Name: "NDA", Counterparty: "Acme"}},
		{"negative amount", &types.CreateContractRequest{Name: "NDA", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01"), Amount: floatPtr(-1)}},
		{"bad status", &types.CreateContractRequest{Name: "NDA", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01"), Status: "draft"}},
	}
	for _, tc := range cases {
		if _, err := svc.CreateContract(ctx, tc.req); err == nil {
			t.Errorf("CreateContract %s succeeded, want an invalid-input error", tc.name)
		}
	}
}

func floatPtr(f float64) *float64 { return &f }

func TestContractServiceCreateDefaultsAndAudit(t *testing.T) {
	repo := newFakeContractRepo()
	audit := &fakeAuditService{}
	svc := NewContractService(repo, audit)
	ctx := contractTestCtx()

	amount := 12000.5
	created, err := svc.CreateContract(ctx, &types.CreateContractRequest{
		Name: "服务合同", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-06-30"), Amount: &amount,
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	if created.ID == "" {
		t.Error("created contract has no id")
	}
	if created.OwnerID != "user-1" {
		t.Errorf("OwnerID = %q, want user-1 (caller becomes owner when unset)", created.OwnerID)
	}
	if created.Status != types.ContractStatusActive {
		t.Errorf("Status = %q, want active", created.Status)
	}
	if created.TenantID != 10000 {
		t.Errorf("TenantID = %d, want 10000 (from ctx, never from the body)", created.TenantID)
	}
	if len(audit.actions) != 1 || audit.actions[0] != types.AuditActionContractCreated {
		t.Errorf("audit actions = %v, want [contract.created]", audit.actions)
	}
}

func TestContractServiceCrossTenantIsNotFound(t *testing.T) {
	repo := newFakeContractRepo()
	svc := NewContractService(repo, nil)
	ctx := contractTestCtx()

	created, err := svc.CreateContract(ctx, &types.CreateContractRequest{
		Name: "NDA", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01"),
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	otherCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 10001, UserID: "user-2", Role: types.TenantRoleAdmin,
	})
	if _, err := svc.GetContract(otherCtx, created.ID); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("GetContract from another tenant = %v, want ErrContractNotFound", err)
	}
}

func TestContractServiceListSortsByEndDate(t *testing.T) {
	repo := newFakeContractRepo()
	svc := NewContractService(repo, nil)
	ctx := contractTestCtx()

	for _, d := range []string{"2027-06-30", "2026-12-31", "2027-01-15"} {
		if _, err := svc.CreateContract(ctx, &types.CreateContractRequest{
			Name: "合同 " + d, Counterparty: "Acme", EndDate: contractEndDate(t, d),
		}); err != nil {
			t.Fatalf("CreateContract: %v", err)
		}
	}
	res, err := svc.ListContracts(ctx, &types.ContractListFilter{Sort: "end_date", Order: "asc"})
	if err != nil {
		t.Fatalf("ListContracts: %v", err)
	}
	if len(res.Items) != 3 {
		t.Fatalf("ListContracts returned %d items, want 3", len(res.Items))
	}
	if res.Items[0].EndDate.String() != "2026-12-31" || res.Items[2].EndDate.String() != "2027-06-30" {
		t.Errorf("list order = %s, %s, %s, want ascending by end_date",
			res.Items[0].EndDate, res.Items[1].EndDate, res.Items[2].EndDate)
	}
	if res.Items[0].DaysUntilExpiry == nil {
		t.Error("DaysUntilExpiry was not filled by the service")
	}
}

func TestContractServiceUpdateAndDelete(t *testing.T) {
	repo := newFakeContractRepo()
	audit := &fakeAuditService{}
	svc := NewContractService(repo, audit)
	ctx := contractTestCtx()

	created, err := svc.CreateContract(ctx, &types.CreateContractRequest{
		Name: "NDA", Counterparty: "Acme", EndDate: contractEndDate(t, "2027-01-01"),
	})
	if err != nil {
		t.Fatalf("CreateContract: %v", err)
	}
	if _, err := svc.UpdateContract(ctx, "missing", &types.UpdateContractRequest{}); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("UpdateContract missing = %v, want ErrContractNotFound", err)
	}
	status := types.ContractStatusTerminated
	updated, err := svc.UpdateContract(ctx, created.ID, &types.UpdateContractRequest{Status: &status})
	if err != nil {
		t.Fatalf("UpdateContract: %v", err)
	}
	if updated.Status != types.ContractStatusTerminated {
		t.Errorf("Status after update = %q, want terminated", updated.Status)
	}
	if err := svc.DeleteContract(ctx, created.ID); err != nil {
		t.Fatalf("DeleteContract: %v", err)
	}
	if _, err := svc.GetContract(ctx, created.ID); !errors.Is(err, types.ErrContractNotFound) {
		t.Errorf("GetContract after delete = %v, want ErrContractNotFound", err)
	}
}
