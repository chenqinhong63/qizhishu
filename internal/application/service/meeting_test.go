package service

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/database"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// These tests drive the real MeetingService on top of the real repository and
// the real migrations (SQLite), with only the model, the queue and the audit
// sink faked. The state machine therefore runs exactly as in production: every
// guard that matters is a conditional UPDATE inside the repository.

var msTenantSeq atomic.Uint64

func init() { msTenantSeq.Store(uint64(time.Now().UnixNano()%1_000_000_000) + 5_000_000) }

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

type msEnqueued struct {
	task *asynq.Task
	opts []asynq.Option
}

type msEnqueuer struct {
	mu    sync.Mutex
	tasks []msEnqueued
	err   error
}

func (q *msEnqueuer) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return nil, q.err
	}
	q.tasks = append(q.tasks, msEnqueued{task: task, opts: opts})
	return &asynq.TaskInfo{}, nil
}

func (q *msEnqueuer) count() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.tasks)
}

func (q *msEnqueuer) last() msEnqueued {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.tasks[len(q.tasks)-1]
}

func (e msEnqueued) option(t asynq.OptionType) any {
	for _, o := range e.opts {
		if o.Type() == t {
			return o.Value()
		}
	}
	return nil
}

type msAudit struct {
	interfaces.AuditLogService
	mu      sync.Mutex
	entries []*types.AuditLog
}

func (a *msAudit) Log(_ context.Context, entry *types.AuditLog) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	copied := *entry
	a.entries = append(a.entries, &copied)
	return nil
}

func (a *msAudit) actions() []types.AuditAction {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]types.AuditAction, 0, len(a.entries))
	for _, e := range a.entries {
		out = append(out, e.Action)
	}
	return out
}

func (a *msAudit) find(action types.AuditAction) []*types.AuditLog {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []*types.AuditLog
	for _, e := range a.entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

type msModels struct {
	interfaces.ModelService
	models []*types.Model
	chat   chat.Chat
	getErr error
}

func (m *msModels) ListModels(context.Context) ([]*types.Model, error) { return m.models, nil }

func (m *msModels) GetChatModel(context.Context, string) (chat.Chat, error) {
	return m.chat, m.getErr
}

type msEngineFunc func(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error)

func (f msEngineFunc) Extract(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error) {
	return f(ctx, in)
}

// ---------------------------------------------------------------------------
// Environment
// ---------------------------------------------------------------------------

type msEnv struct {
	t      *testing.T
	db     *gorm.DB
	repo   interfaces.MeetingRepository
	svc    *meetingService
	enq    *msEnqueuer
	audit  *msAudit
	models *msModels
	chat   *meetingFakeChat
	tenant uint64
	other  uint64
	ctx    context.Context // tenant under test, user-1
	octx   context.Context // another tenant
	clock  time.Time
}

func msRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	return dir
}

func msTenantCtx(tenant uint64, user string) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenant)
	return context.WithValue(ctx, types.UserIDContextKey, user)
}

