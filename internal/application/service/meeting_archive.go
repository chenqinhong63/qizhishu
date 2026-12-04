package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// Archiving a confirmed meeting into a knowledge base.
//
// The knowledge document is written through the regular KnowledgeService, so
// chunking, embedding and hybrid indexing need no meeting-specific code and a
// question asked in chat retrieves the minutes like any other document.
//
// Two-phase state handling (meeting-mvp-architecture.md section 3.3):
//
//  1. BeginArchive claims the run with one conditional UPDATE, so concurrent
//     archives have exactly one winner and never touch the knowledge base twice;
//  2. the knowledge base is orchestrated outside any database transaction;
//  3. CompleteArchive records the result, or FailArchive records the reason and
//     leaves status = confirmed so the user can simply retry.
//
// Idempotency: the document id is written to the meeting (SetArchiveTarget)
// the moment the document exists. A retry, a run that died half way and a
// re-archive after the minutes were edited therefore all update that same
// document; a second document is only created when the first one is gone.
//
// Authorization: the caller's write access to the target knowledge base is a
// grant that the HTTP layer resolves from the request (access.KBAccess) and
// carries in ctx. This service never mints one; it only requires it
// (access.RequireKBWrite), so a handler that forgets the check fails closed.

// meetingArchiveStage names the step that failed, for the audit trail and the
// reason shown to the user.
type meetingArchiveStage string

const (
	meetingStageLoad     meetingArchiveStage = "load"
	meetingStageTags     meetingArchiveStage = "tags"
	meetingStageCreate   meetingArchiveStage = "create_document"
	meetingStageRecord   meetingArchiveStage = "record_target"
	meetingStageMetadata meetingArchiveStage = "metadata"
	meetingStageFolder   meetingArchiveStage = "folder"
	meetingStagePublish  meetingArchiveStage = "publish"
	meetingStageComplete meetingArchiveStage = "complete"
)

func (s meetingArchiveStage) label() string {
	switch s {
	case meetingStageLoad:
		return "读取会议纪要"
	case meetingStageTags:
		return "处理标签"
	case meetingStageCreate:
		return "创建知识文档"
	case meetingStageRecord:
		return "记录归档目标"
	case meetingStageMetadata:
		return "写入文档元数据"
	case meetingStageFolder:
		return "移动到文件夹"
	case meetingStagePublish:
		return "发布并建立索引"
	case meetingStageComplete:
		return "保存归档状态"
	}
	return string(s)
}

// meetingArchiveOutcome is what a successful orchestration produced.
type meetingArchiveOutcome struct {
	knowledgeID string
	previousID  string // an earlier document that this archive replaced, if any
	created     bool
	tagNames    []string
	contentLen  int
}

