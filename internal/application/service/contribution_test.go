package service

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	contribTenant = uint64(7001)
	contribKB     = "kb-target"
)

// fakeContribKBs serves knowledge bases from a map.
type fakeContribKBs struct {
	interfaces.KnowledgeBaseService
	kbs map[string]*types.KnowledgeBase
}

func (f *fakeContribKBs) GetKnowledgeBaseByID(_ context.Context, id string) (*types.KnowledgeBase, error) {
	if kb, ok := f.kbs[id]; ok {
		return kb, nil
	}
	return nil, repository.ErrKnowledgeBaseNotFound
}

// fakeContribKnowledge records the document lifecycle of an approval.
type fakeContribKnowledge struct {
	interfaces.KnowledgeService
	mu         sync.Mutex
	calls      []string
	created    []*types.ManualKnowledgePayload
	metadata   []types.JSON
	published  []*types.ManualKnowledgePayload
	deleted    []string
	createErr  error
	publishErr error
}

func (f *fakeContribKnowledge) CreateKnowledgeFromManual(
	_ context.Context, kbID string, p *types.ManualKnowledgePayload, channel string,
) (*types.Knowledge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "create")
	if f.createErr != nil {
		return nil, f.createErr
	}
	cp := *p
	f.created = append(f.created, &cp)
	return &types.Knowledge{ID: "doc-1", KnowledgeBaseID: kbID, Channel: channel}, nil
}

func (f *fakeContribKnowledge) UpdateKnowledge(_ context.Context, k *types.Knowledge) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "metadata")
	f.metadata = append(f.metadata, k.CustomMetadata)
	return nil
}

func (f *fakeContribKnowledge) UpdateManualKnowledge(
	_ context.Context, id string, p *types.ManualKnowledgePayload,
) (*types.Knowledge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "publish")
	if f.publishErr != nil {
		return nil, f.publishErr
	}
	cp := *p
	f.published = append(f.published, &cp)
	return &types.Knowledge{ID: id}, nil
}

func (f *fakeContribKnowledge) DeleteKnowledge(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "delete")
	f.deleted = append(f.deleted, id)
	return nil
}

type contribEnv struct {
	t         *testing.T
	svc       *contributionService
	repo      interfaces.ContributionRepository
	knowledge *fakeContribKnowledge
	kbs       *fakeContribKBs
	clock     time.Time
}

func newContribEnv(t *testing.T) *contribEnv {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	t.Chdir(dir)
	dbPath := filepath.Join(t.TempDir(), "contribution-service.db")
	require.NoError(t, database.RunMigrationsWithOptions("sqlite3://unused", database.MigrationOptions{SQLiteDBPath: dbPath}))
	db, err := gorm.Open(sqlite.Open(dbPath+"?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	e := &contribEnv{
		t:         t,
		repo:      repository.NewContributionRepository(db),
		knowledge: &fakeContribKnowledge{},
		kbs: &fakeContribKBs{kbs: map[string]*types.KnowledgeBase{
			contribKB: {ID: contribKB, TenantID: contribTenant, Name: "Company KB", Type: types.KnowledgeBaseTypeDocument},
			"kb-faq":  {ID: "kb-faq", TenantID: contribTenant, Type: types.KnowledgeBaseTypeFAQ},
			"kb-else": {ID: "kb-else", TenantID: contribTenant + 1, Type: types.KnowledgeBaseTypeDocument},
		}},
		clock: time.Now().UTC(),
	}
	e.svc = NewContributionService(e.repo, e.kbs, e.knowledge, nil).(*contributionService)
	e.svc.now = func() time.Time { return e.clock }
	return e
}

func contribCtx(user string, role types.TenantRole) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: contribTenant, UserID: user, Role: role})
	return context.WithValue(ctx, types.TenantIDContextKey, contribTenant)
}

// adminCtx is an administrator who also holds the write grant on the target
// knowledge base, as the handler arranges before approving.
func (e *contribEnv) adminCtx(user string) context.Context {
	ctx := contribCtx(user, types.TenantRoleAdmin)
	granted, err := access.WithKBTaskWrite(ctx, e.kbs.kbs[contribKB], contribTenant)
	require.NoError(e.t, err)
	return granted
}

