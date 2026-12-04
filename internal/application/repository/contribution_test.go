package repository

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Like the meeting repository tests these run the real migrations: SQLite
// always, PostgreSQL when WEKNORA_MIGRATION_TEST_POSTGRES_DSN is set. Each test
// works in freshly allocated tenants so a shared database needs no cleanup.

var contributionTenantSeq atomic.Uint64

func init() {
	contributionTenantSeq.Store(uint64(time.Now().UnixNano()%1_000_000_000) + 5_000_000)
}

type contributionTestEnv struct {
	t      *testing.T
	db     *gorm.DB
	repo   interfaces.ContributionRepository
	tenant uint64
	other  uint64
	ctx    context.Context
}

func onContributionDBs(t *testing.T, fn func(env *contributionTestEnv)) {
	t.Helper()
	for name, open := range map[string]func(*testing.T) *gorm.DB{
		"sqlite":   openMeetingSQLite,
		"postgres": openMeetingPostgres,
	} {
		open := open
		t.Run(name, func(t *testing.T) {
			db := open(t)
			fn(&contributionTestEnv{
				t:      t,
				db:     db,
				repo:   NewContributionRepository(db),
				tenant: contributionTenantSeq.Add(2),
				other:  contributionTenantSeq.Add(2) + 1,
				ctx:    context.Background(),
			})
		})
	}
}

func (e *contributionTestEnv) submit(submitter, title string) *types.Contribution {
	e.t.Helper()
	now := time.Now().UTC()
	c := &types.Contribution{
		ID: uuid.NewString(), TenantID: e.tenant, SubmitterID: submitter, SubmitterName: submitter,
		Title: title, Content: "content of " + title, ContentHash: "hash-" + title,
		Status: types.ContributionStatusPending, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(e.t, e.repo.Create(e.ctx, c))
	return c
}

func TestContributionRepositoryIsolatesTenants(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		c := e.submit("alice", "a")

		got, err := e.repo.Get(e.ctx, e.tenant, c.ID)
		require.NoError(t, err)
		require.Equal(t, "alice", got.SubmitterID)

		_, err = e.repo.Get(e.ctx, e.other, c.ID)
		require.ErrorIs(t, err, types.ErrContributionNotFound)

		for name, call := range map[string]func() error{
			"withdraw": func() error { return e.repo.Withdraw(e.ctx, e.other, c.ID, "alice", time.Now()) },
			"reject":   func() error { return e.repo.Reject(e.ctx, e.other, c.ID, "boss", "no", time.Now()) },
			"claim": func() error {
				return e.repo.ClaimApproval(e.ctx, e.other, c.ID, "boss", "t", "c", "h", time.Now(), time.Now())
			},
		} {
			require.ErrorIs(t, call(), types.ErrContributionNotFound, name)
		}

		res, err := e.repo.List(e.ctx, e.other, "", &types.ContributionListFilter{})
		require.NoError(t, err)
		require.Zero(t, res.Total)
		n, err := e.repo.Count(e.ctx, e.other, "", types.ContributionStatusPending)
		require.NoError(t, err)
		require.Zero(t, n)
	})
}