func (s *meetingService) ArchiveMeeting(
	ctx context.Context,
	id string,
	req *types.ArchiveMeetingRequest,
) (*types.ArchiveMeetingResult, error) {
	tenantID, userID, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("%w: request body is required", types.ErrMeetingInvalidInput)
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if s.kbs == nil || s.knowledge == nil || s.tags == nil {
		return nil, apperrors.NewServiceUnavailableError("meeting archive is not available")
	}

	// Gate first: an unconfirmed meeting is refused without probing the
	// knowledge base and without ever creating a document.
	m, err := s.repo.GetMeeting(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if err := meetingArchiveGate(m, s.now()); err != nil {
		return nil, err
	}

	// A target that is missing, foreign, of the wrong type or not writable is
	// the caller's mistake, not an archive failure: the meeting stays as it is.
	kb, err := s.archiveTargetKB(ctx, tenantID, req.KnowledgeBaseID)
	if err != nil {
		return nil, err
	}

	claimed, err := s.repo.BeginArchive(ctx, tenantID, id, userID, s.now().Add(-types.MeetingArchiveStaleAfter))
	if err != nil {
		return nil, err
	}

	out, stage, err := s.orchestrateArchive(ctx, tenantID, claimed, kb, req)
	if err != nil {
		s.failArchive(ctx, tenantID, id, kb.ID, claimed.ArchivedKnowledgeID, stage, err)
		return nil, err
	}

	archivedAt := s.now().UTC()
	if err := s.repo.CompleteArchive(ctx, &types.MeetingArchiveCompletion{
		TenantID:        tenantID,
		MeetingID:       id,
		KnowledgeBaseID: kb.ID,
		KnowledgeID:     out.knowledgeID,
		ArchivedAt:      archivedAt,
	}); err != nil {
		s.failArchive(ctx, tenantID, id, kb.ID, out.knowledgeID, meetingStageComplete, err)
		return nil, err
	}

	details := map[string]any{
		"knowledge_base_id": kb.ID,
		"knowledge_id":      out.knowledgeID,
		"created":           out.created,
		"tag_count":         len(out.tagNames),
		"content_runes":     out.contentLen,
	}
	if out.previousID != "" {
		details["previous_knowledge_id"] = out.previousID
	}
	s.record(ctx, tenantID, id, types.AuditActionMeetingArchived, types.AuditOutcomeSuccess, "meeting", id, details)
	return &types.ArchiveMeetingResult{
		MeetingID:           id,
		Status:              types.MeetingStatusArchived,
		ArchiveStatus:       types.MeetingArchiveArchived,
		ArchivedKBID:        kb.ID,
		ArchivedKnowledgeID: out.knowledgeID,
		ArchivedAt:          archivedAt,
		TagsAttached:        out.tagNames,
	}, nil
}

// meetingArchiveGate refuses every meeting that is not a confirmed one without
// an archive run in progress. It mirrors BeginArchive so the caller gets the
// same answer before and after the claim; the claim remains the authority.
func meetingArchiveGate(m *types.Meeting, now time.Time) error {
	if m.CanArchive(now) {
		return nil
	}
	switch {
	case m.Status == types.MeetingStatusArchived:
		return fmt.Errorf("%w: the meeting is already archived; withdraw the confirmation, edit and confirm it again to update the document",
			types.ErrMeetingInvalidState)
	case m.Status == types.MeetingStatusConfirmed:
		return types.ErrMeetingArchiving
	}
	return types.ErrMeetingNotConfirmed
}

// archiveTargetKB resolves and vets the target knowledge base. Every refusal
// reads the same for a foreign and a missing knowledge base, so another
// workspace's ids are never confirmed.
func (s *meetingService) archiveTargetKB(
	ctx context.Context,
	tenantID uint64,
	kbID string,
) (*types.KnowledgeBase, error) {
	kb, err := s.kbs.GetKnowledgeBaseByID(ctx, kbID)
	if err != nil {
		if errors.Is(err, repository.ErrKnowledgeBaseNotFound) {
			return nil, apperrors.NewNotFoundError("knowledge base not found")
		}
		return nil, err
	}
	// The repository lookup behind GetKnowledgeBaseByID is not tenant-scoped
	// (shared knowledge bases rely on it), so the owner is checked here. A KB
	// shared in from another workspace is not an archive target in this
	// version: the meeting, its tags and its document would straddle two
	// workspaces.
	if kb == nil || kb.ID == "" || kb.TenantID != tenantID {
		return nil, apperrors.NewNotFoundError("knowledge base not found")
	}
	if kb.Type != types.KnowledgeBaseTypeDocument {
		return nil, apperrors.NewBadRequestError("meetings can only be archived into a document knowledge base")
	}
	if err := access.RequireKBWrite(ctx, kb); err != nil {
		return nil, apperrors.NewForbiddenError("无权修改该知识库")
	}
	// A vector-indexed knowledge base without an embedding model cannot index
	// anything: the document would be created, fail parsing and stay disabled
	// while the meeting reported "archived". Found in the T10 acceptance run, so
	// it is refused up front, before any state changes. A knowledge base with
	// vector indexing switched off needs no embedding model.
	if kb.IndexingStrategy.VectorEnabled && strings.TrimSpace(kb.EmbeddingModelID) == "" {
		return nil, apperrors.NewBadRequestError("the knowledge base has no embedding model configured, so archived minutes could not be searched; choose another knowledge base")
	}
	return kb, nil
}

// failArchive records the failure and keeps the meeting confirmed. It runs on
// a detached context: the usual cause of a failure is a cancelled or timed-out
// request, and the state must still leave "archiving".
func (s *meetingService) failArchive(
	ctx context.Context,
	tenantID uint64,
	id, kbID, knowledgeID string,
	stage meetingArchiveStage,
	cause error,
) {
	dctx, cancel := meetingDetached(ctx)
	defer cancel()

	logger.Warnf(ctx, "meeting %s archive failed at %s: %v", id, stage, cause)
	reason := "归档到知识库失败（" + stage.label() + "）：" + meetingTrimRunes(strings.TrimSpace(cause.Error()), meetingMaxFailureRunes)
	if err := s.repo.FailArchive(dctx, tenantID, id, reason); err != nil {
		logger.Warnf(ctx, "meeting %s: could not record the archive failure: %v", id, err)
	}
	details := map[string]any{"knowledge_base_id": kbID, "stage": string(stage)}
	if knowledgeID != "" {
		details["knowledge_id"] = knowledgeID
	}
	s.record(dctx, tenantID, id, types.AuditActionMeetingArchiveFailed, types.AuditOutcomeFailed, "meeting", id, details)
}

// orchestrateArchive is phase two: everything that touches the knowledge base.
// On failure it reports the stage that broke.
func (s *meetingService) orchestrateArchive(
	ctx context.Context,
	tenantID uint64,
	claimed *types.Meeting,
	kb *types.KnowledgeBase,
	req *types.ArchiveMeetingRequest,
) (*meetingArchiveOutcome, meetingArchiveStage, error) {
	// Rendered from the rows as they are now, after the claim: the confirmed
	// minutes are locked against edits, so this is exactly what the human
	// confirmed (including any manual corrections).
	m, err := s.repo.GetMeetingDetail(ctx, tenantID, claimed.ID)
	if err != nil {
		return nil, meetingStageLoad, err
	}

	tagNames := meetingArchiveTagNames(m, req.ExtraTagNames)
	tagIDs := make([]string, 0, len(tagNames))
	for _, name := range tagNames {
		tag, err := s.findOrCreateTag(ctx, kb.ID, name)
		if err != nil {
			return nil, meetingStageTags, err
		}
		tagIDs = append(tagIDs, tag.ID)
	}

	content := RenderMeetingMarkdown(m)
	title := meetingArchiveTitle(m)
	metadata, err := meetingArchiveMetadata(m)
	if err != nil {
		return nil, meetingStageMetadata, err
	}

	existing, err := s.archivedKnowledge(ctx, m, kb.ID)
	if err != nil {
		return nil, meetingStageLoad, err
	}

	out := &meetingArchiveOutcome{tagNames: tagNames, contentLen: utf8.RuneCountInString(content)}
	if existing == nil {
		// First archive, or the earlier document was deleted or lives in
		// another knowledge base. Created as a draft: nothing is indexed until
		// the metadata is in place, so no indexing task can read a half-built
		// document.
		created, err := s.knowledge.CreateKnowledgeFromManual(ctx, kb.ID, &types.ManualKnowledgePayload{
			Title:   title,
			Content: content,
			Status:  types.ManualKnowledgeStatusDraft,
			TagIDs:  tagIDs,
			Channel: types.MeetingKnowledgeChannel,
		}, types.MeetingKnowledgeChannel)
		if err != nil {
			return nil, meetingStageCreate, err
		}
		if created == nil || created.ID == "" {
			return nil, meetingStageCreate, errors.New("the knowledge service returned no document")
		}
		out.knowledgeID, out.created, out.previousID = created.ID, true, m.ArchivedKnowledgeID

		// From here on every retry updates this document instead of creating
		// another. If the pointer cannot be stored, the fresh draft is
		// withdrawn so no unreachable document is left behind.
		if err := s.repo.SetArchiveTarget(ctx, tenantID, m.ID, kb.ID, created.ID); err != nil {
			dctx, cancel := meetingDetached(ctx)
			if derr := s.knowledge.DeleteKnowledge(dctx, created.ID); derr != nil {
				logger.Warnf(ctx, "meeting %s: orphaned draft %s could not be removed: %v", m.ID, created.ID, derr)
			}
			cancel()
			return nil, meetingStageRecord, err
		}
	} else {
		out.knowledgeID = existing.ID
		if err := s.knowledge.SetKnowledgeTags(ctx, existing.ID, meetingMergeTagIDs(existing.Tags, tagIDs)); err != nil {
			return nil, meetingStageTags, err
		}
	}

	if err := s.knowledge.UpdateKnowledge(ctx, &types.Knowledge{ID: out.knowledgeID, CustomMetadata: metadata}); err != nil {
		return nil, meetingStageMetadata, err
	}

	// Filed before publishing: once the indexing task runs it rewrites the row,
	// and a move done afterwards could race with it.
	if req.FolderPath != "" {
		if _, err := s.knowledge.MoveKnowledgeToFolder(ctx, kb.ID, []string{out.knowledgeID}, req.FolderPath); err != nil {
			return nil, meetingStageFolder, err
		}
	}

	if _, err := s.knowledge.UpdateManualKnowledge(ctx, out.knowledgeID, &types.ManualKnowledgePayload{
		Title:   title,
		Content: content,
		Status:  types.ManualKnowledgeStatusPublish,
		Channel: types.MeetingKnowledgeChannel,
	}); err != nil {
		return nil, meetingStagePublish, err
	}
	return out, "", nil
}

// archivedKnowledge returns the document of an earlier archive when it still
// exists as a manual document in the target knowledge base, otherwise nil.
func (s *meetingService) archivedKnowledge(
	ctx context.Context,
	m *types.Meeting,
	kbID string,
) (*types.Knowledge, error) {
	if m.ArchivedKnowledgeID == "" || m.ArchivedKBID != kbID {
		return nil, nil
	}
	k, err := s.knowledge.GetKnowledgeByID(ctx, m.ArchivedKnowledgeID)
	if err != nil {
		if errors.Is(err, repository.ErrKnowledgeNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if k == nil || k.KnowledgeBaseID != kbID || !k.IsManual() {
		return nil, nil
	}
	return k, nil
}

// findOrCreateTag tolerates the one benign race: another archive creating the
// same tag between the lookup and the insert surfaces as a conflict, and the
// second lookup then finds it.
func (s *meetingService) findOrCreateTag(ctx context.Context, kbID, name string) (*types.KnowledgeTag, error) {
	tag, err := s.tags.FindOrCreateTagByName(ctx, kbID, name)
	var appErr *apperrors.AppError
	if err != nil && errors.As(err, &appErr) && appErr.HTTPCode == http.StatusConflict {
		tag, err = s.tags.FindOrCreateTagByName(ctx, kbID, name)
	}
	if err != nil {
		return nil, err
	}
	if tag == nil || tag.ID == "" {
		return nil, fmt.Errorf("the tag service returned no tag for %q", name)
	}
	return tag, nil
}

// meetingArchiveTagNames lists the tags of an archived meeting in a stable
// order: the type tag, then project, customer and department, then the extras
// the user typed. Duplicates are dropped.
func meetingArchiveTagNames(m *types.Meeting, extra []string) []string {
	names := []string{types.MeetingTagType}
	for _, dim := range []struct{ prefix, value string }{
		{types.MeetingTagProjectPrefix, m.ProjectName},
		{types.MeetingTagCustomerPrefix, m.CustomerName},
		{types.MeetingTagDeptPrefix, m.DepartmentName},
	} {
		if v := strings.TrimSpace(dim.value); v != "" {
			names = append(names, dim.prefix+v)
		}
	}
	names = append(names, extra...)

	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// meetingIsManagedTag reports whether an archive owns a tag: the type tag and
// the project/customer/department tags it derives from the meeting itself.
func meetingIsManagedTag(name string) bool {
	return name == types.MeetingTagType ||
		strings.HasPrefix(name, types.MeetingTagProjectPrefix) ||
		strings.HasPrefix(name, types.MeetingTagCustomerPrefix) ||
		strings.HasPrefix(name, types.MeetingTagDeptPrefix)
}

// meetingMergeTagIDs is the tag set of a re-archived document: whatever a
// person added by hand stays, the tags an archive manages are replaced so a
// renamed project does not leave its old tag behind.
func meetingMergeTagIDs(current []*types.KnowledgeTag, archiveTagIDs []string) []string {
	seen := make(map[string]bool, len(current)+len(archiveTagIDs))
	out := make([]string, 0, len(current)+len(archiveTagIDs))
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, t := range current {
		if t != nil && !meetingIsManagedTag(t.Name) {
			add(t.ID)
		}
	}
	for _, id := range archiveTagIDs {
		add(id)
	}
	return out
}

// meetingArchiveTitle is the document title: the meeting title plus its date,
// so a series of recurring meetings stays distinguishable in the document list
// and in chat citations.
func meetingArchiveTitle(m *types.Meeting) string {
	title := meetingMdOneLine(m.Title)
	if title == "" {
		title = "未命名会议"
	}
	if d := m.MeetingDate.String(); d != "" {
		return title + "（" + d + "）"
	}
	return title
}

// meetingArchiveMetadata is the document's custom_metadata. It carries the
// traceability back to the meeting (meeting_id) and the filter dimensions;
// empty dimensions are left out.
func meetingArchiveMetadata(m *types.Meeting) (types.JSON, error) {
	md := map[string]any{
		"source_type":  types.MeetingKnowledgeSourceType,
		"meeting_id":   m.ID,
		"meeting_date": m.MeetingDate.String(),
	}
	for key, value := range map[string]string{
		"project":      m.ProjectName,
		"customer":     m.CustomerName,
		"department":   m.DepartmentName,
		"confirmed_by": m.ConfirmedBy,
	} {
		if v := strings.TrimSpace(value); v != "" {
			md[key] = v
		}
	}
	b, err := json.Marshal(md)
	if err != nil {
		return nil, fmt.Errorf("encode custom metadata: %w", err)
	}
	return types.JSON(b), nil
}
