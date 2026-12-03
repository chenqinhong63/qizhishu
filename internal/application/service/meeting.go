package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hibiken/asynq"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Meeting business layer: orchestration, state machine guards, queueing and
// audit. All persistence rules (tenant isolation, atomic transitions, version
// fences) live in the repository; the AI call lives in meeting_extract.go.
// Archiving into a knowledge base is meeting_archive.go.

const (
	// meetingExtractMaxRetry is the asynq retry budget of one extraction. Each
	// attempt can cost several model calls, so the default of 25 would burn
	// money on a model that keeps failing; after the budget the dead-letter
	// callback flips the meeting to failed.
	meetingExtractMaxRetry = 2
	// meetingExtractTimeout bounds one attempt. It stays below
	// MeetingGenerationStaleAfter so a running attempt can never outlive the
	// moment a new generate request is allowed to take the meeting over.
	meetingExtractTimeout = types.MeetingGenerationStaleAfter - 30*time.Second
	// meetingPersistTimeout bounds the state write that records a failure; it
	// runs on a detached context because the task context may already be done.
	meetingPersistTimeout = 15 * time.Second

	meetingMaxFailureRunes = 300
	meetingMaxConfirmNote  = 1000
)

// ErrMeetingTaskPermanent marks a RunExtraction failure that retrying cannot
// fix. The meeting has already been moved to failed when it is returned; the
// asynq handler wraps it with asynq.SkipRetry so no further attempt is made.
var ErrMeetingTaskPermanent = errors.New("meeting extraction failed permanently")

var errMeetingNoTenant = errors.New("meeting service: tenant context is required")

// meetingEngine is the part of MeetingExtractor the service needs; tests swap
// it for a fake so no model is ever called.
type meetingEngine interface {
	Extract(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error)
}

// meetingService implements interfaces.MeetingService. The archive step lives
// in meeting_archive.go.
type meetingService struct {
	repo     interfaces.MeetingRepository
	models   interfaces.ModelService
	engine   meetingEngine
	enqueuer interfaces.TaskEnqueuer
	audit    interfaces.AuditLogService
	now      func() time.Time

	// Collaborators of the archive step.
	kbs       interfaces.KnowledgeBaseService
	knowledge interfaces.KnowledgeService
	tags      interfaces.KnowledgeTagService
}

// NewMeetingService wires the meeting service. enqueuer and audit may be nil
// (Lite without queue, tests); generating then fails loudly, auditing is
// skipped. kbs, knowledge and tags carry the archive step; without them
// ArchiveMeeting answers 503 and nothing else is affected.
func NewMeetingService(
	repo interfaces.MeetingRepository,
	models interfaces.ModelService,
	enqueuer interfaces.TaskEnqueuer,
	audit interfaces.AuditLogService,
	kbs interfaces.KnowledgeBaseService,
	knowledge interfaces.KnowledgeService,
	tags interfaces.KnowledgeTagService,
) interfaces.MeetingService {
	return newMeetingService(repo, models, enqueuer, audit, kbs, knowledge, tags)
}

// newMeetingService returns the concrete type so tests can reach the clock and
// the engine seam.
func newMeetingService(
	repo interfaces.MeetingRepository,
	models interfaces.ModelService,
	enqueuer interfaces.TaskEnqueuer,
	audit interfaces.AuditLogService,
	kbs interfaces.KnowledgeBaseService,
	knowledge interfaces.KnowledgeService,
	tags interfaces.KnowledgeTagService,
) *meetingService {
	return &meetingService{
		repo:      repo,
		models:    models,
		engine:    NewMeetingExtractor(models),
		enqueuer:  enqueuer,
		audit:     audit,
		now:       time.Now,
		kbs:       kbs,
		knowledge: knowledge,
		tags:      tags,
	}
}

var _ interfaces.MeetingService = (*meetingService)(nil)

// IsMeetingTaskPermanent reports whether a RunExtraction error must not be
// retried.
func IsMeetingTaskPermanent(err error) bool {
	return errors.Is(err, ErrMeetingTaskPermanent)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func meetingCaller(ctx context.Context) (tenantID uint64, userID string, err error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return 0, "", errMeetingNoTenant
	}
	userID, _ = types.UserIDFromContext(ctx)
	return tenantID, userID, nil
}

// presentMeeting prepares a meeting for the API: the raw model output is an
// internal artifact (large, and only used for edit detection), so it never
// leaves the service, and the child lists always serialise as [].
func presentMeeting(m *types.Meeting) *types.Meeting {
	if m == nil {
		return nil
	}
	m.RawAIOutput = nil
	if m.ActionItems == nil {
		m.ActionItems = []*types.MeetingActionItem{}
	}
	if m.Risks == nil {
		m.Risks = []*types.MeetingRisk{}
	}
	return m
}