func newMSEnv(t *testing.T) *msEnv {
	t.Helper()
	t.Chdir(msRepoRoot(t))
	dbPath := filepath.Join(t.TempDir(), "meeting-service.db")
	require.NoError(t, database.RunMigrationsWithOptions("sqlite3://unused", database.MigrationOptions{SQLiteDBPath: dbPath}))
	db, err := gorm.Open(sqlite.Open(dbPath+"?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	e := &msEnv{
		t:      t,
		db:     db,
		repo:   repository.NewMeetingRepository(db),
		enq:    &msEnqueuer{},
		audit:  &msAudit{},
		tenant: msTenantSeq.Add(2),
		other:  msTenantSeq.Add(2) + 1,
		clock:  time.Now().UTC(),
	}
	e.ctx = msTenantCtx(e.tenant, "user-1")
	e.octx = msTenantCtx(e.other, "user-9")

	e.chat = &meetingFakeChat{handler: func(int, meetingChatCall) (*types.ChatResponse, error) {
		return mtReply(mtJSON(t, mtSampleExtraction()))
	}}
	e.models = &msModels{
		chat: e.chat,
		models: []*types.Model{
			{ID: "model-default", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive, IsDefault: true},
			{ID: "model-other", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
			{ID: "model-off", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusDownloading},
			{ID: "embed-1", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive, IsDefault: true},
		},
	}
	e.svc = NewMeetingService(e.repo, e.models, e.enq, e.audit)
	e.svc.now = func() time.Time { return e.clock }
	return e
}

func (e *msEnv) create(title, transcript string) *types.Meeting {
	e.t.Helper()
	date := mtDay(e.t, "2026-12-03") // the day the sample extraction was written for
	m, err := e.svc.CreateMeeting(e.ctx, &types.CreateMeetingRequest{
		Title: title, MeetingDate: &date, RawTranscript: transcript, Participants: []string{"张三", "李四", "王五"},
	})
	require.NoError(e.t, err)
	return m
}

func (e *msEnv) get(id string) *types.Meeting {
	e.t.Helper()
	m, err := e.svc.GetMeeting(e.ctx, id)
	require.NoError(e.t, err)
	return m
}

// payload decodes the task that the last generate call queued.
func (e *msEnv) payload() *types.MeetingExtractPayload {
	e.t.Helper()
	var p types.MeetingExtractPayload
	require.NoError(e.t, json.Unmarshal(e.enq.last().task.Payload(), &p))
	return &p
}

// work plays the worker: a bare context, exactly like asynq hands it over.
func (e *msEnv) work() error {
	e.t.Helper()
	return e.svc.RunExtraction(context.Background(), e.payload())
}

// generated creates a meeting, generates it and runs the worker.
func (e *msEnv) generated() *types.Meeting {
	e.t.Helper()
	m := e.create("MVP 排期会", mtSampleTranscript)
	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(e.t, err)
	require.NoError(e.t, e.work())
	got := e.get(m.ID)
	require.Equal(e.t, types.MeetingStatusGenerated, got.Status)
	return got
}

// ---------------------------------------------------------------------------
// Tests: happy path through the whole state machine
// ---------------------------------------------------------------------------

func TestMeetingService_FullLifecycle(t *testing.T) {
	e := newMSEnv(t)

	// draft
	m := e.create("  MVP 排期会  ", mtSampleTranscript)
	assert.Equal(t, types.MeetingStatusDraft, m.Status)
	assert.Equal(t, "MVP 排期会", m.Title, "title is trimmed")
	assert.Equal(t, "user-1", m.CreatedBy)
	assert.NotNil(t, m.ActionItems)
	assert.NotNil(t, m.Risks)

	// generate: 202 payload, task, fence
	res, err := e.svc.GenerateMeeting(e.ctx, m.ID, &types.GenerateMeetingRequest{})
	require.NoError(t, err)
	assert.Equal(t, types.MeetingStatusGenerating, res.Status)
	assert.Equal(t, 1, res.GenerationVersion)
	assert.Equal(t, "model-default", res.ModelID, "empty model_id resolves the workspace default chat model")
	assert.Equal(t, types.MeetingExtractTaskID(m.ID, 1), res.TaskID)
	require.Equal(t, 1, e.enq.count())

	q := e.enq.last()
	assert.Equal(t, types.TypeMeetingExtract, q.task.Type())
	assert.Equal(t, res.TaskID, q.option(asynq.TaskIDOpt))
	assert.Equal(t, types.QueueSummary, q.option(asynq.QueueOpt))
	assert.Equal(t, meetingExtractMaxRetry, q.option(asynq.MaxRetryOpt))
	timeout, _ := q.option(asynq.TimeoutOpt).(time.Duration)
	assert.Less(t, timeout, types.MeetingGenerationStaleAfter, "an attempt must not outlive the stale takeover window")
	p := e.payload()
	assert.Equal(t, e.tenant, p.TenantID)
	assert.Equal(t, 1, p.GenerationVersion)
	assert.Equal(t, "model-default", p.ModelID)
	assert.Equal(t, "user-1", p.RequestedBy)

	inFlight := e.get(m.ID)
	assert.Equal(t, types.MeetingStatusGenerating, inFlight.Status)
	assert.Equal(t, res.TaskID, inFlight.LastTaskID, "the task id is recorded before the worker can run")

	// the worker, with a bare context
	require.NoError(t, e.work())
	gen := e.get(m.ID)
	assert.Equal(t, types.MeetingStatusGenerated, gen.Status)
	assert.NotEmpty(t, gen.Summary)
	require.Len(t, gen.ActionItems, 3)
	require.Len(t, gen.Risks, 3, "one risk, one dispute and one open question")
	require.Len(t, gen.Conclusions, 1)
	assert.Equal(t, "c-1", gen.Conclusions[0].ID, "the engine numbers conclusions")
	assert.Nil(t, gen.RawAIOutput, "raw_ai_output never leaves the service")
	assert.NotNil(t, gen.GeneratedAt)

	// edit an action item
	first := gen.ActionItems[0]
	edited, err := e.svc.UpdateActionItem(e.ctx, m.ID, first.ID, &types.MeetingActionItemPatch{Title: mtStr("后端接口出完（改）")})
	require.NoError(t, err)
	assert.Equal(t, "后端接口出完（改）", edited.Title)
	assert.True(t, edited.IsEdited)

	// confirm
	conf, err := e.svc.ConfirmMeeting(e.ctx, m.ID, &types.ConfirmMeetingRequest{ConfirmNote: "评审通过"})
	require.NoError(t, err)
	assert.Equal(t, types.MeetingStatusConfirmed, conf.Meeting.Status)
	assert.Equal(t, "user-1", conf.Meeting.ConfirmedBy)
	assert.Equal(t, 1, conf.Warnings.UnassignedActionCount, "the login task has no owner")
	assert.Equal(t, 1, conf.Warnings.OpenQuestionCount)

	// a confirmed meeting is locked, except for task progress
	_, err = e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, first.ID, &types.MeetingActionItemPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
	_, err = e.svc.CreateActionItem(e.ctx, m.ID, &types.MeetingActionItemPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
	assert.ErrorIs(t, e.svc.DeleteRisk(e.ctx, m.ID, gen.Risks[0].ID), types.ErrMeetingInvalidState)
	progressed, err := e.svc.UpdateActionItem(e.ctx, m.ID, first.ID, &types.MeetingActionItemPatch{Status: msPtr(types.MeetingActionDone)})
	require.NoError(t, err)
	assert.Equal(t, types.MeetingActionDone, progressed.Status)
	assert.Equal(t, "后端接口出完（改）", progressed.Title, "progress changes nothing else")
	assert.Equal(t, types.MeetingStatusConfirmed, e.get(m.ID).Status)

	// confirm twice and generate over a confirmed meeting are conflicts
	_, err = e.svc.ConfirmMeeting(e.ctx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, &types.GenerateMeetingRequest{ForceOverwrite: true})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)

	// unconfirm returns to generated and unlocks editing
	un, err := e.svc.UnconfirmMeeting(e.ctx, m.ID)
	require.NoError(t, err)
	assert.Equal(t, types.MeetingStatusGenerated, un.Status)
	assert.Empty(t, un.ConfirmedBy)
	_, err = e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Title: mtStr("改标题")})
	require.NoError(t, err)

	// the audit trail covers every step, in order, and never carries minutes text
	assert.Equal(t, []types.AuditAction{
		types.AuditActionMeetingCreated,
		types.AuditActionMeetingGenerationRequested,
		types.AuditActionMeetingGenerated,
		types.AuditActionMeetingUpdated, // action item edit
		types.AuditActionMeetingConfirmed,
		types.AuditActionMeetingUpdated, // progress
		types.AuditActionMeetingUnconfirmed,
		types.AuditActionMeetingUpdated, // title
	}, e.audit.actions())
	for _, entry := range e.audit.entries {
		assert.Equal(t, types.AuditScopeTypeMeeting, entry.ScopeType)
		assert.Equal(t, m.ID, entry.ScopeID)
		assert.Equal(t, e.tenant, entry.TenantID)
		assert.NotContains(t, string(entry.Details), "后端接口", "audit details never carry minutes text")
		assert.NotContains(t, string(entry.Details), "张三")
	}
	requested := e.audit.find(types.AuditActionMeetingGenerationRequested)[0]
	assert.Equal(t, types.AuditOutcomeAccepted, requested.Outcome)
	assert.Equal(t, "user-1", requested.ActorUserID)
	assert.Contains(t, string(e.audit.find(types.AuditActionMeetingConfirmed)[0].Details), "评审通过")
}

// ---------------------------------------------------------------------------
// Tests: generate guards
// ---------------------------------------------------------------------------

func TestMeetingService_GenerateRejectsBadInputBeforeTouchingTheMachine(t *testing.T) {
	e := newMSEnv(t)

	empty := e.create("空转写", "")
	_, err := e.svc.GenerateMeeting(e.ctx, empty.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingTranscriptEmpty)
	blank := e.create("空白转写", "")
	_, err = e.svc.UpdateMeeting(e.ctx, blank.ID, &types.UpdateMeetingRequest{RawTranscript: mtStr("  \n\t ")})
	require.NoError(t, err)
	_, err = e.svc.GenerateMeeting(e.ctx, blank.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingTranscriptEmpty, "whitespace only counts as empty")

	ok := e.create("正常", mtSampleTranscript)
	_, err = e.svc.GenerateMeeting(e.ctx, ok.ID, &types.GenerateMeetingRequest{ModelID: "no-such-model"})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	_, err = e.svc.GenerateMeeting(e.ctx, ok.ID, &types.GenerateMeetingRequest{ModelID: "model-off"})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, "an inactive model is refused, not silently replaced")
	_, err = e.svc.GenerateMeeting(e.ctx, ok.ID, &types.GenerateMeetingRequest{ModelID: "embed-1"})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, "an embedding model is not a chat model")

	e.models.models = []*types.Model{{ID: "embed-1", Type: types.ModelTypeEmbedding, Status: types.ModelStatusActive}}
	_, err = e.svc.GenerateMeeting(e.ctx, ok.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, "no chat model in the workspace")

	assert.Equal(t, 0, e.enq.count(), "nothing was queued")
	assert.Equal(t, types.MeetingStatusDraft, e.get(ok.ID).Status, "and the meeting was never claimed")
	assert.Equal(t, 0, e.get(ok.ID).GenerationVersion)

	// An explicit, valid model is honoured.
	e.models.models = []*types.Model{{ID: "model-other", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive}}
	res, err := e.svc.GenerateMeeting(e.ctx, ok.ID, &types.GenerateMeetingRequest{ModelID: "model-other"})
	require.NoError(t, err)
	assert.Equal(t, "model-other", res.ModelID)

	_, err = e.svc.GenerateMeeting(e.ctx, "no-such-meeting", nil)
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
}

