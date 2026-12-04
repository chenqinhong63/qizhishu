package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// Contribution flow: an employee proposes content, an administrator approves
// it, and approval writes it into the workspace's target knowledge base and
// indexes it. Persistence rules (tenant isolation, atomic transitions) live in
// the repository; this layer owns validation, limits and the approval
// side effects.

const (
	contributionDerivedTitleMaxRunes = 60
	contributionPersistTimeout       = 15 * time.Second
)

type contributionService struct {
	repo      interfaces.ContributionRepository
	kbs       interfaces.KnowledgeBaseService
	knowledge interfaces.KnowledgeService
	users     interfaces.UserService
	now       func() time.Time
}

// NewContributionService wires the contribution service. users only supplies
// the display name stored with a submission and may be nil.
func NewContributionService(
	repo interfaces.ContributionRepository,
	kbs interfaces.KnowledgeBaseService,
	knowledge interfaces.KnowledgeService,
	users interfaces.UserService,
) interfaces.ContributionService {
	return &contributionService{repo: repo, kbs: kbs, knowledge: knowledge, users: users, now: time.Now}
}

var _ interfaces.ContributionService = (*contributionService)(nil)

func contributionIdentity(ctx context.Context) (tenantID uint64, userID string, err error) {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || caller.UserID == "" {
		return 0, "", apperrors.NewUnauthorizedError("authentication required")
	}
	return caller.TenantID, caller.UserID, nil
}

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

func (s *contributionService) Config(ctx context.Context) (*types.ContributionConfig, error) {
	tenantID, _, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	cfg := &types.ContributionConfig{
		MaxPending:    types.ContributionMaxPendingPerUser,
		MaxContentLen: types.ContributionContentMaxRunes,
	}
	settings, err := s.repo.GetSettings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if settings == nil || settings.TargetKBID == "" {
		return cfg, nil
	}
	cfg.Enabled = true
	// Which knowledge base it is, is for people who can see knowledge bases.
	if types.CallerFromContext(ctx).Role.HasPermission(types.TenantRoleViewer) {
		cfg.TargetKBID = settings.TargetKBID
		if kb, err := s.kbs.GetKnowledgeBaseByID(ctx, settings.TargetKBID); err == nil && kb != nil && kb.TenantID == tenantID {
			cfg.TargetKBName = kb.Name
		}
	}
	if types.CallerFromContext(ctx).Role.HasPermission(types.TenantRoleAdmin) {
		if n, err := s.repo.Count(ctx, tenantID, "", types.ContributionStatusPending); err == nil {
			cfg.PendingCount = n
		}
	}
	return cfg, nil
}

func (s *contributionService) SetTargetKB(ctx context.Context, kbID string) (*types.ContributionConfig, error) {
	tenantID, userID, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	kbID = strings.TrimSpace(kbID)
	if kbID != "" {
		if _, err := s.targetKB(ctx, tenantID, kbID); err != nil {
			return nil, err
		}
	}
	if err := s.repo.SaveSettings(ctx, &types.ContributionSettings{
		TenantID:   tenantID,
		TargetKBID: kbID,
		UpdatedBy:  userID,
		UpdatedAt:  s.now().UTC(),
	}); err != nil {
		return nil, err
	}
	return s.Config(ctx)
}

// targetKB validates a knowledge base as the destination of approved content.
func (s *contributionService) targetKB(ctx context.Context, tenantID uint64, kbID string) (*types.KnowledgeBase, error) {
	kb, err := s.kbs.GetKnowledgeBaseByID(ctx, kbID)
	if err != nil {
		if errors.Is(err, repository.ErrKnowledgeBaseNotFound) {
			return nil, apperrors.NewNotFoundError("knowledge base not found")
		}
		return nil, err
	}
	// The lookup is not tenant-scoped (shared knowledge bases rely on it), so
	// the owner is checked here: content never lands in another workspace.
	if kb == nil || kb.ID == "" || kb.TenantID != tenantID {
		return nil, apperrors.NewNotFoundError("knowledge base not found")
	}
	if kb.Type != types.KnowledgeBaseTypeDocument {
		return nil, apperrors.NewBadRequestError("contributions can only go into a document knowledge base")
	}
	if err := access.RequireKBWrite(ctx, kb); err != nil {
		return nil, apperrors.NewForbiddenError("无权修改该知识库")
	}
	if kb.IndexingStrategy.VectorEnabled && strings.TrimSpace(kb.EmbeddingModelID) == "" {
		return nil, apperrors.NewBadRequestError("the knowledge base has no embedding model configured, so approved content could not be searched; choose another knowledge base")
	}
	return kb, nil
}

