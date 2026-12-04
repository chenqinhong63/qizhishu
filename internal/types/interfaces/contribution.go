package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// ContributionRepository persists contributions and the per-tenant target
// knowledge base.
//
// Isolation contract: every method takes tenantID (from the authenticated
// context, never from a request body) and adds "tenant_id = ?" to every
// statement. A row of another tenant behaves like a missing row.
//
// Concurrency contract: every state transition is one conditional UPDATE whose
// WHERE clause names the allowed source states, so two concurrent callers
// cannot both win. When it matches nothing, the repository separates "missing"
// (ErrContributionNotFound) from "state forbids it" (ErrContributionInvalidState)
// with a follow-up read.
type ContributionRepository interface {
	// Create inserts a pending contribution. The caller sets TenantID,
	// SubmitterID and the content fields.
	Create(ctx context.Context, c *types.Contribution) error

	// Get returns one contribution.
	Get(ctx context.Context, tenantID uint64, id string) (*types.Contribution, error)

	// List returns one page, newest first. submitterID empty lists everyone's.
	List(
		ctx context.Context, tenantID uint64, submitterID string, filter *types.ContributionListFilter,
	) (*types.ContributionListResult, error)

	// Count returns how many contributions have the status. submitterID empty
	// counts everyone's.
	Count(ctx context.Context, tenantID uint64, submitterID string, status types.ContributionStatus) (int64, error)

	// HasPendingWithHash reports whether the submitter already has this exact
	// content waiting.
	HasPendingWithHash(ctx context.Context, tenantID uint64, submitterID, hash string) (bool, error)

	// Withdraw moves a pending contribution of the submitter to withdrawn.
	// Somebody else's contribution behaves like a missing one.
	Withdraw(ctx context.Context, tenantID uint64, id, submitterID string, now time.Time) error

	// ClaimApproval takes a pending contribution for approval and stores the
	// final title and content. A claim whose document was never created and
	// that is older than staleBefore can be taken over.
	ClaimApproval(
		ctx context.Context, tenantID uint64, id, reviewerID, title, content, contentHash string,
		now, staleBefore time.Time,
	) error

	// CompleteApproval records the document that was created. It only matches
	// a claimed approval that has no document yet.
	CompleteApproval(ctx context.Context, tenantID uint64, id, kbID, knowledgeID string, now time.Time) error

	// ReleaseApproval returns a claimed approval to pending and forgets its
	// document pointer, after creating or publishing the document failed.
	ReleaseApproval(ctx context.Context, tenantID uint64, id string, now time.Time) error

	// Reject moves a pending contribution to rejected.
	Reject(ctx context.Context, tenantID uint64, id, reviewerID, note string, now time.Time) error

	// GetSettings returns the tenant's settings, or nil when none are stored.
	GetSettings(ctx context.Context, tenantID uint64) (*types.ContributionSettings, error)

	// SaveSettings creates or replaces the tenant's settings.
	SaveSettings(ctx context.Context, s *types.ContributionSettings) error
}

// ContributionService is the business layer of the contribution flow.
//
// Submitting, listing one's own and withdrawing are open to every member that
// can chat. Reviewing and configuring need an administrator; the routes enforce
// that, the service does not repeat it.
type ContributionService interface {
	// Config reports whether submitting is possible and the limits.
	Config(ctx context.Context) (*types.ContributionConfig, error)
	// SetTargetKB chooses the knowledge base approved content goes into. An
	// empty id switches contributions off.
	SetTargetKB(ctx context.Context, kbID string) (*types.ContributionConfig, error)

	// Submit files a new contribution for review.
	Submit(ctx context.Context, req *types.SubmitContributionRequest) (*types.Contribution, error)
	// ListMine lists the caller's own contributions.
	ListMine(ctx context.Context, filter *types.ContributionListFilter) (*types.ContributionListResult, error)
	// Withdraw takes back one of the caller's pending contributions.
	Withdraw(ctx context.Context, id string) (*types.Contribution, error)

	// List lists every contribution of the workspace (reviewers).
	List(ctx context.Context, filter *types.ContributionListFilter) (*types.ContributionListResult, error)
	// PendingCount returns how many contributions wait for review.
	PendingCount(ctx context.Context) (int64, error)
	// Approve publishes the contribution into the target knowledge base,
	// optionally with the reviewer's edits.
	Approve(ctx context.Context, id string, edits *types.ReviewContributionRequest) (*types.Contribution, error)
	// Reject declines the contribution with an optional note.
	Reject(ctx context.Context, id string, req *types.ReviewContributionRequest) (*types.Contribution, error)
}