func TestMeetingService_TooLongTranscriptIsRejected(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("长", "x")
	// Bypass the API limit the way an old row or a direct DB edit could.
	require.NoError(t, e.db.Model(&types.Meeting{}).Where("id = ?", m.ID).
		Update("raw_transcript", strings.Repeat("字", types.MeetingMaxTranscriptRunes+1)).Error)
	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingTranscriptTooLong)

	_, err = e.svc.CreateMeeting(e.ctx, &types.CreateMeetingRequest{
		Title: "t", RawTranscript: strings.Repeat("字", types.MeetingMaxTranscriptRunes+1),
	})
	assert.ErrorIs(t, err, types.ErrMeetingTranscriptTooLong)
}

func TestMeetingService_DuplicateGenerateIsAConflictAndQueuesOnce(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("重复提交", mtSampleTranscript)

	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingGenerating)
	assert.Equal(t, 1, e.enq.count(), "the second click queued nothing")

	// A generating meeting is locked for edits.
	_, err = e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
	_, err = e.svc.CreateRisk(e.ctx, m.ID, &types.MeetingRiskPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
}

func TestMeetingService_ConcurrentGenerateHasOneWinner(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("并发提交", mtSampleTranscript)

	const callers = 8
	var wg sync.WaitGroup
	var wins, conflicts, other atomic.Int32
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
			switch {
			case err == nil:
				wins.Add(1)
			case errors.Is(err, types.ErrMeetingGenerating):
				conflicts.Add(1)
			default:
				other.Add(1)
				t.Logf("unexpected error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	assert.EqualValues(t, 1, wins.Load())
	assert.EqualValues(t, callers-1, conflicts.Load())
	assert.EqualValues(t, 0, other.Load())
	assert.Equal(t, 1, e.enq.count(), "exactly one task for one generation")
}

func TestMeetingService_StaleGeneratingMeetingCanBeTakenOverAndTheOldResultIsDropped(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("卡住的会议", mtSampleTranscript)
	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)
	oldPayload := e.payload()

	// Not stale yet.
	e.clock = e.clock.Add(types.MeetingGenerationStaleAfter - time.Minute)
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingGenerating)

	// Stale: a new request takes over with the next version.
	e.clock = e.clock.Add(2 * time.Minute)
	res, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, res.GenerationVersion)

	// The first worker finally finishes: its result is dropped silently.
	require.NoError(t, e.svc.RunExtraction(context.Background(), oldPayload))
	still := e.get(m.ID)
	assert.Equal(t, types.MeetingStatusGenerating, still.Status, "v1's result did not land")
	assert.Empty(t, still.ActionItems)

	// The current worker lands normally.
	require.NoError(t, e.work())
	assert.Equal(t, types.MeetingStatusGenerated, e.get(m.ID).Status)
}

func TestMeetingService_EnqueueFailureDoesNotLeaveTheMeetingGenerating(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("入队失败", mtSampleTranscript)
	e.enq.err = errors.New("redis: connection refused")

	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to enqueue meeting extraction task")

	got := e.get(m.ID)
	assert.Equal(t, types.MeetingStatusFailed, got.Status, "no task will ever run, so the meeting must not wait for one")
	assert.NotEmpty(t, got.GenerationError)
	failed := e.audit.find(types.AuditActionMeetingGenerationFailed)
	require.Len(t, failed, 1)
	assert.Equal(t, types.AuditOutcomeFailed, failed[0].Outcome)

	// The user can simply try again.
	e.enq.err = nil
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, e.get(m.ID).GenerationVersion)
}

func TestMeetingService_GenerateWithoutAQueueFailsLoudly(t *testing.T) {
	e := newMSEnv(t)
	e.svc.enqueuer = nil
	m := e.create("无队列", mtSampleTranscript)
	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.Error(t, err)
	assert.Equal(t, types.MeetingStatusDraft, e.get(m.ID).Status)
}

// ---------------------------------------------------------------------------
// Tests: manual edits and force_overwrite
// ---------------------------------------------------------------------------

func TestMeetingService_RegenerateNeedsForceAfterManualEdits(t *testing.T) {
	cases := map[string]func(e *msEnv, m *types.Meeting){
		"edited action item": func(e *msEnv, m *types.Meeting) {
			_, err := e.svc.UpdateActionItem(e.ctx, m.ID, m.ActionItems[0].ID, &types.MeetingActionItemPatch{Detail: mtStr("补充")})
			require.NoError(e.t, err)
		},
		"manual action item": func(e *msEnv, m *types.Meeting) {
			_, err := e.svc.CreateActionItem(e.ctx, m.ID, &types.MeetingActionItemPatch{Title: mtStr("我加的")})
			require.NoError(e.t, err)
		},
		"edited risk": func(e *msEnv, m *types.Meeting) {
			_, err := e.svc.UpdateRisk(e.ctx, m.ID, m.Risks[0].ID, &types.MeetingRiskPatch{Severity: msPtr(types.MeetingLevelLow)})
			require.NoError(e.t, err)
		},
		"edited summary": func(e *msEnv, m *types.Meeting) {
			_, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Summary: mtStr("人工改写的摘要")})
			require.NoError(e.t, err)
		},
		"edited conclusions": func(e *msEnv, m *types.Meeting) {
			_, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{
				Conclusions: []types.MeetingConclusion{{Content: "改过的结论"}},
			})
			require.NoError(e.t, err)
		},
		"progress on a task": func(e *msEnv, m *types.Meeting) {
			_, err := e.svc.UpdateActionItem(e.ctx, m.ID, m.ActionItems[0].ID, &types.MeetingActionItemPatch{Status: msPtr(types.MeetingActionInProgress)})
			require.NoError(e.t, err)
		},
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			e := newMSEnv(t)
			m := e.generated()
			edit(e, m)

			_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
			assert.ErrorIs(t, err, types.ErrMeetingHasManualEdits)
			assert.Equal(t, types.MeetingStatusGenerated, e.get(m.ID).Status, "the refusal changed nothing")
			assert.Equal(t, 1, e.enq.count())

			res, err := e.svc.GenerateMeeting(e.ctx, m.ID, &types.GenerateMeetingRequest{ForceOverwrite: true})
			require.NoError(t, err)
			assert.Equal(t, 2, res.GenerationVersion)
			require.NoError(t, e.work())
			after := e.get(m.ID)
			assert.Equal(t, types.MeetingStatusGenerated, after.Status)
			assert.Len(t, after.ActionItems, 3, "the model's items replaced everything, manual ones included")
			for _, a := range after.ActionItems {
				assert.Equal(t, types.MeetingItemSourceAI, a.Source)
				assert.False(t, a.IsEdited)
			}
		})
	}
}