func (e *contribEnv) enable() {
	e.t.Helper()
	_, err := e.svc.SetTargetKB(e.adminCtx("boss"), contribKB)
	require.NoError(e.t, err)
}

func (e *contribEnv) submit(user, title, content string) *types.Contribution {
	e.t.Helper()
	c, err := e.svc.Submit(contribCtx(user, types.TenantRoleEmployee), &types.SubmitContributionRequest{Title: title, Content: content})
	require.NoError(e.t, err)
	return c
}

func TestContributionSubmitNeedsATargetKnowledgeBase(t *testing.T) {
	e := newContribEnv(t)
	_, err := e.svc.Submit(contribCtx("alice", types.TenantRoleEmployee), &types.SubmitContributionRequest{Content: "hello"})
	require.ErrorIs(t, err, types.ErrContributionDisabled)

	cfg, err := e.svc.Config(contribCtx("alice", types.TenantRoleEmployee))
	require.NoError(t, err)
	require.False(t, cfg.Enabled)
}

func TestContributionSubmitStoresAPendingEntryWithADerivedTitle(t *testing.T) {
	e := newContribEnv(t)
	e.enable()

	c := e.submit("alice", "", "## How to file expenses\n\nUse the portal.")
	require.Equal(t, types.ContributionStatusPending, c.Status)
	require.Equal(t, "How to file expenses", c.Title)
	require.Equal(t, "alice", c.SubmitterID)
	require.Equal(t, contribTenant, c.TenantID)
	require.Empty(t, e.knowledge.calls, "nothing reaches the knowledge base before approval")
}

func TestContributionSubmitValidation(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	employee := contribCtx("alice", types.TenantRoleEmployee)

	for name, req := range map[string]*types.SubmitContributionRequest{
		"empty content": {Content: "   "},
		"too long":      {Content: strings.Repeat("x", types.ContributionContentMaxRunes+1)},
		"long title":    {Title: strings.Repeat("t", types.ContributionTitleMaxRunes+1), Content: "ok"},
		"script title":  {Title: "<script>alert(1)</script>", Content: "ok"},
	} {
		_, err := e.svc.Submit(employee, req)
		require.ErrorIs(t, err, types.ErrContributionInvalidInput, name)
	}
	_, err := e.svc.Submit(employee, nil)
	require.ErrorIs(t, err, types.ErrContributionInvalidInput)

	c, err := e.svc.Submit(employee, &types.SubmitContributionRequest{Content: "fine <script>alert(1)</script>text"})
	require.NoError(t, err)
	require.NotContains(t, c.Content, "<script>")
}

func TestContributionSubmitLimitsAndDuplicates(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	employee := contribCtx("alice", types.TenantRoleEmployee)

	e.submit("alice", "same", "same body")
	_, err := e.svc.Submit(employee, &types.SubmitContributionRequest{Title: "same", Content: "same body"})
	require.ErrorIs(t, err, types.ErrContributionDuplicate)
	_, err = e.svc.Submit(contribCtx("bob", types.TenantRoleEmployee), &types.SubmitContributionRequest{Title: "same", Content: "same body"})
	require.NoError(t, err, "another person may submit the same text")

	for i := 1; i < types.ContributionMaxPendingPerUser; i++ {
		e.submit("alice", "t"+strings.Repeat("x", i), "body "+strings.Repeat("y", i))
	}
	_, err = e.svc.Submit(employee, &types.SubmitContributionRequest{Content: "one more"})
	require.ErrorIs(t, err, types.ErrContributionTooManyPending)

	// Room again after the oldest is withdrawn.
	mine, err := e.svc.ListMine(employee, &types.ContributionListFilter{PageSize: 1})
	require.NoError(t, err)
	_, err = e.svc.Withdraw(employee, mine.Items[0].ID)
	require.NoError(t, err)
	_, err = e.svc.Submit(employee, &types.SubmitContributionRequest{Content: "one more"})
	require.NoError(t, err)
}