// ---------------------------------------------------------------------------
// Submitting
// ---------------------------------------------------------------------------

// contributionBody validates and normalises a title and content pair.
func contributionBody(title, content string) (cleanTitle, cleanContent string, err error) {
	cleanContent = strings.TrimSpace(secutils.CleanMarkdown(content))
	if cleanContent == "" {
		return "", "", fmt.Errorf("%w: content is required", types.ErrContributionInvalidInput)
	}
	if utf8.RuneCountInString(cleanContent) > types.ContributionContentMaxRunes {
		return "", "", fmt.Errorf("%w: content is longer than %d characters",
			types.ErrContributionInvalidInput, types.ContributionContentMaxRunes)
	}
	if !utf8.ValidString(cleanContent) {
		return "", "", fmt.Errorf("%w: content is not valid text", types.ErrContributionInvalidInput)
	}

	title = strings.TrimSpace(title)
	if title == "" {
		title = deriveContributionTitle(cleanContent)
	}
	safe, ok := secutils.ValidateInput(title)
	if !ok {
		return "", "", fmt.Errorf("%w: the title contains characters that are not allowed", types.ErrContributionInvalidInput)
	}
	if utf8.RuneCountInString(safe) > types.ContributionTitleMaxRunes {
		return "", "", fmt.Errorf("%w: title is longer than %d characters",
			types.ErrContributionInvalidInput, types.ContributionTitleMaxRunes)
	}
	return safe, cleanContent, nil
}

// deriveContributionTitle takes the first meaningful line of the content.
func deriveContributionTitle(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#>*-` "))
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > contributionDerivedTitleMaxRunes {
			line = string(r[:contributionDerivedTitleMaxRunes]) + "…"
		}
		return line
	}
	return "Contribution"
}

func contributionHash(title, content string) string {
	sum := sha256.Sum256([]byte(title + "\n" + content))
	return hex.EncodeToString(sum[:])
}