// record writes one audit row. Details carry ids, counts and status only,
// never transcript or minutes text. Auditing is best-effort by design: a
// failing audit table must not undo or block the business operation.
func (s *meetingService) record(
	ctx context.Context,
	tenantID uint64,
	meetingID string,
	action types.AuditAction,
	outcome types.AuditOutcome,
	targetType, targetID string,
	details map[string]any,
) {
	if s.audit == nil || tenantID == 0 || meetingID == "" {
		return
	}
	var detailJSON types.JSON
	if len(details) > 0 {
		if b, err := json.Marshal(details); err == nil {
			detailJSON = types.JSON(b)
		}
	}
	actorID := auditActor(ctx)
	actorRole := ""
	if actorID != "" {
		actorRole = auditActorRole(ctx)
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    tenantID,
		ActorUserID: actorID,
		ActorRole:   actorRole,
		Action:      action,
		ScopeType:   types.AuditScopeTypeMeeting,
		ScopeID:     meetingID,
		TargetType:  targetType,
		TargetID:    targetID,
		Outcome:     outcome,
		Details:     detailJSON,
	}); err != nil {
		logger.Warnf(ctx, "meeting audit %s for %s failed: %v", action, meetingID, err)
	}
}

func meetingTrimRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}

// detached returns a context that survives cancellation of ctx, for writes
// that must still happen while a task is being torn down.
func meetingDetached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), meetingPersistTimeout)
}

// ---------------------------------------------------------------------------
// Meeting CRUD
// ---------------------------------------------------------------------------

func (s *meetingService) CreateMeeting(ctx context.Context, req *types.CreateMeetingRequest) (*types.Meeting, error) {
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
	date := types.NewDateOnly(s.now())
	if req.MeetingDate != nil && !req.MeetingDate.IsZero() {
		date = *req.MeetingDate
	}
	m := &types.Meeting{
		TenantID:       tenantID,
		Title:          req.Title,
		MeetingDate:    date,
		ProjectName:    req.ProjectName,
		CustomerName:   req.CustomerName,
		DepartmentName: req.DepartmentName,
		Participants:   types.StringArray(req.Participants),
		RawTranscript:  req.RawTranscript,
		CreatedBy:      userID,
		UpdatedBy:      userID,
	}
	if err := s.repo.CreateMeeting(ctx, m); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, m.ID, types.AuditActionMeetingCreated, types.AuditOutcomeSuccess, "meeting", m.ID,
		map[string]any{"transcript_length": utf8.RuneCountInString(m.RawTranscript)})
	return s.GetMeeting(ctx, m.ID)
}

func (s *meetingService) ListMeetings(ctx context.Context, filter *types.MeetingListFilter) (*types.MeetingListResult, error) {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if filter == nil {
		filter = &types.MeetingListFilter{}
	}
	if err := filter.Validate(); err != nil {
		return nil, err
	}
	items, total, err := s.repo.ListMeetings(ctx, tenantID, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []*types.MeetingListItem{}
	}
	return &types.MeetingListResult{Items: items, Total: total, Page: filter.Page, PageSize: filter.Limit()}, nil
}

func (s *meetingService) GetMeeting(ctx context.Context, id string) (*types.Meeting, error) {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.repo.GetMeetingDetail(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	return presentMeeting(m), nil
}

func (s *meetingService) DeleteMeeting(ctx context.Context, id string) error {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return err
	}
	// A meeting that is generating may be deleted: the worker's result then
	// misses its fence and is dropped.
	if err := s.repo.DeleteMeeting(ctx, tenantID, id); err != nil {
		return err
	}
	s.record(ctx, tenantID, id, types.AuditActionMeetingDeleted, types.AuditOutcomeSuccess, "meeting", id, nil)
	return nil
}

// UpdateMeeting applies a partial update. Concurrency note: the repository
// writes every content column, so two simultaneous updates of the SAME meeting
// are last-writer-wins. The UI edits one meeting at a time; per-field merging
// would need a row version column, which the MVP schema does not have.
func (s *meetingService) UpdateMeeting(ctx context.Context, id string, req *types.UpdateMeetingRequest) (*types.Meeting, error) {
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
	discussions, conclusions, err := normalizeMeetingMinutes(req)
	if err != nil {
		return nil, err
	}

	m, err := s.repo.GetMeeting(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if !m.CanEditContent() {
		return nil, types.ErrMeetingInvalidState
	}

	var changed []string
	set := func(field string, differs bool, apply func()) {
		if differs {
			apply()
			changed = append(changed, field)
		}
	}
	if req.Title != nil {
		set("title", *req.Title != m.Title, func() { m.Title = *req.Title })
	}
	if req.MeetingDate != nil {
		set("meeting_date", req.MeetingDate.String() != m.MeetingDate.String(), func() { m.MeetingDate = *req.MeetingDate })
	}
	if req.ProjectName != nil {
		set("project_name", *req.ProjectName != m.ProjectName, func() { m.ProjectName = *req.ProjectName })
	}
	if req.CustomerName != nil {
		set("customer_name", *req.CustomerName != m.CustomerName, func() { m.CustomerName = *req.CustomerName })
	}
	if req.DepartmentName != nil {
		set("department_name", *req.DepartmentName != m.DepartmentName, func() { m.DepartmentName = *req.DepartmentName })
	}
	if req.Participants != nil {
		set("participants", !meetingSameStrings(req.Participants, m.Participants), func() { m.Participants = types.StringArray(req.Participants) })
	}
	if req.RawTranscript != nil {
		set("raw_transcript", *req.RawTranscript != m.RawTranscript, func() { m.RawTranscript = *req.RawTranscript })
	}
	if req.Summary != nil {
		set("summary", strings.TrimSpace(*req.Summary) != m.Summary, func() { m.Summary = strings.TrimSpace(*req.Summary) })
	}
	if discussions != nil {
		set("discussions", !meetingSameJSON(discussions, m.Discussions), func() { m.Discussions = discussions })
	}
	if conclusions != nil {
		set("conclusions", !meetingSameJSON(conclusions, m.Conclusions), func() { m.Conclusions = conclusions })
	}

	if len(changed) > 0 {
		m.UpdatedBy = userID
		if err := s.repo.UpdateMeetingContent(ctx, m); err != nil {
			return nil, err
		}
		s.record(ctx, tenantID, id, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess, "meeting", id,
			map[string]any{"changed_fields": changed})
	}
	return s.GetMeeting(ctx, id)
}

func meetingSameStrings(a []string, b types.StringArray) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func meetingSameJSON(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ab, bb)
}