func TestContributionRepositoryListFiltersAndPages(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		first := e.submit("alice", "one")
		time.Sleep(5 * time.Millisecond)
		e.submit("alice", "two")
		time.Sleep(5 * time.Millisecond)
		e.submit("bob", "three")
		require.NoError(t, e.repo.Withdraw(e.ctx, e.tenant, first.ID, "alice", time.Now()))

		all, err := e.repo.List(e.ctx, e.tenant, "", &types.ContributionListFilter{})
		require.NoError(t, err)
		require.EqualValues(t, 3, all.Total)
		require.Equal(t, "three", all.Items[0].Title, "newest first")

		mine, err := e.repo.List(e.ctx, e.tenant, "alice", &types.ContributionListFilter{})
		require.NoError(t, err)
		require.EqualValues(t, 2, mine.Total)

		pending, err := e.repo.List(e.ctx, e.tenant, "", &types.ContributionListFilter{Status: types.ContributionStatusPending})
		require.NoError(t, err)
		require.EqualValues(t, 2, pending.Total)

		page, err := e.repo.List(e.ctx, e.tenant, "", &types.ContributionListFilter{Page: 2, PageSize: 2})
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.EqualValues(t, 3, page.Total)
		require.Equal(t, 2, page.Page)

		n, err := e.repo.Count(e.ctx, e.tenant, "alice", types.ContributionStatusPending)
		require.NoError(t, err)
		require.EqualValues(t, 1, n)

		dup, err := e.repo.HasPendingWithHash(e.ctx, e.tenant, "alice", "hash-two")
		require.NoError(t, err)
		require.True(t, dup)
		dup, err = e.repo.HasPendingWithHash(e.ctx, e.tenant, "alice", "hash-one")
		require.NoError(t, err)
		require.False(t, dup, "a withdrawn contribution no longer counts as waiting")
	})
}

func TestContributionRepositoryWithdrawRules(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		c := e.submit("alice", "a")

		require.ErrorIs(t, e.repo.Withdraw(e.ctx, e.tenant, c.ID, "mallory", time.Now()),
			types.ErrContributionInvalidState, "only the submitter may withdraw")
		require.NoError(t, e.repo.Withdraw(e.ctx, e.tenant, c.ID, "alice", time.Now()))
		require.ErrorIs(t, e.repo.Withdraw(e.ctx, e.tenant, c.ID, "alice", time.Now()), types.ErrContributionInvalidState)
		require.ErrorIs(t, e.repo.Reject(e.ctx, e.tenant, c.ID, "boss", "", time.Now()), types.ErrContributionInvalidState)
		require.ErrorIs(t, e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss", "t", "c", "h", time.Now(), time.Now()),
			types.ErrContributionInvalidState)
		require.ErrorIs(t, e.repo.Withdraw(e.ctx, e.tenant, "no-such-id", "alice", time.Now()), types.ErrContributionNotFound)
	})
}

func TestContributionRepositoryApprovalLifecycle(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		c := e.submit("alice", "a")
		now := time.Now().UTC()
		stale := now.Add(-time.Minute)

		require.NoError(t, e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss", "edited title", "edited body", "newhash", now, stale))
		got, err := e.repo.Get(e.ctx, e.tenant, c.ID)
		require.NoError(t, err)
		require.Equal(t, types.ContributionStatusApproved, got.Status)
		require.Equal(t, "boss", got.ReviewerID)
		require.Equal(t, "edited title", got.Title)
		require.Equal(t, "edited body", got.Content)
		require.NotNil(t, got.ReviewedAt)

		// A second reviewer cannot take a fresh claim over, nor withdraw/reject it.
		require.ErrorIs(t, e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss2", "t", "c", "h", now, stale),
			types.ErrContributionInvalidState)
		require.ErrorIs(t, e.repo.Reject(e.ctx, e.tenant, c.ID, "boss2", "", now), types.ErrContributionInvalidState)
		require.ErrorIs(t, e.repo.Withdraw(e.ctx, e.tenant, c.ID, "alice", now), types.ErrContributionInvalidState)

		require.NoError(t, e.repo.CompleteApproval(e.ctx, e.tenant, c.ID, "kb-1", "k-1", now))
		got, err = e.repo.Get(e.ctx, e.tenant, c.ID)
		require.NoError(t, err)
		require.Equal(t, "kb-1", got.TargetKBID)
		require.Equal(t, "k-1", got.KnowledgeID)
		require.ErrorIs(t, e.repo.CompleteApproval(e.ctx, e.tenant, c.ID, "kb-1", "k-2", now), types.ErrContributionInvalidState,
			"the document pointer is written once")
		// Once a document exists nobody can claim it again, however old.
		require.ErrorIs(t, e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss2", "t", "c", "h", now, now.Add(time.Hour)),
			types.ErrContributionInvalidState)
	})
}