func (s *contributionService) Submit(ctx context.Context, req *types.SubmitContributionRequest) (*types.Contribution, error) {
	tenantID, userID, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("%w: request body is required", types.ErrContributionInvalidInput)
	}
	settings, err := s.repo.GetSettings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if settings == nil || settings.TargetKBID == "" {
		return nil, types.ErrContributionDisabled
	}
	title, content, err := contributionBody(req.Title, req.Content)
	if err != nil {
		return nil, err
	}

	pending, err := s.repo.Count(ctx, tenantID, userID, types.ContributionStatusPending)
	if err != nil {
		return nil, err
	}
	if pending >= types.ContributionMaxPendingPerUser {
		return nil, types.ErrContributionTooManyPending
	}
	hash := contributionHash(title, content)
	dup, err := s.repo.HasPendingWithHash(ctx, tenantID, userID, hash)
	if err != nil {
		return nil, err
	}
	if dup {
		return nil, types.ErrContributionDuplicate
	}

	now := s.now().UTC()
	c := &types.Contribution{
		ID:              uuid.NewString(),
		TenantID:        tenantID,
		SubmitterID:     userID,
		SubmitterName:   s.submitterName(ctx, userID, req.SubmitterName),
		Title:           title,
		Content:         content,
		ContentHash:     hash,
		SourceSessionID: clampContributionRef(req.SourceSessionID),
		SourceMessageID: clampContributionRef(req.SourceMessageID),
		Status:          types.ContributionStatusPending,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.repo.Create(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func clampContributionRef(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 36 {
		return ""
	}
	return v
}

// submitterName prefers the workspace user's name and falls back to the name a
// trusted caller supplied for a submitter that is not a workspace user.
func (s *contributionService) submitterName(ctx context.Context, userID, supplied string) string {
	if name := s.displayName(ctx, userID); name != "" {
		return name
	}
	name := strings.TrimSpace(supplied)
	if r := []rune(name); len(r) > 128 {
		name = string(r[:128])
	}
	return name
}

func (s *contributionService) displayName(ctx context.Context, userID string) string {
	if s.users == nil {
		return ""
	}
	u, err := s.users.GetUserByID(ctx, userID)
	if err != nil || u == nil {
		return ""
	}
	name := strings.TrimSpace(u.Username)
	if r := []rune(name); len(r) > 128 {
		name = string(r[:128])
	}
	return name
}

func (s *contributionService) ListMine(ctx context.Context, filter *types.ContributionListFilter) (*types.ContributionListResult, error) {
	tenantID, userID, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx, tenantID, userID, normalizeContributionFilter(filter))
}

func (s *contributionService) Withdraw(ctx context.Context, id string) (*types.Contribution, error) {
	tenantID, userID, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	// Somebody else's contribution is indistinguishable from a missing one.
	if c.SubmitterID != userID {
		return nil, types.ErrContributionNotFound
	}
	if err := s.repo.Withdraw(ctx, tenantID, id, userID, s.now()); err != nil {
		return nil, err
	}
	return s.repo.Get(ctx, tenantID, id)
}

// ---------------------------------------------------------------------------
// Reviewing
// ---------------------------------------------------------------------------

func normalizeContributionFilter(f *types.ContributionListFilter) *types.ContributionListFilter {
	out := &types.ContributionListFilter{}
	if f != nil {
		*out = *f
	}
	if out.Status != "" && !out.Status.IsValid() {
		out.Status = ""
	}
	return out
}

func (s *contributionService) List(ctx context.Context, filter *types.ContributionListFilter) (*types.ContributionListResult, error) {
	tenantID, _, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx, tenantID, "", normalizeContributionFilter(filter))
}

func (s *contributionService) PendingCount(ctx context.Context) (int64, error) {
	tenantID, _, err := contributionIdentity(ctx)
	if err != nil {
		return 0, err
	}
	return s.repo.Count(ctx, tenantID, "", types.ContributionStatusPending)
}

func contributionDetached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), contributionPersistTimeout)
}

func (s *contributionService) Approve(
	ctx context.Context, id string, edits *types.ReviewContributionRequest,
) (*types.Contribution, error) {
	tenantID, reviewerID, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	// Approving twice is not an error: the document already exists.
	if c.Status == types.ContributionStatusApproved && c.KnowledgeID != "" {
		return c, nil
	}

	settings, err := s.repo.GetSettings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if settings == nil || settings.TargetKBID == "" {
		return nil, types.ErrContributionDisabled
	}
	kb, err := s.targetKB(ctx, tenantID, settings.TargetKBID)
	if err != nil {
		return nil, err
	}

	title, content := c.Title, c.Content
	if edits != nil {
		if strings.TrimSpace(edits.Title) != "" {
			title = edits.Title
		}
		if strings.TrimSpace(edits.Content) != "" {
			content = edits.Content
		}
	}
	title, content, err = contributionBody(title, content)
	if err != nil {
		return nil, err
	}

	now := s.now()
	if err := s.repo.ClaimApproval(ctx, tenantID, id, reviewerID, title, content,
		contributionHash(title, content), now, now.Add(-types.ContributionApprovalStaleAfter)); err != nil {
		if errors.Is(err, types.ErrContributionInvalidState) {
			// A concurrent approval may have finished while we were checking.
			if cur, gerr := s.repo.Get(ctx, tenantID, id); gerr == nil &&
				cur.Status == types.ContributionStatusApproved && cur.KnowledgeID != "" {
				return cur, nil
			}
		}
		return nil, err
	}
	c.Title, c.Content, c.ReviewerID = title, content, reviewerID

	if err := s.publish(ctx, kb, c); err != nil {
		dctx, cancel := contributionDetached(ctx)
		defer cancel()
		if rerr := s.repo.ReleaseApproval(dctx, tenantID, id, s.now()); rerr != nil {
			logger.Warnf(ctx, "contribution %s: could not return to pending after a failed approval: %v", id, rerr)
		}
		return nil, err
	}
	return s.repo.Get(ctx, tenantID, id)
}