// normalizeMeetingMinutes turns the request's discussions and conclusions into
// column values: trimmed text, non-nil point lists, and a unique "c-N" id on
// every conclusion. nil in means "unchanged" and stays nil.
func normalizeMeetingMinutes(req *types.UpdateMeetingRequest) (types.MeetingDiscussions, types.MeetingConclusions, error) {
	var discussions types.MeetingDiscussions
	if req.Discussions != nil {
		discussions = make(types.MeetingDiscussions, 0, len(req.Discussions))
		for i, d := range req.Discussions {
			if err := meetingCheckEvidenceRange(fmt.Sprintf("discussions[%d]", i), d.LineStart, d.LineEnd); err != nil {
				return nil, nil, err
			}
			d.Topic = strings.TrimSpace(d.Topic)
			points := make([]string, 0, len(d.Points))
			for _, p := range d.Points {
				if p = strings.TrimSpace(p); p != "" {
					points = append(points, p)
				}
			}
			d.Points = points
			discussions = append(discussions, d)
		}
	}

	var conclusions types.MeetingConclusions
	if req.Conclusions != nil {
		conclusions = make(types.MeetingConclusions, 0, len(req.Conclusions))
		used := make(map[string]bool, len(req.Conclusions))
		for _, c := range req.Conclusions {
			c.ID = strings.TrimSpace(c.ID)
			if c.ID != "" {
				if used[c.ID] {
					return nil, nil, fmt.Errorf("%w: duplicate conclusion id %q", types.ErrMeetingInvalidInput, c.ID)
				}
				used[c.ID] = true
			}
			conclusions = append(conclusions, c)
		}
		next := 1
		for i := range conclusions {
			c := &conclusions[i]
			if err := meetingCheckEvidenceRange(fmt.Sprintf("conclusions[%d]", i), c.LineStart, c.LineEnd); err != nil {
				return nil, nil, err
			}
			c.Content = strings.TrimSpace(c.Content)
			if c.ID == "" {
				for used[fmt.Sprintf("c-%d", next)] {
					next++
				}
				c.ID = fmt.Sprintf("c-%d", next)
				used[c.ID] = true
			}
		}
	}
	return discussions, conclusions, nil
}