func TestMeetingService_RegenerateWithoutEditsNeedsNoForce(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	// A plain re-save of identical minutes is not an edit.
	_, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{
		Summary: mtStr(m.Summary), Title: mtStr(m.Title),
	})
	require.NoError(t, err)

	res, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, res.GenerationVersion)
	require.NoError(t, e.work())
	assert.Equal(t, types.MeetingStatusGenerated, e.get(m.ID).Status)
}

func TestMeetingService_TypedMinutesOnADraftNeedForceToo(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("手写纪要", mtSampleTranscript)
	_, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Summary: mtStr("我自己写的摘要")})
	require.NoError(t, err)
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingHasManualEdits)
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, &types.GenerateMeetingRequest{ForceOverwrite: true})
	require.NoError(t, err)
}

// ---------------------------------------------------------------------------
// Tests: the worker
// ---------------------------------------------------------------------------

func TestMeetingService_WorkerPermanentFailureFailsTheMeetingAndSkipsRetry(t *testing.T) {
	secret := "SECRET-TRANSCRIPT-FRAGMENT"
	cases := map[string]error{
		"truncated": ErrMeetingExtractTruncated,
		"invalid":   ErrMeetingExtractInvalidOutput,
		"no model":  ErrModelNotFound,
	}
	for name, cause := range cases {
		t.Run(name, func(t *testing.T) {
			e := newMSEnv(t)
			e.svc.engine = msEngineFunc(func(context.Context, *MeetingExtractInput) (*MeetingExtractResult, error) {
				return nil, errors.Join(cause, errors.New("model said: "+secret))
			})
			m := e.create("会失败", mtSampleTranscript)
			_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
			require.NoError(t, err)

			err = e.work()
			require.Error(t, err)
			assert.True(t, IsMeetingTaskPermanent(err), "the asynq handler turns this into SkipRetry")
			assert.ErrorIs(t, err, cause)

			got := e.get(m.ID)
			assert.Equal(t, types.MeetingStatusFailed, got.Status, "failure is recorded before the error is returned")
			assert.NotEmpty(t, got.GenerationError)
			assert.NotContains(t, got.GenerationError, secret, "model output never reaches the user-visible reason")
			failed := e.audit.find(types.AuditActionMeetingGenerationFailed)
			require.Len(t, failed, 1)
			assert.NotContains(t, string(failed[0].Details), secret)

			// A failed meeting can be generated again.
			e.svc.engine = NewMeetingExtractor(e.models)
			_, err = e.svc.GenerateMeeting(e.ctx, m.ID, nil)
			require.NoError(t, err)
			require.NoError(t, e.work())
			assert.Equal(t, types.MeetingStatusGenerated, e.get(m.ID).Status)
			assert.Empty(t, e.get(m.ID).GenerationError, "a new generation clears the old error")
		})
	}
}

func TestMeetingService_WorkerTransientFailureLeavesTheMeetingForTheRetry(t *testing.T) {
	e := newMSEnv(t)
	var calls int
	e.svc.engine = msEngineFunc(func(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("429 rate limited")
		}
		return NewMeetingExtractor(e.models).Extract(ctx, in)
	})
	m := e.create("限流", mtSampleTranscript)
	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)

	err = e.work()
	require.Error(t, err)
	assert.False(t, IsMeetingTaskPermanent(err), "a rate limit is worth retrying")
	assert.Equal(t, types.MeetingStatusGenerating, e.get(m.ID).Status, "still waiting for the retry")
	assert.Empty(t, e.audit.find(types.AuditActionMeetingGenerationFailed))

	// asynq retries the same task.
	require.NoError(t, e.work())
	assert.Equal(t, types.MeetingStatusGenerated, e.get(m.ID).Status)
}

func TestMeetingService_WorkerDropsStaleDeletedAndRepeatedTasks(t *testing.T) {
	var extractCalls atomic.Int32
	counting := func(e *msEnv) {
		e.svc.engine = msEngineFunc(func(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error) {
			extractCalls.Add(1)
			return NewMeetingExtractor(e.models).Extract(ctx, in)
		})
	}

	t.Run("already generated", func(t *testing.T) {
		e := newMSEnv(t)
		counting(e)
		extractCalls.Store(0)
		m := e.create("重复投递", mtSampleTranscript)
		_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
		require.NoError(t, err)
		require.NoError(t, e.work())
		before := e.get(m.ID)
		require.EqualValues(t, 1, extractCalls.Load())

		// asynq delivers the same task a second time (at-least-once).
		require.NoError(t, e.work())
		assert.EqualValues(t, 1, extractCalls.Load(), "no second model call")
		assert.Equal(t, before.ActionItems[0].ID, e.get(m.ID).ActionItems[0].ID, "children were not rewritten")
	})

	t.Run("meeting deleted while queued", func(t *testing.T) {
		e := newMSEnv(t)
		counting(e)
		extractCalls.Store(0)
		m := e.create("被删除", mtSampleTranscript)
		_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
		require.NoError(t, err)
		require.NoError(t, e.svc.DeleteMeeting(e.ctx, m.ID))
		require.NoError(t, e.work(), "nothing to retry for a meeting that no longer exists")
		assert.EqualValues(t, 0, extractCalls.Load())
	})

	t.Run("meeting deleted while the model runs", func(t *testing.T) {
		e := newMSEnv(t)
		m := e.create("跑到一半被删", mtSampleTranscript)
		_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
		require.NoError(t, err)
		e.svc.engine = msEngineFunc(func(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error) {
			require.NoError(t, e.svc.DeleteMeeting(e.ctx, m.ID))
			return NewMeetingExtractor(e.models).Extract(ctx, in)
		})
		require.NoError(t, e.work())
		assert.Empty(t, e.audit.find(types.AuditActionMeetingGenerated))
	})

	t.Run("invalid payload", func(t *testing.T) {
		e := newMSEnv(t)
		for _, p := range []*types.MeetingExtractPayload{
			nil, {}, {TenantID: 1, MeetingID: "m"}, {MeetingID: "m", GenerationVersion: 1},
		} {
			err := e.svc.RunExtraction(context.Background(), p)
			assert.True(t, IsMeetingTaskPermanent(err), "%+v", p)
		}
	})

	t.Run("another tenant's payload cannot touch the meeting", func(t *testing.T) {
		e := newMSEnv(t)
		m := e.create("跨租户", mtSampleTranscript)
		_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
		require.NoError(t, err)
		forged := e.payload()
		forged.TenantID = e.other
		require.NoError(t, e.svc.RunExtraction(context.Background(), forged))
		assert.Equal(t, types.MeetingStatusGenerating, e.get(m.ID).Status)
		assert.Empty(t, e.get(m.ID).Summary)
	})
}