func TestContributionMineAndWithdrawAreScopedToTheSubmitter(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	alice := e.submit("alice", "a", "alice body")
	e.submit("bob", "b", "bob body")

	mine, err := e.svc.ListMine(contribCtx("alice", types.TenantRoleEmployee), &types.ContributionListFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 1, mine.Total)
	require.Equal(t, alice.ID, mine.Items[0].ID)

	_, err = e.svc.Withdraw(contribCtx("bob", types.TenantRoleEmployee), alice.ID)
	require.ErrorIs(t, err, types.ErrContributionNotFound, "someone else's entry looks missing")

	got, err := e.svc.Withdraw(contribCtx("alice", types.TenantRoleEmployee), alice.ID)
	require.NoError(t, err)
	require.Equal(t, types.ContributionStatusWithdrawn, got.Status)
	_, err = e.svc.Withdraw(contribCtx("alice", types.TenantRoleEmployee), alice.ID)
	require.ErrorIs(t, err, types.ErrContributionInvalidState)
}

func TestContributionWorkspacesDoNotSeeEachOther(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "a", "body")

	foreign := types.WithCaller(context.Background(), types.Caller{TenantID: contribTenant + 1, UserID: "mallory", Role: types.TenantRoleOwner})
	foreign = context.WithValue(foreign, types.TenantIDContextKey, contribTenant+1)
	_, err := e.svc.Approve(foreign, c.ID, nil)
	require.ErrorIs(t, err, types.ErrContributionNotFound)
	_, err = e.svc.Reject(foreign, c.ID, nil)
	require.ErrorIs(t, err, types.ErrContributionNotFound)
	res, err := e.svc.List(foreign, &types.ContributionListFilter{})
	require.NoError(t, err)
	require.Zero(t, res.Total)
}

func TestContributionApprovalCreatesAndPublishesTheDocument(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "Expense policy", "Receipts within 30 days.")

	got, err := e.svc.Approve(e.adminCtx("boss"), c.ID, &types.ReviewContributionRequest{Content: "Receipts within 14 days."})
	require.NoError(t, err)

	require.Equal(t, types.ContributionStatusApproved, got.Status)
	require.Equal(t, "doc-1", got.KnowledgeID)
	require.Equal(t, contribKB, got.TargetKBID)
	require.Equal(t, "boss", got.ReviewerID)
	require.Equal(t, "Receipts within 14 days.", got.Content, "the reviewer's edit is what is stored and ingested")

	require.Equal(t, []string{"create", "metadata", "publish"}, e.knowledge.calls)
	require.Equal(t, types.ManualKnowledgeStatusDraft, e.knowledge.created[0].Status, "created as a draft, indexed only once published")
	require.Equal(t, types.ManualKnowledgeStatusPublish, e.knowledge.published[0].Status)
	require.Equal(t, "Receipts within 14 days.", e.knowledge.published[0].Content)
	require.Equal(t, "Expense policy", e.knowledge.published[0].Title)
	require.Contains(t, string(e.knowledge.metadata[0]), c.ID)
	require.Contains(t, string(e.knowledge.metadata[0]), `"submitter_id":"alice"`)
}

func TestContributionApprovingTwiceDoesNotCreateASecondDocument(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "a", "body")

	_, err := e.svc.Approve(e.adminCtx("boss"), c.ID, nil)
	require.NoError(t, err)
	again, err := e.svc.Approve(e.adminCtx("boss2"), c.ID, nil)
	require.NoError(t, err)
	require.Equal(t, "doc-1", again.KnowledgeID)
	require.Len(t, e.knowledge.created, 1)
}

func TestContributionConcurrentApprovalsCreateOneDocument(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "a", "body")

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Losers either see the finished document or a conflict; none may fail otherwise.
			if _, err := e.svc.Approve(e.adminCtx("boss"), c.ID, nil); err != nil {
				require.ErrorIs(t, err, types.ErrContributionInvalidState)
			}
		}()
	}
	wg.Wait()
	require.Len(t, e.knowledge.created, 1)
}