func meetingCheckEvidenceRange(field string, start, end int) error {
	if start < 0 || end < 0 || (end != 0 && end < start) {
		return fmt.Errorf("%w: %s has an invalid evidence line range", types.ErrMeetingInvalidInput, field)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Generation
// ---------------------------------------------------------------------------

// meetingMinutesEdited reports whether the meeting-level minutes differ from
// what the model produced. Items carry their own flags; the three minutes
// fields have none, so they are compared with raw_ai_output.
func meetingMinutesEdited(m *types.Meeting) bool {
	var raw struct {
		Extraction *struct {
			Summary     string                   `json:"summary"`
			Discussions types.MeetingDiscussions `json:"discussions"`
			Conclusions types.MeetingConclusions `json:"conclusions"`
		} `json:"extraction"`
	}
	if len(m.RawAIOutput) > 0 {
		_ = json.Unmarshal(m.RawAIOutput, &raw)
	}
	if raw.Extraction == nil {
		// Never generated: any minutes text was typed by a human.
		return strings.TrimSpace(m.Summary) != "" || len(m.Discussions) > 0 || len(m.Conclusions) > 0
	}
	return strings.TrimSpace(m.Summary) != strings.TrimSpace(raw.Extraction.Summary) ||
		!meetingSameJSON(meetingNonNilDiscussions(m.Discussions), meetingNonNilDiscussions(raw.Extraction.Discussions)) ||
		!meetingSameJSON(meetingNonNilConclusions(m.Conclusions), meetingNonNilConclusions(raw.Extraction.Conclusions))
}

func meetingNonNilDiscussions(d types.MeetingDiscussions) types.MeetingDiscussions {
	if d == nil {
		return types.MeetingDiscussions{}
	}
	return d
}

func meetingNonNilConclusions(c types.MeetingConclusions) types.MeetingConclusions {
	if c == nil {
		return types.MeetingConclusions{}
	}
	return c
}

// resolveMeetingModel picks the chat model of a generation. An explicit id must
// name an active chat model; otherwise the workspace default is used.
func (s *meetingService) resolveMeetingModel(ctx context.Context, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	models, err := s.models.ListModels(ctx)
	if err != nil {
		return "", fmt.Errorf("list models: %w", err)
	}
	picked := types.PickChatModel(models, requested)
	if picked == nil {
		return "", fmt.Errorf("%w: the workspace has no active chat model", types.ErrMeetingInvalidInput)
	}
	if requested != "" && picked.ID != requested {
		return "", fmt.Errorf("%w: model_id %q is not an active chat model", types.ErrMeetingInvalidInput, requested)
	}
	return picked.ID, nil
}

func (s *meetingService) GenerateMeeting(
	ctx context.Context,
	id string,
	req *types.GenerateMeetingRequest,
) (*types.GenerateMeetingResult, error) {
	tenantID, userID, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		req = &types.GenerateMeetingRequest{}
	}
	if s.enqueuer == nil {
		return nil, errors.New("meeting generation is unavailable: no task queue configured")
	}

	m, err := s.repo.GetMeeting(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(m.RawTranscript) == "" {
		return nil, types.ErrMeetingTranscriptEmpty
	}
	if utf8.RuneCountInString(m.RawTranscript) > types.MeetingMaxTranscriptRunes {
		return nil, types.ErrMeetingTranscriptTooLong
	}

	now := s.now()
	if !m.CanGenerate(now) {
		if m.Status == types.MeetingStatusGenerating {
			return nil, types.ErrMeetingGenerating
		}
		return nil, types.ErrMeetingInvalidState
	}

	// Regenerating replaces every action item and risk, manual ones included.
	if !req.ForceOverwrite {
		edited := meetingMinutesEdited(m)
		if !edited {
			if edited, err = s.repo.HasManualEdits(ctx, tenantID, id); err != nil {
				return nil, err
			}
		}
		if edited {
			return nil, types.ErrMeetingHasManualEdits
		}
	}

	modelID, err := s.resolveMeetingModel(ctx, req.ModelID)
	if err != nil {
		return nil, err
	}

	started, err := s.repo.BeginGeneration(ctx, &types.MeetingGenerationStart{
		TenantID:    tenantID,
		MeetingID:   id,
		ModelID:     modelID,
		UpdatedBy:   userID,
		Now:         now.UTC(),
		StaleBefore: now.UTC().Add(-types.MeetingGenerationStaleAfter),
	})
	if err != nil {
		return nil, err
	}
	version := started.GenerationVersion
	taskID := types.MeetingExtractTaskID(id, version)

	// The task id is deterministic, so record it BEFORE enqueueing: a worker
	// that finishes first would otherwise make this write miss its fence.
	if err := s.repo.SetGenerationTaskID(ctx, tenantID, id, version, taskID); err != nil {
		s.abortGeneration(ctx, tenantID, id, version, "failed to record the generation task")
		return nil, err
	}

	payload := types.MeetingExtractPayload{
		TenantID:          tenantID,
		MeetingID:         id,
		GenerationVersion: version,
		ModelID:           modelID,
		RequestedBy:       userID,
	}
	payload.Language, _ = ctx.Value(types.LanguageContextKey).(string)
	langfuse.InjectTracing(ctx, &payload)
	body, err := json.Marshal(payload)
	if err != nil {
		s.abortGeneration(ctx, tenantID, id, version, "failed to build the generation task")
		return nil, fmt.Errorf("marshal meeting extract payload: %w", err)
	}

	queue, ok := types.QueueForTaskType(types.TypeMeetingExtract)
	if !ok {
		queue = types.QueueSummary
	}
	if _, err := s.enqueuer.Enqueue(asynq.NewTask(types.TypeMeetingExtract, body),
		asynq.TaskID(taskID),
		asynq.Queue(queue),
		asynq.MaxRetry(meetingExtractMaxRetry),
		asynq.Timeout(meetingExtractTimeout),
	); err != nil {
		logger.Errorf(ctx, "meeting %s: enqueue extraction failed: %v", id, err)
		s.abortGeneration(ctx, tenantID, id, version, "failed to enqueue meeting extraction task")
		s.record(ctx, tenantID, id, types.AuditActionMeetingGenerationFailed, types.AuditOutcomeFailed, "meeting", id,
			map[string]any{"generation_version": version, "model_id": modelID, "task_id": taskID, "stage": "enqueue"})
		return nil, fmt.Errorf("failed to enqueue meeting extraction task: %w", err)
	}

	s.record(ctx, tenantID, id, types.AuditActionMeetingGenerationRequested, types.AuditOutcomeAccepted, "meeting", id,
		map[string]any{
			"generation_version": version, "model_id": modelID, "task_id": taskID,
			"force_overwrite": req.ForceOverwrite, "transcript_length": m.TranscriptLength,
		})
	return &types.GenerateMeetingResult{
		MeetingID:         id,
		Status:            types.MeetingStatusGenerating,
		GenerationVersion: version,
		ModelID:           modelID,
		TaskID:            taskID,
	}, nil
}

// abortGeneration moves a meeting whose task could not be queued straight to
// failed, so it never sits in generating until the stale timeout.
func (s *meetingService) abortGeneration(ctx context.Context, tenantID uint64, id string, version int, reason string) {
	dctx, cancel := meetingDetached(ctx)
	defer cancel()
	if err := s.repo.FailGeneration(dctx, tenantID, id, version, reason); err != nil &&
		!errors.Is(err, types.ErrMeetingStaleGeneration) {
		logger.Errorf(ctx, "meeting %s: could not record the aborted generation: %v", id, err)
	}
}

// meetingFailureReason is the text stored in generation_error for a permanent
// failure. It is deliberately free of model output, which can contain
// transcript fragments; the full error goes to the log instead.
func meetingFailureReason(err error) string {
	switch {
	case errors.Is(err, ErrMeetingExtractTruncated):
		return "AI 输出被截断，未能得到完整的会议纪要。请缩短转写文本，或换用输出上限更大的模型后重试。"
	case errors.Is(err, ErrMeetingExtractInvalidOutput):
		return "AI 返回的内容无法解析为会议纪要。请重试，或更换对话模型。"
	case errors.Is(err, ErrModelNotFound):
		return "所选对话模型不存在或已被删除，请重新选择模型后再生成。"
	case errors.Is(err, types.ErrMeetingTranscriptEmpty):
		return "转写文本为空，无法生成会议纪要。"
	case errors.Is(err, types.ErrMeetingTranscriptTooLong):
		return "转写文本超过长度上限，无法生成会议纪要。"
	default:
		return "生成会议纪要失败：" + meetingTrimRunes(err.Error(), meetingMaxFailureRunes)
	}
}

func isMeetingPermanentFailure(err error) bool {
	return IsMeetingExtractPermanent(err) || errors.Is(err, ErrModelNotFound)
}

// RunExtraction is the worker. It is safe to run twice for the same task: the
// version fence drops a run whose generation has been superseded or finished.
func (s *meetingService) RunExtraction(ctx context.Context, payload *types.MeetingExtractPayload) error {
	if payload == nil || payload.TenantID == 0 || payload.MeetingID == "" || payload.GenerationVersion < 1 {
		return fmt.Errorf("%w: invalid meeting extraction payload", ErrMeetingTaskPermanent)
	}
	// Rebuild the request scope the worker never had: the model service and
	// the audit actor read it from the context.
	ctx = context.WithValue(ctx, types.TenantIDContextKey, payload.TenantID)
	if payload.RequestedBy != "" {
		ctx = context.WithValue(ctx, types.UserIDContextKey, payload.RequestedBy)
	}
	if payload.Language != "" {
		ctx = context.WithValue(ctx, types.LanguageContextKey, payload.Language)
	}

	m, err := s.repo.GetMeeting(ctx, payload.TenantID, payload.MeetingID)
	if errors.Is(err, types.ErrMeetingNotFound) {
		logger.Infof(ctx, "meeting %s no longer exists, dropping extraction task", payload.MeetingID)
		return nil
	}
	if err != nil {
		return err
	}
	if m.Status != types.MeetingStatusGenerating || m.GenerationVersion != payload.GenerationVersion {
		logger.Infof(ctx, "meeting %s: extraction v%d is stale (status=%s, version=%d), dropping",
			m.ID, payload.GenerationVersion, m.Status, m.GenerationVersion)
		return nil
	}

	result, err := s.engine.Extract(ctx, &MeetingExtractInput{
		ModelID:        payload.ModelID,
		Title:          m.Title,
		MeetingDate:    m.MeetingDate,
		Participants:   m.Participants,
		ProjectName:    m.ProjectName,
		CustomerName:   m.CustomerName,
		DepartmentName: m.DepartmentName,
		Transcript:     m.RawTranscript,
	})
	if err != nil {
		if isMeetingPermanentFailure(err) {
			logger.Errorf(ctx, "meeting %s: extraction v%d failed permanently: %v", m.ID, payload.GenerationVersion, err)
			s.failGeneration(ctx, payload, meetingFailureReason(err))
			return fmt.Errorf("%w: %w", ErrMeetingTaskPermanent, err)
		}
		// Transient (network, rate limit, shutdown): leave the meeting in
		// generating and let the queue retry. The dead-letter callback ends
		// it with MarkExtractionFailed when the budget is spent.
		logger.Warnf(ctx, "meeting %s: extraction v%d failed, will retry: %v", m.ID, payload.GenerationVersion, err)
		return err
	}

	gen, err := result.ToGenerationResult(payload.TenantID, m.ID, payload.GenerationVersion, s.now().UTC())
	if err != nil {
		s.failGeneration(ctx, payload, meetingFailureReason(ErrMeetingExtractInvalidOutput))
		return fmt.Errorf("%w: %w", ErrMeetingTaskPermanent, err)
	}
	if err := s.repo.ApplyGeneration(ctx, gen); err != nil {
		if errors.Is(err, types.ErrMeetingStaleGeneration) || errors.Is(err, types.ErrMeetingNotFound) {
			logger.Infof(ctx, "meeting %s: result of v%d was superseded while the model ran, dropped",
				m.ID, payload.GenerationVersion)
			return nil
		}
		return fmt.Errorf("apply meeting generation: %w", err)
	}

	s.record(ctx, payload.TenantID, m.ID, types.AuditActionMeetingGenerated, types.AuditOutcomeSuccess, "meeting", m.ID,
		map[string]any{
			"generation_version": payload.GenerationVersion,
			"model_id":           payload.ModelID,
			"action_item_count":  len(gen.ActionItems),
			"risk_count":         len(gen.Risks),
			"segments":           result.Meta.Segments,
			"model_calls":        result.Meta.Calls,
			"degraded":           result.Meta.Degraded,
			"warning_count":      len(result.Meta.Warnings),
			"trigger":            "worker",
		})
	return nil
}

// failGeneration records a terminal failure of one generation version.
func (s *meetingService) failGeneration(ctx context.Context, payload *types.MeetingExtractPayload, reason string) {
	dctx, cancel := meetingDetached(ctx)
	defer cancel()
	err := s.repo.FailGeneration(dctx, payload.TenantID, payload.MeetingID, payload.GenerationVersion, reason)
	if err != nil {
		if errors.Is(err, types.ErrMeetingStaleGeneration) || errors.Is(err, types.ErrMeetingNotFound) {
			return // the meeting has moved on; nothing to fail
		}
		logger.Errorf(ctx, "meeting %s: could not record the failed generation: %v", payload.MeetingID, err)
		return
	}
	s.record(dctx, payload.TenantID, payload.MeetingID, types.AuditActionMeetingGenerationFailed,
		types.AuditOutcomeFailed, "meeting", payload.MeetingID, map[string]any{
			"generation_version": payload.GenerationVersion,
			"model_id":           payload.ModelID,
			"trigger":            "worker",
		})
}

// MarkExtractionFailed is the dead-letter callback.
func (s *meetingService) MarkExtractionFailed(ctx context.Context, payload *types.MeetingExtractPayload, reason string) error {
	if payload == nil || payload.TenantID == 0 || payload.MeetingID == "" || payload.GenerationVersion < 1 {
		return fmt.Errorf("%w: invalid meeting extraction payload", types.ErrMeetingInvalidInput)
	}
	if payload.RequestedBy != "" {
		ctx = context.WithValue(ctx, types.UserIDContextKey, payload.RequestedBy)
	}
	reason = "生成会议纪要失败（已重试多次）：" + meetingTrimRunes(strings.TrimSpace(reason), meetingMaxFailureRunes)
	s.failGeneration(ctx, payload, reason)
	return nil
}

// ---------------------------------------------------------------------------
// Action items
// ---------------------------------------------------------------------------

// applyActionItemPatch merges patch into item and enforces the linkage rules of
// API contract 3.6: the assignee and due-date statuses follow the values a
// human typed unless set explicitly, and never contradict them.
func applyActionItemPatch(item *types.MeetingActionItem, p *types.MeetingActionItemPatch) error {
	if p.Title != nil {
		item.Title = *p.Title
	}
	if p.Detail != nil {
		item.Detail = *p.Detail
	}
	if p.Priority != nil {
		item.Priority = *p.Priority
	}
	if p.Status != nil {
		item.Status = *p.Status
	}
	if p.EvidenceQuote != nil {
		item.EvidenceQuote = *p.EvidenceQuote
	}
	if p.EvidenceLineStart != nil {
		item.EvidenceLineStart = *p.EvidenceLineStart
	}
	if p.EvidenceLineEnd != nil {
		item.EvidenceLineEnd = *p.EvidenceLineEnd
	}
	if err := meetingCheckEvidenceRange("action item", item.EvidenceLineStart, item.EvidenceLineEnd); err != nil {
		return err
	}

	// Assignee.
	if p.AssigneeName != nil {
		item.AssigneeName = *p.AssigneeName
	}
	if p.AssigneeUserID != nil {
		item.AssigneeUserID = *p.AssigneeUserID
	}
	switch {
	case p.AssigneeStatus != nil:
		item.AssigneeStatus = *p.AssigneeStatus
		if item.AssigneeStatus == types.MeetingAssigneeUnassigned && p.AssigneeName != nil && item.AssigneeName != "" {
			return fmt.Errorf("%w: assignee_name must be empty when assignee_status is unassigned", types.ErrMeetingInvalidInput)
		}
	case p.AssigneeName != nil || p.AssigneeUserID != nil:
		if item.AssigneeName != "" || item.AssigneeUserID != "" {
			item.AssigneeStatus = types.MeetingAssigneeAssigned
		} else {
			item.AssigneeStatus = types.MeetingAssigneeUnassigned
		}
	}
	switch item.AssigneeStatus {
	case types.MeetingAssigneeAssigned:
		if item.AssigneeName == "" && item.AssigneeUserID == "" {
			return fmt.Errorf("%w: assignee_status assigned needs an assignee_name", types.ErrMeetingInvalidInput)
		}
	case types.MeetingAssigneeUnassigned:
		item.AssigneeName, item.AssigneeUserID = "", ""
	}

	// Due date. "" clears; a JSON null cannot be told from an absent key.
	if p.DueDate != nil {
		if p.DueDate.IsZero() {
			item.DueDate = nil
		} else {
			d := *p.DueDate
			item.DueDate = &d
		}
	}
	if p.DueDateRaw != nil {
		item.DueDateRaw = *p.DueDateRaw
	}
	switch {
	case p.DueDateStatus != nil:
		item.DueDateStatus = *p.DueDateStatus
	case p.DueDate != nil:
		if item.DueDate != nil {
			item.DueDateStatus = types.MeetingDueDateSpecified
		} else {
			item.DueDateStatus = types.MeetingDueDateUnspecified
		}
	}
	if item.DueDateStatus == types.MeetingDueDateSpecified {
		if item.DueDate == nil {
			return fmt.Errorf("%w: due_date_status specified needs a due_date", types.ErrMeetingInvalidInput)
		}
	} else {
		item.DueDate = nil
	}
	return nil
}

// onlyActionProgress reports whether the patch touches nothing but the
// execution status.
func onlyActionProgress(p *types.MeetingActionItemPatch) bool {
	return p.Status != nil && p.Title == nil && p.Detail == nil && p.AssigneeUserID == nil &&
		p.AssigneeName == nil && p.AssigneeStatus == nil && p.DueDate == nil && p.DueDateRaw == nil &&
		p.DueDateStatus == nil && p.Priority == nil && p.EvidenceQuote == nil &&
		p.EvidenceLineStart == nil && p.EvidenceLineEnd == nil
}

func (s *meetingService) CreateActionItem(
	ctx context.Context,
	meetingID string,
	patch *types.MeetingActionItemPatch,
) (*types.MeetingActionItem, error) {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, fmt.Errorf("%w: request body is required", types.ErrMeetingInvalidInput)
	}
	if err := patch.Validate(true); err != nil {
		return nil, err
	}
	item := &types.MeetingActionItem{
		TenantID:       tenantID,
		MeetingID:      meetingID,
		AssigneeStatus: types.MeetingAssigneeUnassigned,
		DueDateStatus:  types.MeetingDueDateUnspecified,
		Priority:       types.MeetingLevelMedium,
		Status:         types.MeetingActionOpen,
		Source:         types.MeetingItemSourceManual,
	}
	if err := applyActionItemPatch(item, patch); err != nil {
		return nil, err
	}
	if err := s.repo.CreateActionItem(ctx, item); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, meetingID, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess,
		"action_item", item.ID, map[string]any{"operation": "create"})
	return item, nil
}