func TestMeetingService_WorkerPassesTheMeetingContextToTheEngine(t *testing.T) {
	e := newMSEnv(t)
	var seen *MeetingExtractInput
	var tenantInCtx uint64
	e.svc.engine = msEngineFunc(func(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error) {
		seen = in
		tenantInCtx, _ = types.TenantIDFromContext(ctx)
		return NewMeetingExtractor(e.models).Extract(ctx, in)
	})
	day := mtDay(t, "2026-12-03")
	m, err := e.svc.CreateMeeting(e.ctx, &types.CreateMeetingRequest{
		Title: "上下文", MeetingDate: &day, ProjectName: "P", CustomerName: "C",
		DepartmentName: "D", Participants: []string{"张三", "李四"}, RawTranscript: mtSampleTranscript,
	})
	require.NoError(t, err)
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, &types.GenerateMeetingRequest{ModelID: "model-other"})
	require.NoError(t, err)
	require.NoError(t, e.work())

	require.NotNil(t, seen)
	assert.Equal(t, "model-other", seen.ModelID)
	assert.Equal(t, "上下文", seen.Title)
	assert.Equal(t, "2026-12-03", seen.MeetingDate.String())
	assert.Equal(t, []string{"张三", "李四"}, seen.Participants)
	assert.Equal(t, "P", seen.ProjectName)
	assert.Equal(t, "C", seen.CustomerName)
	assert.Equal(t, "D", seen.DepartmentName)
	assert.Equal(t, mtSampleTranscript, seen.Transcript)
	assert.Equal(t, e.tenant, tenantInCtx, "the worker rebuilds the tenant scope the model service needs")

	done := e.audit.find(types.AuditActionMeetingGenerated)
	require.Len(t, done, 1)
	assert.Equal(t, "user-1", done[0].ActorUserID, "attributed to the requester")
	assert.Contains(t, string(done[0].Details), `"trigger":"worker"`)
}

func TestMeetingService_DeadLetterCallbackFailsOnlyTheMatchingGeneration(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("死信", mtSampleTranscript)
	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)
	v1 := e.payload()

	// The first run goes stale and a second generation takes the meeting over.
	e.clock = e.clock.Add(types.MeetingGenerationStaleAfter + time.Minute)
	_, err = e.svc.GenerateMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)
	p := e.payload()
	require.Equal(t, 2, p.GenerationVersion)

	// v1's dead letter must not clobber the current run.
	require.NoError(t, e.svc.MarkExtractionFailed(context.Background(), v1, "boom"))
	assert.Equal(t, types.MeetingStatusGenerating, e.get(m.ID).Status)
	assert.Empty(t, e.audit.find(types.AuditActionMeetingGenerationFailed))

	require.NoError(t, e.svc.MarkExtractionFailed(context.Background(), p, "429 rate limited"))
	got := e.get(m.ID)
	assert.Equal(t, types.MeetingStatusFailed, got.Status)
	assert.Contains(t, got.GenerationError, "429 rate limited")
	assert.Len(t, e.audit.find(types.AuditActionMeetingGenerationFailed), 1)

	// Idempotent: a second callback (or one for a finished meeting) is a no-op.
	require.NoError(t, e.svc.MarkExtractionFailed(context.Background(), p, "again"))
	assert.Len(t, e.audit.find(types.AuditActionMeetingGenerationFailed), 1)
	assert.NotContains(t, e.get(m.ID).GenerationError, "again")

	// A meeting that no longer exists is not an error either.
	require.NoError(t, e.svc.DeleteMeeting(e.ctx, m.ID))
	require.NoError(t, e.svc.MarkExtractionFailed(context.Background(), p, "gone"))

	assert.Error(t, e.svc.MarkExtractionFailed(context.Background(), &types.MeetingExtractPayload{}, "x"))

	long := strings.Repeat("长", 5000)
	m2 := e.create("长错误", mtSampleTranscript)
	_, err = e.svc.GenerateMeeting(e.ctx, m2.ID, nil)
	require.NoError(t, err)
	require.NoError(t, e.svc.MarkExtractionFailed(context.Background(), e.payload(), long))
	assert.LessOrEqual(t, len([]rune(e.get(m2.ID).GenerationError)), meetingMaxFailureRunes+60, "the stored reason is bounded")
}

func TestMeetingService_DeadLetterAfterAFailedGenerationDoesNotReopenAConfirmedOne(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	oldPayload := e.payload()
	_, err := e.svc.ConfirmMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)

	// A late dead letter of the finished v1 task arrives.
	require.NoError(t, e.svc.MarkExtractionFailed(context.Background(), oldPayload, "late"))
	assert.Equal(t, types.MeetingStatusConfirmed, e.get(m.ID).Status)
}

// ---------------------------------------------------------------------------
// Tests: CRUD and validation
// ---------------------------------------------------------------------------

func TestMeetingService_CreateValidatesAndDefaults(t *testing.T) {
	e := newMSEnv(t)
	bad := []*types.CreateMeetingRequest{
		nil,
		{Title: "   "},
		{Title: strings.Repeat("长", 256)},
		{Title: "t", ProjectName: strings.Repeat("长", 129)},
	}
	for i, req := range bad {
		_, err := e.svc.CreateMeeting(e.ctx, req)
		assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, "case %d", i)
	}

	// Without a date the meeting gets today's date.
	today, err := e.svc.CreateMeeting(e.ctx, &types.CreateMeetingRequest{Title: "今天"})
	require.NoError(t, err)
	assert.Equal(t, types.NewDateOnly(e.clock).String(), today.MeetingDate.String())

	date := mtDay(t, "2026-11-30")
	m, err := e.svc.CreateMeeting(e.ctx, &types.CreateMeetingRequest{
		Title: "t", MeetingDate: &date, Participants: []string{" 张三 ", "", "李四"},
	})
	require.NoError(t, err)
	assert.Equal(t, "2026-11-30", m.MeetingDate.String())
	assert.Equal(t, types.StringArray{"张三", "李四"}, m.Participants)
	assert.Equal(t, types.MeetingArchiveNotArchived, m.ArchiveStatus)
}