func TestContributionFailedApprovalGoesBackToPending(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "a", "body")

	e.knowledge.createErr = errors.New("storage down")
	_, err := e.svc.Approve(e.adminCtx("boss"), c.ID, nil)
	require.Error(t, err)
	got, err := e.repo.Get(context.Background(), contribTenant, c.ID)
	require.NoError(t, err)
	require.Equal(t, types.ContributionStatusPending, got.Status)

	// A failure while publishing removes the half-built document, then retries cleanly.
	e.knowledge.createErr = nil
	e.knowledge.publishErr = errors.New("index down")
	_, err = e.svc.Approve(e.adminCtx("boss"), c.ID, nil)
	require.Error(t, err)
	require.Equal(t, []string{"doc-1"}, e.knowledge.deleted)
	got, err = e.repo.Get(context.Background(), contribTenant, c.ID)
	require.NoError(t, err)
	require.Equal(t, types.ContributionStatusPending, got.Status)
	require.Empty(t, got.KnowledgeID)

	e.knowledge.publishErr = nil
	done, err := e.svc.Approve(e.adminCtx("boss"), c.ID, nil)
	require.NoError(t, err)
	require.Equal(t, types.ContributionStatusApproved, done.Status)
	require.Equal(t, "doc-1", done.KnowledgeID)
}

func TestContributionApprovalRequiresAConfiguredTarget(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "a", "body")
	_, err := e.svc.SetTargetKB(e.adminCtx("boss"), "")
	require.NoError(t, err)

	_, err = e.svc.Approve(e.adminCtx("boss"), c.ID, nil)
	require.ErrorIs(t, err, types.ErrContributionDisabled)
	require.Empty(t, e.knowledge.calls)
}

func TestContributionApprovalNeedsTheWriteGrantOnTheTarget(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "a", "body")

	// An administrator without the grant the handler would attach is refused.
	_, err := e.svc.Approve(contribCtx("boss", types.TenantRoleAdmin), c.ID, nil)
	require.Error(t, err)
	require.Empty(t, e.knowledge.calls)
}

func TestContributionReject(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	c := e.submit("alice", "a", "body")

	_, err := e.svc.Reject(e.adminCtx("boss"), c.ID, &types.ReviewContributionRequest{Note: strings.Repeat("n", types.ContributionReviewNoteMaxRunes+1)})
	require.ErrorIs(t, err, types.ErrContributionInvalidInput)

	got, err := e.svc.Reject(e.adminCtx("boss"), c.ID, &types.ReviewContributionRequest{Note: " too vague "})
	require.NoError(t, err)
	require.Equal(t, types.ContributionStatusRejected, got.Status)
	require.Equal(t, "too vague", got.ReviewNote)

	again, err := e.svc.Reject(e.adminCtx("boss"), c.ID, nil)
	require.NoError(t, err, "rejecting twice is not an error")
	require.Equal(t, types.ContributionStatusRejected, again.Status)

	_, err = e.svc.Approve(e.adminCtx("boss"), c.ID, nil)
	require.ErrorIs(t, err, types.ErrContributionInvalidState)
	require.Empty(t, e.knowledge.calls)
}

func TestContributionTargetKnowledgeBaseMustBeAnOwnDocumentKnowledgeBase(t *testing.T) {
	e := newContribEnv(t)
	for id, why := range map[string]string{
		"kb-missing": "unknown",
		"kb-else":    "belongs to another workspace",
		"kb-faq":     "not a document knowledge base",
	} {
		_, err := e.svc.SetTargetKB(e.adminCtx("boss"), id)
		require.Error(t, err, why)
	}
	cfg, err := e.svc.Config(e.adminCtx("boss"))
	require.NoError(t, err)
	require.False(t, cfg.Enabled, "a refused target must not enable contributions")
}

func TestContributionConfigHidesTheKnowledgeBaseFromEmployees(t *testing.T) {
	e := newContribEnv(t)
	e.enable()
	e.submit("alice", "a", "body")

	employee, err := e.svc.Config(contribCtx("alice", types.TenantRoleEmployee))
	require.NoError(t, err)
	require.True(t, employee.Enabled)
	require.Empty(t, employee.TargetKBID)
	require.Empty(t, employee.TargetKBName)
	require.Zero(t, employee.PendingCount)

	admin, err := e.svc.Config(e.adminCtx("boss"))
	require.NoError(t, err)
	require.Equal(t, contribKB, admin.TargetKBID)
	require.Equal(t, "Company KB", admin.TargetKBName)
	require.EqualValues(t, 1, admin.PendingCount)
}