func (s *meetingService) UpdateActionItem(
	ctx context.Context,
	meetingID, itemID string,
	patch *types.MeetingActionItemPatch,
) (*types.MeetingActionItem, error) {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, fmt.Errorf("%w: request body is required", types.ErrMeetingInvalidInput)
	}
	if err := patch.Validate(false); err != nil {
		return nil, err
	}
	m, err := s.repo.GetMeeting(ctx, tenantID, meetingID)
	if err != nil {
		return nil, err
	}

	// Execution progress may change on a locked (confirmed or archived)
	// meeting; anything else needs the meeting to be editable, which the
	// repository enforces atomically with the write.
	if onlyActionProgress(patch) && m.Status != types.MeetingStatusGenerating {
		if err := s.repo.UpdateActionItemProgress(ctx, tenantID, meetingID, itemID, *patch.Status); err != nil {
			return nil, err
		}
		s.record(ctx, tenantID, meetingID, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess,
			"action_item", itemID, map[string]any{"operation": "progress", "status": string(*patch.Status)})
		return s.repo.GetActionItem(ctx, tenantID, meetingID, itemID)
	}

	item, err := s.repo.GetActionItem(ctx, tenantID, meetingID, itemID)
	if err != nil {
		return nil, err
	}
	if err := applyActionItemPatch(item, patch); err != nil {
		return nil, err
	}
	item.IsEdited = true
	if err := s.repo.UpdateActionItem(ctx, item); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, meetingID, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess,
		"action_item", itemID, map[string]any{"operation": "update"})
	return s.repo.GetActionItem(ctx, tenantID, meetingID, itemID)
}