func TestMeetingService_UpdateAppliesPartialChangesAndOnlyAuditsRealOnes(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("原标题", mtSampleTranscript)

	got, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{
		ProjectName:  mtStr("  项目甲  "),
		Participants: []string{"赵六"},
		Discussions:  []types.MeetingDiscussion{{Topic: " 架构 ", Points: []string{" 复用 ", "", "拆表"}}},
		Conclusions:  []types.MeetingConclusion{{Content: " 甲 "}, {ID: "c-1", Content: "乙"}, {Content: "丙"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "原标题", got.Title, "untouched fields stay")
	assert.Equal(t, "项目甲", got.ProjectName)
	assert.Equal(t, types.StringArray{"赵六"}, got.Participants)
	assert.Equal(t, mtSampleTranscript, got.RawTranscript)
	require.Len(t, got.Discussions, 1)
	assert.Equal(t, "架构", got.Discussions[0].Topic)
	assert.Equal(t, []string{"复用", "拆表"}, got.Discussions[0].Points)
	require.Len(t, got.Conclusions, 3)
	assert.Equal(t, []string{"c-2", "c-1", "c-3"}, []string{got.Conclusions[0].ID, got.Conclusions[1].ID, got.Conclusions[2].ID},
		"missing ids are filled with the first free c-N and never collide")
	assert.Equal(t, "甲", got.Conclusions[0].Content)

	upd := e.audit.find(types.AuditActionMeetingUpdated)
	require.Len(t, upd, 1)
	assert.Contains(t, string(upd[0].Details), "project_name")
	assert.Contains(t, string(upd[0].Details), "participants")
	assert.NotContains(t, string(upd[0].Details), "项目甲", "field names only, never values")

	// Re-sending identical values changes nothing and writes no audit row.
	before := e.get(m.ID).UpdatedAt
	again, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{ProjectName: mtStr("项目甲"), Participants: []string{"赵六"}})
	require.NoError(t, err)
	assert.True(t, before.Equal(again.UpdatedAt))
	assert.Len(t, e.audit.find(types.AuditActionMeetingUpdated), 1)

	// [] clears, nil keeps.
	cleared, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Participants: []string{}, Discussions: []types.MeetingDiscussion{}})
	require.NoError(t, err)
	assert.Empty(t, cleared.Participants)
	assert.Empty(t, cleared.Discussions)
	assert.Len(t, cleared.Conclusions, 3)

	// A new transcript resets the digest.
	renewed, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{RawTranscript: mtStr("新的转写")})
	require.NoError(t, err)
	assert.Equal(t, 4, renewed.TranscriptLength)
	assert.NotEqual(t, m.TranscriptHash, renewed.TranscriptHash)
}

func TestMeetingService_UpdateRejectsBadInput(t *testing.T) {
	e := newMSEnv(t)
	m := e.create("t", mtSampleTranscript)
	bad := map[string]*types.UpdateMeetingRequest{
		"empty title":         {Title: mtStr("  ")},
		"long title":          {Title: mtStr(strings.Repeat("长", 256))},
		"cleared date":        {MeetingDate: &types.DateOnly{}},
		"empty topic":         {Discussions: []types.MeetingDiscussion{{Topic: " "}}},
		"empty conclusion":    {Conclusions: []types.MeetingConclusion{{Content: " "}}},
		"duplicate ids":       {Conclusions: []types.MeetingConclusion{{ID: "c-1", Content: "a"}, {ID: "c-1", Content: "b"}}},
		"inverted evidence":   {Conclusions: []types.MeetingConclusion{{Content: "a", MeetingEvidence: types.MeetingEvidence{LineStart: 5, LineEnd: 2}}}},
		"negative evidence":   {Discussions: []types.MeetingDiscussion{{Topic: "a", MeetingEvidence: types.MeetingEvidence{LineStart: -1}}}},
		"transcript too long": {RawTranscript: mtStr(strings.Repeat("字", types.MeetingMaxTranscriptRunes+1))},
	}
	for name, req := range bad {
		_, err := e.svc.UpdateMeeting(e.ctx, m.ID, req)
		assert.Error(t, err, name)
		assert.True(t, errors.Is(err, types.ErrMeetingInvalidInput) || errors.Is(err, types.ErrMeetingTranscriptTooLong), "%s: %v", name, err)
	}
	_, err := e.svc.UpdateMeeting(e.ctx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	assert.Equal(t, "t", e.get(m.ID).Title, "nothing leaked through")
}

func TestMeetingService_ListFiltersAndPagination(t *testing.T) {
	e := newMSEnv(t)
	for _, title := range []string{"甲会", "乙会", "丙会"} {
		e.create(title, mtSampleTranscript)
	}
	res, err := e.svc.ListMeetings(e.ctx, &types.MeetingListFilter{PageSize: 2})
	require.NoError(t, err)
	assert.EqualValues(t, 3, res.Total)
	assert.Len(t, res.Items, 2)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 2, res.PageSize)

	res, err = e.svc.ListMeetings(e.ctx, &types.MeetingListFilter{Keyword: "没有这个"})
	require.NoError(t, err)
	assert.NotNil(t, res.Items, "an empty page serialises as [] not null")
	assert.Empty(t, res.Items)

	_, err = e.svc.ListMeetings(e.ctx, &types.MeetingListFilter{Status: "bogus"})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)

	res, err = e.svc.ListMeetings(e.ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, types.MeetingListDefaultPageSize, res.PageSize)

	other, err := e.svc.ListMeetings(e.octx, nil)
	require.NoError(t, err)
	assert.EqualValues(t, 0, other.Total, "another tenant sees nothing")
}

func TestMeetingService_DeleteIsSoftAndAudited(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	require.NoError(t, e.svc.DeleteMeeting(e.ctx, m.ID))
	_, err := e.svc.GetMeeting(e.ctx, m.ID)
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	assert.ErrorIs(t, e.svc.DeleteMeeting(e.ctx, m.ID), types.ErrMeetingNotFound)
	assert.Len(t, e.audit.find(types.AuditActionMeetingDeleted), 1)

	// Deleting is allowed in any state, including a running generation.
	g := e.create("生成中删除", mtSampleTranscript)
	_, err = e.svc.GenerateMeeting(e.ctx, g.ID, nil)
	require.NoError(t, err)
	require.NoError(t, e.svc.DeleteMeeting(e.ctx, g.ID))
}

// ---------------------------------------------------------------------------
// Tests: action items
// ---------------------------------------------------------------------------