// publish creates the document, records the pointer, then indexes it. On any
// failure the draft is removed so a retry starts clean.
func (s *contributionService) publish(ctx context.Context, kb *types.KnowledgeBase, c *types.Contribution) error {
	created, err := s.knowledge.CreateKnowledgeFromManual(ctx, kb.ID, &types.ManualKnowledgePayload{
		Title:   c.Title,
		Content: c.Content,
		Status:  types.ManualKnowledgeStatusDraft,
		Channel: types.ContributionKnowledgeChannel,
	}, types.ContributionKnowledgeChannel)
	if err != nil {
		return err
	}
	if created == nil || created.ID == "" {
		return errors.New("the knowledge service returned no document")
	}

	discard := func() {
		dctx, cancel := contributionDetached(ctx)
		defer cancel()
		if derr := s.knowledge.DeleteKnowledge(dctx, created.ID); derr != nil {
			logger.Warnf(ctx, "contribution %s: draft %s could not be removed: %v", c.ID, created.ID, derr)
		}
	}

	// Recorded before publishing: once the indexing task runs it rewrites the
	// row, and from here the contribution always knows its document.
	if err := s.repo.CompleteApproval(ctx, c.TenantID, c.ID, kb.ID, created.ID, s.now()); err != nil {
		discard()
		return err
	}

	metadata, err := contributionKnowledgeMetadata(c)
	if err != nil {
		discard()
		return err
	}
	if err := s.knowledge.UpdateKnowledge(ctx, &types.Knowledge{ID: created.ID, CustomMetadata: metadata}); err != nil {
		discard()
		return err
	}
	if _, err := s.knowledge.UpdateManualKnowledge(ctx, created.ID, &types.ManualKnowledgePayload{
		Title:   c.Title,
		Content: c.Content,
		Status:  types.ManualKnowledgeStatusPublish,
		Channel: types.ContributionKnowledgeChannel,
	}); err != nil {
		discard()
		return err
	}
	return nil
}

func contributionKnowledgeMetadata(c *types.Contribution) (types.JSON, error) {
	md := map[string]any{
		"source_type":     types.ContributionKnowledgeSourceType,
		"contribution_id": c.ID,
		"submitter_id":    c.SubmitterID,
		"reviewer_id":     c.ReviewerID,
		"submitted_at":    c.CreatedAt.UTC().Format(time.RFC3339),
	}
	if c.SubmitterName != "" {
		md["submitter_name"] = c.SubmitterName
	}
	if c.SourceSessionID != "" {
		md["source_session_id"] = c.SourceSessionID
	}
	b, err := json.Marshal(md)
	if err != nil {
		return nil, fmt.Errorf("encode custom metadata: %w", err)
	}
	return types.JSON(b), nil
}

func (s *contributionService) Reject(
	ctx context.Context, id string, req *types.ReviewContributionRequest,
) (*types.Contribution, error) {
	tenantID, reviewerID, err := contributionIdentity(ctx)
	if err != nil {
		return nil, err
	}
	note := ""
	if req != nil {
		note = strings.TrimSpace(req.Note)
	}
	if utf8.RuneCountInString(note) > types.ContributionReviewNoteMaxRunes {
		return nil, fmt.Errorf("%w: the note is longer than %d characters",
			types.ErrContributionInvalidInput, types.ContributionReviewNoteMaxRunes)
	}
	if err := s.repo.Reject(ctx, tenantID, id, reviewerID, note, s.now()); err != nil {
		if errors.Is(err, types.ErrContributionInvalidState) {
			if cur, gerr := s.repo.Get(ctx, tenantID, id); gerr == nil && cur.Status == types.ContributionStatusRejected {
				return cur, nil
			}
		}
		return nil, err
	}
	return s.repo.Get(ctx, tenantID, id)
}