func (s *meetingService) DeleteActionItem(ctx context.Context, meetingID, itemID string) error {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteActionItem(ctx, tenantID, meetingID, itemID); err != nil {
		return err
	}
	s.record(ctx, tenantID, meetingID, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess,
		"action_item", itemID, map[string]any{"operation": "delete"})
	return nil
}

// ---------------------------------------------------------------------------
// Risks, disputes and open questions
// ---------------------------------------------------------------------------

func applyRiskPatch(r *types.MeetingRisk, p *types.MeetingRiskPatch) error {
	if p.Kind != nil {
		r.Kind = *p.Kind
	}
	if p.Title != nil {
		r.Title = *p.Title
	}
	if p.Description != nil {
		r.Description = *p.Description
	}
	if p.Severity != nil {
		r.Severity = *p.Severity
	}
	if p.Impact != nil {
		r.Impact = *p.Impact
	}
	if p.Mitigation != nil {
		r.Mitigation = *p.Mitigation
	}
	if p.OwnerName != nil {
		r.OwnerName = *p.OwnerName
	}
	if p.Status != nil {
		r.Status = *p.Status
	}
	if p.EvidenceQuote != nil {
		r.EvidenceQuote = *p.EvidenceQuote
	}
	if p.EvidenceLineStart != nil {
		r.EvidenceLineStart = *p.EvidenceLineStart
	}
	if p.EvidenceLineEnd != nil {
		r.EvidenceLineEnd = *p.EvidenceLineEnd
	}
	return meetingCheckEvidenceRange("risk", r.EvidenceLineStart, r.EvidenceLineEnd)
}