func TestMeetingService_ActionItemLinkageRules(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	unowned := m.ActionItems[2] // "登录接口性能优化": no owner, due 2026-12-07
	owned := m.ActionItems[0]   // owner 李四, due 2026-12-04

	// Typing an owner assigns it without an explicit status.
	got, err := e.svc.UpdateActionItem(e.ctx, m.ID, unowned.ID, &types.MeetingActionItemPatch{AssigneeName: mtStr("  赵六 ")})
	require.NoError(t, err)
	assert.Equal(t, "赵六", got.AssigneeName)
	assert.Equal(t, types.MeetingAssigneeAssigned, got.AssigneeStatus)
	assert.True(t, got.IsEdited)

	// Clearing the owner unassigns.
	got, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, &types.MeetingActionItemPatch{AssigneeName: mtStr("")})
	require.NoError(t, err)
	assert.Empty(t, got.AssigneeName)
	assert.Equal(t, types.MeetingAssigneeUnassigned, got.AssigneeStatus)

	// Ambiguous keeps the raw name; assigned without any name is refused.
	got, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, &types.MeetingActionItemPatch{
		AssigneeName: mtStr("开发"), AssigneeStatus: msPtr(types.MeetingAssigneeAmbiguous),
	})
	require.NoError(t, err)
	assert.Equal(t, "开发", got.AssigneeName)
	assert.Equal(t, types.MeetingAssigneeAmbiguous, got.AssigneeStatus)
	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, &types.MeetingActionItemPatch{
		AssigneeName: mtStr(""), AssigneeStatus: msPtr(types.MeetingAssigneeAssigned),
	})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, &types.MeetingActionItemPatch{
		AssigneeName: mtStr("王五"), AssigneeStatus: msPtr(types.MeetingAssigneeUnassigned),
	})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, "an owner and 'unassigned' contradict each other")

	// Due date linkage.
	got, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, &types.MeetingActionItemPatch{DueDate: &types.DateOnly{Time: mtDay(t, "2026-12-20").Time}})
	require.NoError(t, err)
	require.NotNil(t, got.DueDate)
	assert.Equal(t, "2026-12-20", got.DueDate.String())
	assert.Equal(t, types.MeetingDueDateSpecified, got.DueDateStatus)

	got, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, &types.MeetingActionItemPatch{DueDate: &types.DateOnly{}})
	require.NoError(t, err)
	assert.Nil(t, got.DueDate)
	assert.Equal(t, types.MeetingDueDateUnspecified, got.DueDateStatus)

	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, &types.MeetingActionItemPatch{DueDateStatus: msPtr(types.MeetingDueDateSpecified)})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, "'specified' needs a date")

	got, err = e.svc.UpdateActionItem(e.ctx, m.ID, unowned.ID, &types.MeetingActionItemPatch{
		DueDateStatus: msPtr(types.MeetingDueDateAmbiguous), DueDateRaw: mtStr("下周前后"),
	})
	require.NoError(t, err)
	assert.Nil(t, got.DueDate, "an ambiguous deadline carries no date")
	assert.Equal(t, "下周前后", got.DueDateRaw)

	// Field validation and ownership.
	for name, patch := range map[string]*types.MeetingActionItemPatch{
		"empty title":  {Title: mtStr(" ")},
		"bad priority": {Priority: msPtr(types.MeetingLevel("urgent"))},
		"bad status":   {Status: msPtr(types.MeetingActionStatus("later"))},
		"bad evidence": {EvidenceLineStart: msPtr(5), EvidenceLineEnd: msPtr(2)},
	} {
		_, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, patch)
		assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, name)
	}
	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, "no-such-item", &types.MeetingActionItemPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingActionItemNotFound)
	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, owned.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
}

func TestMeetingService_ManualActionItemsAndRisks(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()

	item, err := e.svc.CreateActionItem(e.ctx, m.ID, &types.MeetingActionItemPatch{
		Title: mtStr("  补充待办  "), AssigneeName: mtStr("王五"), DueDate: &types.DateOnly{Time: mtDay(t, "2026-12-10").Time},
		Priority: msPtr(types.MeetingLevelHigh),
	})
	require.NoError(t, err)
	assert.Equal(t, "补充待办", item.Title)
	assert.Equal(t, types.MeetingItemSourceManual, item.Source)
	assert.Equal(t, types.MeetingAssigneeAssigned, item.AssigneeStatus)
	assert.Equal(t, types.MeetingDueDateSpecified, item.DueDateStatus)
	assert.Equal(t, types.MeetingActionOpen, item.Status)
	assert.Equal(t, 4, item.SortOrder, "appended after the three generated ones")

	bare, err := e.svc.CreateActionItem(e.ctx, m.ID, &types.MeetingActionItemPatch{Title: mtStr("只有标题")})
	require.NoError(t, err)
	assert.Equal(t, types.MeetingAssigneeUnassigned, bare.AssigneeStatus)
	assert.Equal(t, types.MeetingDueDateUnspecified, bare.DueDateStatus)
	assert.Equal(t, types.MeetingLevelMedium, bare.Priority)

	_, err = e.svc.CreateActionItem(e.ctx, m.ID, &types.MeetingActionItemPatch{})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, "title is required on create")
	assert.ErrorIs(t, e.svc.DeleteActionItem(e.ctx, m.ID, "no-such-item"), types.ErrMeetingActionItemNotFound)
	require.NoError(t, e.svc.DeleteActionItem(e.ctx, m.ID, bare.ID))

	// Risks.
	risk, err := e.svc.CreateRisk(e.ctx, m.ID, &types.MeetingRiskPatch{Title: mtStr("新风险"), Severity: msPtr(types.MeetingLevelHigh)})
	require.NoError(t, err)
	assert.Equal(t, types.MeetingRiskKindRisk, risk.Kind)
	assert.Equal(t, types.MeetingItemSourceManual, risk.Source)
	assert.Equal(t, types.MeetingRiskOpen, risk.Status)

	upd, err := e.svc.UpdateRisk(e.ctx, m.ID, risk.ID, &types.MeetingRiskPatch{
		Kind: msPtr(types.MeetingRiskKindOpenQuestion), Status: msPtr(types.MeetingRiskResolved), OwnerName: mtStr(" 王五 "),
	})
	require.NoError(t, err)
	assert.Equal(t, types.MeetingRiskKindOpenQuestion, upd.Kind)
	assert.Equal(t, types.MeetingRiskResolved, upd.Status)
	assert.Equal(t, "王五", upd.OwnerName)
	assert.True(t, upd.IsEdited)

	for name, patch := range map[string]*types.MeetingRiskPatch{
		"bad kind":     {Kind: msPtr(types.MeetingRiskKind("note"))},
		"bad severity": {Severity: msPtr(types.MeetingLevel("huge"))},
		"bad status":   {Status: msPtr(types.MeetingRiskStatus("later"))},
		"empty title":  {Title: mtStr("")},
	} {
		_, err = e.svc.UpdateRisk(e.ctx, m.ID, risk.ID, patch)
		assert.ErrorIs(t, err, types.ErrMeetingInvalidInput, name)
	}
	_, err = e.svc.CreateRisk(e.ctx, m.ID, &types.MeetingRiskPatch{})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	_, err = e.svc.UpdateRisk(e.ctx, m.ID, "no-such-risk", &types.MeetingRiskPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingRiskNotFound)
	require.NoError(t, e.svc.DeleteRisk(e.ctx, m.ID, risk.ID))
	assert.ErrorIs(t, e.svc.DeleteRisk(e.ctx, m.ID, risk.ID), types.ErrMeetingRiskNotFound)

	final := e.get(m.ID)
	assert.Len(t, final.ActionItems, 4)
	assert.Len(t, final.Risks, 3)
}

func TestMeetingService_ProgressNeverTouchesAGeneratingMeeting(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	_, err := e.svc.GenerateMeeting(e.ctx, m.ID, &types.GenerateMeetingRequest{ForceOverwrite: true})
	require.NoError(t, err)
	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, m.ActionItems[0].ID, &types.MeetingActionItemPatch{Status: msPtr(types.MeetingActionDone)})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
}

// ---------------------------------------------------------------------------
// Tests: confirm
// ---------------------------------------------------------------------------