func TestContributionRepositoryReleaseAndStaleTakeover(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		c := e.submit("alice", "a")
		now := time.Now().UTC()

		require.NoError(t, e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss", "t", "c", "h", now, now.Add(-time.Minute)))
		require.NoError(t, e.repo.ReleaseApproval(e.ctx, e.tenant, c.ID, now))
		got, err := e.repo.Get(e.ctx, e.tenant, c.ID)
		require.NoError(t, err)
		require.Equal(t, types.ContributionStatusPending, got.Status)
		require.Empty(t, got.ReviewerID)
		require.Nil(t, got.ReviewedAt)
		require.ErrorIs(t, e.repo.ReleaseApproval(e.ctx, e.tenant, c.ID, now), types.ErrContributionInvalidState)

		// A claim that never produced a document can be taken over once it is stale.
		require.NoError(t, e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss", "t", "c", "h", now.Add(-time.Hour), now.Add(-2*time.Hour)))
		require.NoError(t, e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss2", "t", "c", "h", now, now.Add(-time.Minute)))
		got, err = e.repo.Get(e.ctx, e.tenant, c.ID)
		require.NoError(t, err)
		require.Equal(t, "boss2", got.ReviewerID)
	})
}

func TestContributionRepositoryConcurrentApprovalHasOneWinner(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		c := e.submit("alice", "a")
		now := time.Now().UTC()

		const racers = 8
		var wins, losses atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := e.repo.ClaimApproval(e.ctx, e.tenant, c.ID, "boss", "t", "c", "h", now, now.Add(-time.Minute))
				switch err {
				case nil:
					wins.Add(1)
				case types.ErrContributionInvalidState:
					losses.Add(1)
				default:
					t.Errorf("unexpected error: %v", err)
				}
			}()
		}
		wg.Wait()
		require.EqualValues(t, 1, wins.Load())
		require.EqualValues(t, racers-1, losses.Load())
	})
}

func TestContributionRepositoryReject(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		c := e.submit("alice", "a")
		require.NoError(t, e.repo.Reject(e.ctx, e.tenant, c.ID, "boss", "not accurate", time.Now()))
		got, err := e.repo.Get(e.ctx, e.tenant, c.ID)
		require.NoError(t, err)
		require.Equal(t, types.ContributionStatusRejected, got.Status)
		require.Equal(t, "not accurate", got.ReviewNote)
		require.Equal(t, "boss", got.ReviewerID)
		require.ErrorIs(t, e.repo.Reject(e.ctx, e.tenant, c.ID, "boss", "", time.Now()), types.ErrContributionInvalidState)
	})
}

func TestContributionRepositorySettingsUpsert(t *testing.T) {
	onContributionDBs(t, func(e *contributionTestEnv) {
		got, err := e.repo.GetSettings(e.ctx, e.tenant)
		require.NoError(t, err)
		require.Nil(t, got)

		require.NoError(t, e.repo.SaveSettings(e.ctx, &types.ContributionSettings{TenantID: e.tenant, TargetKBID: "kb-1", UpdatedBy: "boss", UpdatedAt: time.Now().UTC()}))
		require.NoError(t, e.repo.SaveSettings(e.ctx, &types.ContributionSettings{TenantID: e.tenant, TargetKBID: "kb-2", UpdatedBy: "boss", UpdatedAt: time.Now().UTC()}))
		got, err = e.repo.GetSettings(e.ctx, e.tenant)
		require.NoError(t, err)
		require.Equal(t, "kb-2", got.TargetKBID)

		other, err := e.repo.GetSettings(e.ctx, e.other)
		require.NoError(t, err)
		require.Nil(t, other)
	})
}