func (s *meetingService) CreateRisk(
	ctx context.Context,
	meetingID string,
	patch *types.MeetingRiskPatch,
) (*types.MeetingRisk, error) {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, fmt.Errorf("%w: request body is required", types.ErrMeetingInvalidInput)
	}
	if err := patch.Validate(true); err != nil {
		return nil, err
	}
	risk := &types.MeetingRisk{
		TenantID:  tenantID,
		MeetingID: meetingID,
		Kind:      types.MeetingRiskKindRisk,
		Severity:  types.MeetingLevelMedium,
		Status:    types.MeetingRiskOpen,
		Source:    types.MeetingItemSourceManual,
	}
	if err := applyRiskPatch(risk, patch); err != nil {
		return nil, err
	}
	if err := s.repo.CreateRisk(ctx, risk); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, meetingID, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess,
		"risk", risk.ID, map[string]any{"operation": "create", "kind": string(risk.Kind)})
	return risk, nil
}

func (s *meetingService) UpdateRisk(
	ctx context.Context,
	meetingID, riskID string,
	patch *types.MeetingRiskPatch,
) (*types.MeetingRisk, error) {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, fmt.Errorf("%w: request body is required", types.ErrMeetingInvalidInput)
	}
	if err := patch.Validate(false); err != nil {
		return nil, err
	}
	risk, err := s.repo.GetRisk(ctx, tenantID, meetingID, riskID)
	if err != nil {
		return nil, err
	}
	if err := applyRiskPatch(risk, patch); err != nil {
		return nil, err
	}
	risk.IsEdited = true
	if err := s.repo.UpdateRisk(ctx, risk); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, meetingID, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess,
		"risk", riskID, map[string]any{"operation": "update", "kind": string(risk.Kind)})
	return s.repo.GetRisk(ctx, tenantID, meetingID, riskID)
}

