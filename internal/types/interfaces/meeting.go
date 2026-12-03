package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// MeetingRepository persists meetings and their action items and risks.
//
// Isolation contract: every method takes tenantID and must add
// "tenant_id = ?" to every statement. A row owned by another tenant behaves
// exactly like a missing row (ErrMeetingNotFound), so cross-tenant existence is
// never revealed. tenantID comes from the authenticated context, never from the
// request body.
//
// Concurrency contract: every state transition is one conditional UPDATE (or a
// transaction with a conditional UPDATE) whose WHERE clause names the allowed
// source states. When it matches no row the repository distinguishes "meeting
// missing" (ErrMeetingNotFound) from "state forbids it" (ErrMeetingInvalidState
// or the more specific sentinel) with a follow-up read.
type MeetingRepository interface {
	// CreateMeeting inserts a meeting. The caller sets TenantID and CreatedBy.
	CreateMeeting(ctx context.Context, m *types.Meeting) error

	// GetMeeting returns the meeting row including raw_transcript but without
	// children.
	GetMeeting(ctx context.Context, tenantID uint64, id string) (*types.Meeting, error)

	// GetMeetingDetail returns GetMeeting plus ActionItems and Risks ordered by
	// sort_order. Both slices are non-nil so they serialise as [] not null.
	GetMeetingDetail(ctx context.Context, tenantID uint64, id string) (*types.Meeting, error)

	// ListMeetings returns one page of the list view plus the unpaged total. It
	// never loads raw_transcript or raw_ai_output and fills the three counters
	// with grouped queries, not one query per row. UnassignedActionCount counts
	// action items whose assignee_status is not "assigned" (unassigned and
	// ambiguous); RiskCount counts every meeting_risks row (risks, disputes and
	// open questions). Order: meeting_date, created_at, id, all descending.
	ListMeetings(ctx context.Context, tenantID uint64, filter *types.MeetingListFilter) ([]*types.MeetingListItem, int64, error)

	// UpdateMeetingContent writes title, date, dimensions, participants,
	// raw_transcript (with hash and length), summary, discussions, conclusions
	// and updated_by. It only matches a meeting whose status is draft, generated
	// or failed (types.Meeting.CanEditContent); otherwise ErrMeetingInvalidState.
	UpdateMeetingContent(ctx context.Context, m *types.Meeting) error

	// DeleteMeeting soft-deletes the meeting and its action items and risks in
	// one transaction.
	DeleteMeeting(ctx context.Context, tenantID uint64, id string) error

	// BeginGeneration atomically moves the meeting into generating, increments
	// generation_version, stores model_id, stamps generation_started_at and
	// clears generation_error, then returns the updated row. It matches only
	// draft/generated/failed meetings, or generating ones whose
	// generation_started_at is before start.StaleBefore. A fresh generating
	// meeting yields ErrMeetingGenerating; confirmed/archived ones yield
	// ErrMeetingInvalidState.
	BeginGeneration(ctx context.Context, start *types.MeetingGenerationStart) (*types.Meeting, error)

	// SetGenerationTaskID records the queue task id, only while the meeting is
	// still generating at version. The task id is deterministic
	// (types.MeetingExtractTaskID), so the service should call this BEFORE
	// enqueueing: a worker that finishes first would otherwise make this call
	// return ErrMeetingStaleGeneration.
	SetGenerationTaskID(ctx context.Context, tenantID uint64, id string, version int, taskID string) error

	// ApplyGeneration is the worker's single write. In one transaction it
	// re-checks status = generating and generation_version = result's version,
	// soft-deletes the previous action items and risks, inserts the new ones
	// (sort_order 1..n in slice order), and sets summary, discussions,
	// conclusions, raw_ai_output, model_id, generated_at and status = generated.
	// A mismatch returns ErrMeetingStaleGeneration and changes nothing.
	ApplyGeneration(ctx context.Context, result *types.MeetingGenerationResult) error

	// FailGeneration moves a generating meeting at version to failed and stores
	// the reason. It is a no-op returning ErrMeetingStaleGeneration when the
	// meeting has moved on, so a late failure cannot clobber a newer run.
	FailGeneration(ctx context.Context, tenantID uint64, id string, version int, reason string) error

	// HasManualEdits reports whether any live action item or risk was edited by
	// a human (is_edited) or added by one (source = manual). Meeting-level text
	// has no flag in the schema; the service compares it with raw_ai_output.
	HasManualEdits(ctx context.Context, tenantID uint64, meetingID string) (bool, error)

	// ConfirmMeeting moves generated -> confirmed and stamps confirmed_by/at.
	ConfirmMeeting(ctx context.Context, tenantID uint64, id, userID string, at time.Time) error

	// UnconfirmMeeting moves confirmed or archived -> generated, clears
	// confirmed_by/at and resets archive_status to not_archived.
	// archived_kb_id and archived_knowledge_id are kept so a later archive
	// updates the same knowledge document. A fresh archive run in progress
	// yields ErrMeetingArchiving, so CompleteArchive can never land on a
	// meeting that is no longer confirmed.
	UnconfirmMeeting(ctx context.Context, tenantID uint64, id, userID string) error

	// BeginArchive moves archive_status to archiving for a confirmed meeting,
	// clears archive_error and returns the row. It also matches an archiving
	// meeting whose updated_at is before staleBefore. A fresh archiving meeting
	// yields ErrMeetingArchiving; a meeting that is not confirmed yields
	// ErrMeetingNotConfirmed.
	BeginArchive(ctx context.Context, tenantID uint64, id, userID string, staleBefore time.Time) (*types.Meeting, error)

	// SetArchiveTarget records the knowledge base and document an archive run
	// has written to, while the run is still in progress (status confirmed,
	// archive_status archiving; anything else is ErrMeetingInvalidState or
	// ErrMeetingNotFound). The service calls it right after creating the
	// document, so a run that fails or dies afterwards is retried against the
	// same document instead of creating a second one. It also refreshes
	// updated_at, the heartbeat of a running archive.
	SetArchiveTarget(ctx context.Context, tenantID uint64, id, kbID, knowledgeID string) error

	// CompleteArchive records the knowledge document and sets
	// archive_status = archived and status = archived.
	CompleteArchive(ctx context.Context, c *types.MeetingArchiveCompletion) error

	// FailArchive sets archive_status = failed and stores the reason. status
	// stays confirmed so the user can retry.
	FailArchive(ctx context.Context, tenantID uint64, id, reason string) error

	// Child writes (create, update, delete of action items and risks) succeed
	// only while the meeting is editable (types.Meeting.CanEditContent). The
	// check and the write are serialised on the meeting row, so an edit cannot
	// slip in between a status change; a locked meeting yields
	// ErrMeetingInvalidState, a missing one ErrMeetingNotFound. Every child
	// write also touches the meeting's updated_at.
	//
	// Action items. A SortOrder of 0 on create means "append" (max + 1).
	ListActionItems(ctx context.Context, tenantID uint64, meetingID string) ([]*types.MeetingActionItem, error)
	GetActionItem(ctx context.Context, tenantID uint64, meetingID, itemID string) (*types.MeetingActionItem, error)
	CreateActionItem(ctx context.Context, item *types.MeetingActionItem) error
	UpdateActionItem(ctx context.Context, item *types.MeetingActionItem) error
	DeleteActionItem(ctx context.Context, tenantID uint64, meetingID, itemID string) error
	// UpdateActionItemProgress changes only the execution status of one action
	// item and marks it edited. It is the single child write that is allowed
	// while the meeting is confirmed or archived; a generating meeting yields
	// ErrMeetingInvalidState, a missing item ErrMeetingActionItemNotFound.
	UpdateActionItemProgress(ctx context.Context, tenantID uint64, meetingID, itemID string, status types.MeetingActionStatus) error

	// Risks, disputes and open questions. A SortOrder of 0 on create means
	// "append" (max + 1).
	ListRisks(ctx context.Context, tenantID uint64, meetingID string) ([]*types.MeetingRisk, error)
	GetRisk(ctx context.Context, tenantID uint64, meetingID, riskID string) (*types.MeetingRisk, error)
	CreateRisk(ctx context.Context, risk *types.MeetingRisk) error
	UpdateRisk(ctx context.Context, risk *types.MeetingRisk) error
	DeleteRisk(ctx context.Context, tenantID uint64, meetingID, riskID string) error
}