func TestMeetingService_ConfirmGuards(t *testing.T) {
	e := newMSEnv(t)

	draft := e.create("草稿", mtSampleTranscript)
	_, err := e.svc.ConfirmMeeting(e.ctx, draft.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState, "draft")

	gen := e.create("生成中", mtSampleTranscript)
	_, err = e.svc.GenerateMeeting(e.ctx, gen.ID, nil)
	require.NoError(t, err)
	_, err = e.svc.ConfirmMeeting(e.ctx, gen.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState, "generating")

	// A generated meeting whose minutes are completely empty has nothing to confirm.
	e.svc.engine = msEngineFunc(func(context.Context, *MeetingExtractInput) (*MeetingExtractResult, error) {
		return &MeetingExtractResult{Extraction: &types.MeetingExtraction{}, Meta: MeetingExtractMeta{ModelID: "model-default", Warnings: []string{}}}, nil
	})
	require.NoError(t, e.work())
	got := e.get(gen.ID)
	require.Equal(t, types.MeetingStatusGenerated, got.Status)
	_, err = e.svc.ConfirmMeeting(e.ctx, gen.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	assert.Equal(t, types.MeetingStatusGenerated, e.get(gen.ID).Status)

	// One manual item is enough content.
	_, err = e.svc.CreateActionItem(e.ctx, gen.ID, &types.MeetingActionItemPatch{Title: mtStr("唯一内容")})
	require.NoError(t, err)
	res, err := e.svc.ConfirmMeeting(e.ctx, gen.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Warnings.UnassignedActionCount)
	assert.Equal(t, 0, res.Warnings.OpenQuestionCount)
	assert.NotContains(t, string(e.audit.find(types.AuditActionMeetingConfirmed)[0].Details), "confirm_note")
}

func TestMeetingService_ConcurrentConfirmHasOneWinner(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	var wins, losses atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := e.svc.ConfirmMeeting(e.ctx, m.ID, nil)
			if err == nil {
				wins.Add(1)
			} else if errors.Is(err, types.ErrMeetingInvalidState) {
				losses.Add(1)
			} else {
				t.Errorf("unexpected: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	assert.EqualValues(t, 1, wins.Load())
	assert.EqualValues(t, 5, losses.Load())
	assert.Len(t, e.audit.find(types.AuditActionMeetingConfirmed), 1)
}

func TestMeetingService_UnconfirmGuards(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	_, err := e.svc.UnconfirmMeeting(e.ctx, m.ID)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState, "only a confirmed or archived meeting can be unconfirmed")
	_, err = e.svc.UnconfirmMeeting(e.ctx, "no-such-meeting")
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
}

// ---------------------------------------------------------------------------
// Tests: isolation and context
// ---------------------------------------------------------------------------

func TestMeetingService_AnotherTenantSeesNothingAndChangesNothing(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	item, risk := m.ActionItems[0], m.Risks[0]

	_, err := e.svc.GetMeeting(e.octx, m.ID)
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	_, err = e.svc.UpdateMeeting(e.octx, m.ID, &types.UpdateMeetingRequest{Title: mtStr("hijack")})
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	_, err = e.svc.GenerateMeeting(e.octx, m.ID, &types.GenerateMeetingRequest{ForceOverwrite: true})
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	_, err = e.svc.ConfirmMeeting(e.octx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	_, err = e.svc.UnconfirmMeeting(e.octx, m.ID)
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	assert.ErrorIs(t, e.svc.DeleteMeeting(e.octx, m.ID), types.ErrMeetingNotFound)
	_, err = e.svc.UpdateActionItem(e.octx, m.ID, item.ID, &types.MeetingActionItemPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	_, err = e.svc.UpdateActionItem(e.octx, m.ID, item.ID, &types.MeetingActionItemPatch{Status: msPtr(types.MeetingActionDone)})
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	_, err = e.svc.CreateActionItem(e.octx, m.ID, &types.MeetingActionItemPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	assert.ErrorIs(t, e.svc.DeleteActionItem(e.octx, m.ID, item.ID), types.ErrMeetingNotFound)
	_, err = e.svc.UpdateRisk(e.octx, m.ID, risk.ID, &types.MeetingRiskPatch{Title: mtStr("x")})
	assert.ErrorIs(t, err, types.ErrMeetingRiskNotFound, "a foreign risk id behaves like a missing one (both are 404)")
	assert.ErrorIs(t, e.svc.DeleteRisk(e.octx, m.ID, risk.ID), types.ErrMeetingNotFound)

	after := e.get(m.ID)
	assert.Equal(t, m.Title, after.Title)
	assert.Equal(t, types.MeetingStatusGenerated, after.Status)
	assert.Len(t, after.ActionItems, 3)
	assert.Equal(t, 1, e.enq.count(), "the foreign tenant queued nothing")
}

func TestMeetingService_RequiresATenantInTheContext(t *testing.T) {
	e := newMSEnv(t)
	bare := context.Background()
	_, err := e.svc.CreateMeeting(bare, &types.CreateMeetingRequest{Title: "t"})
	assert.ErrorIs(t, err, errMeetingNoTenant)
	_, err = e.svc.GetMeeting(bare, "x")
	assert.ErrorIs(t, err, errMeetingNoTenant)
	_, err = e.svc.ListMeetings(bare, nil)
	assert.ErrorIs(t, err, errMeetingNoTenant)
	_, err = e.svc.GenerateMeeting(bare, "x", nil)
	assert.ErrorIs(t, err, errMeetingNoTenant)
	assert.ErrorIs(t, e.svc.DeleteMeeting(bare, "x"), errMeetingNoTenant)
	_, err = e.svc.ConfirmMeeting(bare, "x", nil)
	assert.ErrorIs(t, err, errMeetingNoTenant)
	zero := context.WithValue(bare, types.TenantIDContextKey, uint64(0))
	_, err = e.svc.GetMeeting(zero, "x")
	assert.ErrorIs(t, err, errMeetingNoTenant)
}

func TestMeetingService_DetailNeverExposesRawAIOutputButItIsStored(t *testing.T) {
	e := newMSEnv(t)
	m := e.generated()
	assert.Nil(t, m.RawAIOutput)

	stored, err := e.repo.GetMeeting(context.Background(), e.tenant, m.ID)
	require.NoError(t, err)
	require.NotEmpty(t, stored.RawAIOutput, "kept for edit detection")
	var raw struct {
		Extraction *types.MeetingExtraction `json:"extraction"`
		Meta       MeetingExtractMeta       `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(stored.RawAIOutput, &raw))
	require.NotNil(t, raw.Extraction)
	assert.Equal(t, "model-default", raw.Meta.ModelID)

	body, err := json.Marshal(m)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "raw_ai_output")
	assert.Contains(t, string(body), `"action_items":[`)
}

func msPtr[T any](v T) *T { return &v }

// msArchiveless completes meetingService with the one method meeting_archive.go
// will add, so a compile error here means a signature drifted from
// interfaces.MeetingService. Remove it when ArchiveMeeting exists.
type msArchiveless struct{ *meetingService }

func (msArchiveless) ArchiveMeeting(context.Context, string, *types.ArchiveMeetingRequest) (*types.ArchiveMeetingResult, error) {
	return nil, errors.New("not implemented")
}

var _ interfaces.MeetingService = msArchiveless{}