func (s *meetingService) DeleteRisk(ctx context.Context, meetingID, riskID string) error {
	tenantID, _, err := meetingCaller(ctx)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteRisk(ctx, tenantID, meetingID, riskID); err != nil {
		return err
	}
	s.record(ctx, tenantID, meetingID, types.AuditActionMeetingUpdated, types.AuditOutcomeSuccess,
		"risk", riskID, map[string]any{"operation": "delete"})
	return nil
}

// ---------------------------------------------------------------------------
// Confirmation
// ---------------------------------------------------------------------------

func (s *meetingService) ConfirmMeeting(
	ctx context.Context,
	id string,
	req *types.ConfirmMeetingRequest,
) (*types.ConfirmMeetingResult, error) {
	tenantID, userID, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		req = &types.ConfirmMeetingRequest{}
	}
	note := meetingTrimRunes(strings.TrimSpace(req.ConfirmNote), meetingMaxConfirmNote)

	m, err := s.repo.GetMeetingDetail(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if !m.CanConfirm() {
		return nil, types.ErrMeetingInvalidState
	}
	if strings.TrimSpace(m.Summary) == "" && len(m.Conclusions) == 0 && len(m.Discussions) == 0 &&
		len(m.ActionItems) == 0 && len(m.Risks) == 0 {
		return nil, fmt.Errorf("%w: the minutes are empty, there is nothing to confirm", types.ErrMeetingInvalidInput)
	}

	warnings := types.MeetingConfirmWarnings{}
	for _, a := range m.ActionItems {
		if a.AssigneeStatus != types.MeetingAssigneeAssigned {
			warnings.UnassignedActionCount++
		}
	}
	for _, r := range m.Risks {
		if r.Kind == types.MeetingRiskKindOpenQuestion && r.Status == types.MeetingRiskOpen {
			warnings.OpenQuestionCount++
		}
	}

	// The conditional UPDATE is the real guard: it only matches a generated
	// meeting, so a racing generate or confirm loses cleanly.
	if err := s.repo.ConfirmMeeting(ctx, tenantID, id, userID, s.now().UTC()); err != nil {
		return nil, err
	}
	details := map[string]any{
		"unassigned_action_count": warnings.UnassignedActionCount,
		"open_question_count":     warnings.OpenQuestionCount,
	}
	if note != "" {
		details["confirm_note"] = note
	}
	s.record(ctx, tenantID, id, types.AuditActionMeetingConfirmed, types.AuditOutcomeSuccess, "meeting", id, details)

	confirmed, err := s.GetMeeting(ctx, id)
	if err != nil {
		return nil, err
	}
	return &types.ConfirmMeetingResult{Meeting: confirmed, Warnings: warnings}, nil
}

func (s *meetingService) UnconfirmMeeting(ctx context.Context, id string) (*types.Meeting, error) {
	tenantID, userID, err := meetingCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.repo.UnconfirmMeeting(ctx, tenantID, id, userID); err != nil {
		return nil, err
	}
	s.record(ctx, tenantID, id, types.AuditActionMeetingUnconfirmed, types.AuditOutcomeSuccess, "meeting", id, nil)
	return s.GetMeeting(ctx, id)
}