// MeetingService is the business layer behind the meeting REST API and the
// meeting extraction worker. Tenant and user come from ctx
// (types.TenantIDContextKey, types.UserIDContextKey), never from arguments.
//
// Each method corresponds to one endpoint of
// docs/customization/specs/meeting-mvp-api.md; the sentinel errors in
// internal/types/meeting.go carry the HTTP mapping.
type MeetingService interface {
	CreateMeeting(ctx context.Context, req *types.CreateMeetingRequest) (*types.Meeting, error)
	ListMeetings(ctx context.Context, filter *types.MeetingListFilter) (*types.MeetingListResult, error)
	GetMeeting(ctx context.Context, id string) (*types.Meeting, error)
	UpdateMeeting(ctx context.Context, id string, req *types.UpdateMeetingRequest) (*types.Meeting, error)
	DeleteMeeting(ctx context.Context, id string) error

	// GenerateMeeting validates the transcript, claims the generation through
	// MeetingRepository.BeginGeneration and enqueues types.TypeMeetingExtract.
	GenerateMeeting(ctx context.Context, id string, req *types.GenerateMeetingRequest) (*types.GenerateMeetingResult, error)

	CreateActionItem(ctx context.Context, meetingID string, patch *types.MeetingActionItemPatch) (*types.MeetingActionItem, error)
	UpdateActionItem(ctx context.Context, meetingID, itemID string, patch *types.MeetingActionItemPatch) (*types.MeetingActionItem, error)
	DeleteActionItem(ctx context.Context, meetingID, itemID string) error

	CreateRisk(ctx context.Context, meetingID string, patch *types.MeetingRiskPatch) (*types.MeetingRisk, error)
	UpdateRisk(ctx context.Context, meetingID, riskID string, patch *types.MeetingRiskPatch) (*types.MeetingRisk, error)
	DeleteRisk(ctx context.Context, meetingID, riskID string) error

	ConfirmMeeting(ctx context.Context, id string, req *types.ConfirmMeetingRequest) (*types.ConfirmMeetingResult, error)
	UnconfirmMeeting(ctx context.Context, id string) (*types.Meeting, error)

	// ArchiveMeeting renders the confirmed minutes to Markdown and writes them
	// to the target knowledge base through KnowledgeService.
	ArchiveMeeting(ctx context.Context, id string, req *types.ArchiveMeetingRequest) (*types.ArchiveMeetingResult, error)

	// RunExtraction is the worker entry point behind the asynq handler. Returning
	// an error makes asynq retry; wrap it with asynq.SkipRetry (in the task
	// handler, not here) for failures that retrying cannot fix.
	RunExtraction(ctx context.Context, payload *types.MeetingExtractPayload) error

	// MarkExtractionFailed is the dead-letter callback: it flips a meeting that
	// exhausted its retries from generating to failed so it never stays stuck.
	MarkExtractionFailed(ctx context.Context, payload *types.MeetingExtractPayload, reason string) error
}
