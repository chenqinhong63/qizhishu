package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// These tests drive ArchiveMeeting on the real repository and migrations
// (SQLite); only the knowledge base, tag and knowledge services are faked.
// The fake KnowledgeService records the order of its calls, which is what
// proves the draft -> metadata -> folder -> publish sequence the design needs.

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

type maKBs struct {
	interfaces.KnowledgeBaseService
	mu    sync.Mutex
	byID  map[string]*types.KnowledgeBase
	calls int
}

func (k *maKBs) GetKnowledgeBaseByID(_ context.Context, id string) (*types.KnowledgeBase, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls++
	kb, ok := k.byID[id]
	if !ok {
		return nil, repository.ErrKnowledgeBaseNotFound
	}
	copied := *kb
	return &copied, nil
}

type maTags struct {
	interfaces.KnowledgeTagService
	mu           sync.Mutex
	seq          int
	byKey        map[string]*types.KnowledgeTag // kbID|name
	byID         map[string]*types.KnowledgeTag
	conflictOnce map[string]bool
	err          error
	calls        []string
}

func newMATags() *maTags {
	return &maTags{
		byKey: map[string]*types.KnowledgeTag{}, byID: map[string]*types.KnowledgeTag{}, conflictOnce: map[string]bool{},
	}
}

func (t *maTags) create(kbID, name string) *types.KnowledgeTag {
	t.seq++
	tag := &types.KnowledgeTag{ID: fmt.Sprintf("tag-%d", t.seq), KnowledgeBaseID: kbID, Name: name}
	t.byKey[kbID+"|"+name] = tag
	t.byID[tag.ID] = tag
	return tag
}

func (t *maTags) FindOrCreateTagByName(_ context.Context, kbID, name string) (*types.KnowledgeTag, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(t.calls, name)
	if t.err != nil {
		return nil, t.err
	}
	if tag, ok := t.byKey[kbID+"|"+name]; ok {
		return tag, nil
	}
	tag := t.create(kbID, name)
	if t.conflictOnce[name] {
		delete(t.conflictOnce, name)
		return nil, apperrors.NewConflictError("标签名称已存在") // somebody else won the insert
	}
	return tag, nil
}

func (t *maTags) names(ids []string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, t.byID[id].Name)
	}
	return out
}

func (t *maTags) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.byID)
}

type maDoc struct {
	types.Knowledge
	content     string
	status      string
	metadataAt  string // document status when the metadata was written
	folder      string
	publishes   int
	contentSeen []string
}

type maKnowledge struct {
	interfaces.KnowledgeService
	tags *maTags

	mu    sync.Mutex
	seq   int
	docs  map[string]*maDoc
	ops   []string
	fail  map[string]error // op name -> error, until cleared
	delay time.Duration    // slows create so concurrent runs overlap
	// onCreate runs inside CreateKnowledgeFromManual before it answers.
	onCreate func(ctx context.Context) error
}

func newMAKnowledge(tags *maTags) *maKnowledge {
	return &maKnowledge{tags: tags, docs: map[string]*maDoc{}, fail: map[string]error{}}
}

func (k *maKnowledge) record(op string) { k.ops = append(k.ops, op) }

func (k *maKnowledge) opCount(op string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	n := 0
	for _, o := range k.ops {
		if o == op {
			n++
		}
	}
	return n
}

func (k *maKnowledge) opList() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.ops...)
}

func (k *maKnowledge) setFail(op string, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err == nil {
		delete(k.fail, op)
		return
	}
	k.fail[op] = err
}

func (k *maKnowledge) doc(id string) *maDoc {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.docs[id]
}

func (k *maKnowledge) docCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.docs)
}

func (k *maKnowledge) onlyDoc(t *testing.T) *maDoc {
	t.Helper()
	k.mu.Lock()
	defer k.mu.Unlock()
	require.Len(t, k.docs, 1)
	for _, d := range k.docs {
		return d
	}
	return nil
}

func (k *maKnowledge) CreateKnowledgeFromManual(
	ctx context.Context, kbID string, p *types.ManualKnowledgePayload, channel string,
) (*types.Knowledge, error) {
	if k.delay > 0 {
		time.Sleep(k.delay)
	}
	if k.onCreate != nil {
		if err := k.onCreate(ctx); err != nil {
			return nil, err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.fail["create"]; err != nil {
		return nil, err
	}
	k.record("create:" + p.Status) // only documents that exist are counted
	k.seq++
	d := &maDoc{content: p.Content, status: p.Status}
	d.ID = fmt.Sprintf("know-%d", k.seq)
	d.KnowledgeBaseID = kbID
	d.Type = types.KnowledgeTypeManual
	d.Title = p.Title
	d.Channel = channel
	for _, id := range p.TagIDs {
		d.Tags = append(d.Tags, k.tags.byID[id])
	}
	k.docs[d.ID] = d
	copied := d.Knowledge
	return &copied, nil
}

func (k *maKnowledge) GetKnowledgeByID(_ context.Context, id string) (*types.Knowledge, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	d, ok := k.docs[id]
	if !ok {
		return nil, repository.ErrKnowledgeNotFound
	}
	copied := d.Knowledge
	copied.Tags = append([]*types.KnowledgeTag(nil), d.Tags...)
	return &copied, nil
}

func (k *maKnowledge) SetKnowledgeTags(_ context.Context, id string, tagIDs []string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.record("tags")
	if err := k.fail["tags"]; err != nil {
		return err
	}
	d := k.docs[id]
	d.Tags = nil
	for _, tid := range tagIDs {
		d.Tags = append(d.Tags, k.tags.byID[tid])
	}
	return nil
}

func (k *maKnowledge) UpdateKnowledge(_ context.Context, upd *types.Knowledge) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.record("metadata")
	if err := k.fail["metadata"]; err != nil {
		return err
	}
	d, ok := k.docs[upd.ID]
	if !ok {
		return repository.ErrKnowledgeNotFound
	}
	d.CustomMetadata = upd.CustomMetadata
	d.metadataAt = d.status
	return nil
}

func (k *maKnowledge) MoveKnowledgeToFolder(_ context.Context, kbID string, ids []string, folder string) (int64, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.record("move")
	if err := k.fail["move"]; err != nil {
		return 0, err
	}
	for _, id := range ids {
		d := k.docs[id]
		if d == nil || d.KnowledgeBaseID != kbID {
			return 0, apperrors.NewForbiddenError("knowledge outside target KB")
		}
		d.folder = folder
		d.contentSeen = append(d.contentSeen, "moved-while:"+d.status)
	}
	return int64(len(ids)), nil
}

func (k *maKnowledge) UpdateManualKnowledge(_ context.Context, id string, p *types.ManualKnowledgePayload) (*types.Knowledge, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.record("update:" + p.Status)
	if err := k.fail["publish"]; err != nil {
		return nil, err
	}
	d, ok := k.docs[id]
	if !ok {
		return nil, repository.ErrKnowledgeNotFound
	}
	d.content, d.status, d.Title = p.Content, p.Status, p.Title
	if p.Status == types.ManualKnowledgeStatusPublish {
		d.publishes++
	}
	copied := d.Knowledge
	return &copied, nil
}

func (k *maKnowledge) DeleteKnowledge(_ context.Context, id string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.record("delete")
	delete(k.docs, id)
	return nil
}

// maRepo lets a test make one repository call fail.
type maRepo struct {
	interfaces.MeetingRepository
	setTargetErr error
}

func (r *maRepo) SetArchiveTarget(ctx context.Context, tenantID uint64, id, kbID, knowledgeID string) error {
	if r.setTargetErr != nil {
		return r.setTargetErr
	}
	return r.MeetingRepository.SetArchiveTarget(ctx, tenantID, id, kbID, knowledgeID)
}

// ---------------------------------------------------------------------------
// Environment
// ---------------------------------------------------------------------------

type maEnv struct {
	*msEnv
	kbs     *maKBs
	tags    *maTags
	kn      *maKnowledge
	kb      *types.KnowledgeBase // the usual target
	kb2     *types.KnowledgeBase // a second document KB of the same tenant
	faq     *types.KnowledgeBase
	foreign *types.KnowledgeBase // owned by another tenant
	plain   context.Context      // tenant under test, but no KB grant
}

func newMAEnv(t *testing.T) *maEnv {
	t.Helper()
	base := newMSEnv(t)
	e := &maEnv{msEnv: base, plain: base.ctx}
	e.kb = &types.KnowledgeBase{ID: "kb-main", TenantID: e.tenant, Type: types.KnowledgeBaseTypeDocument}
	e.kb2 = &types.KnowledgeBase{ID: "kb-second", TenantID: e.tenant, Type: types.KnowledgeBaseTypeDocument}
	e.faq = &types.KnowledgeBase{ID: "kb-faq", TenantID: e.tenant, Type: types.KnowledgeBaseTypeFAQ}
	e.foreign = &types.KnowledgeBase{ID: "kb-foreign", TenantID: e.other, Type: types.KnowledgeBaseTypeDocument}
	e.kbs = &maKBs{byID: map[string]*types.KnowledgeBase{}}
	for _, kb := range []*types.KnowledgeBase{e.kb, e.kb2, e.faq, e.foreign} {
		e.kbs.byID[kb.ID] = kb
	}
	e.tags = newMATags()
	e.kn = newMAKnowledge(e.tags)
	e.svc.kbs, e.svc.knowledge, e.svc.tags = e.kbs, e.kn, e.tags
	// The HTTP layer resolves the grant for the target KB; the tests play that
	// part for the usual target and use e.plain for "no grant".
	e.ctx = e.ctxFor(e.kb)
	return e
}

func (e *maEnv) ctxFor(kb *types.KnowledgeBase) context.Context {
	e.t.Helper()
	ctx, err := access.WithKBTaskWrite(e.plain, kb, kb.TenantID)
	require.NoError(e.t, err)
	return ctx
}

// confirmed returns a confirmed meeting with the given dimensions.
func (e *maEnv) confirmed(project, customer, department string) *types.Meeting {
	e.t.Helper()
	m := e.generated()
	_, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{
		ProjectName: &project, CustomerName: &customer, DepartmentName: &department,
	})
	require.NoError(e.t, err)
	_, err = e.svc.ConfirmMeeting(e.ctx, m.ID, nil)
	require.NoError(e.t, err)
	got := e.get(m.ID)
	require.Equal(e.t, types.MeetingStatusConfirmed, got.Status)
	return got
}

func (e *maEnv) archive(id string, kb *types.KnowledgeBase, mut ...func(*types.ArchiveMeetingRequest)) (*types.ArchiveMeetingResult, error) {
	req := &types.ArchiveMeetingRequest{KnowledgeBaseID: kb.ID}
	for _, m := range mut {
		m(req)
	}
	return e.svc.ArchiveMeeting(e.ctxFor(kb), id, req)
}

func (e *maEnv) mustArchive(id string, kb *types.KnowledgeBase, mut ...func(*types.ArchiveMeetingRequest)) *types.ArchiveMeetingResult {
	e.t.Helper()
	res, err := e.archive(id, kb, mut...)
	require.NoError(e.t, err)
	return res
}

func (e *maEnv) setMeetingState(id string, status types.MeetingStatus, archive types.MeetingArchiveStatus) {
	e.t.Helper()
	require.NoError(e.t, e.db.Model(&types.Meeting{}).Where("id = ?", id).
		Updates(map[string]any{"status": string(status), "archive_status": string(archive)}).Error)
}

func (e *maEnv) unconfirmAndEdit(id string, summary string) {
	e.t.Helper()
	_, err := e.svc.UnconfirmMeeting(e.ctx, id)
	require.NoError(e.t, err)
	_, err = e.svc.UpdateMeeting(e.ctx, id, &types.UpdateMeetingRequest{Summary: &summary})
	require.NoError(e.t, err)
	_, err = e.svc.ConfirmMeeting(e.ctx, id, nil)
	require.NoError(e.t, err)
}

func tagIDsOf(d *maDoc) []string {
	ids := make([]string, 0, len(d.Tags))
	for _, t := range d.Tags {
		ids = append(ids, t.ID)
	}
	return ids
}

func maAppErrorCode(t *testing.T, err error) int {
	t.Helper()
	var appErr *apperrors.AppError
	require.True(t, errors.As(err, &appErr), "expected an AppError, got %T: %v", err, err)
	return appErr.HTTPCode
}

func maMetadata(t *testing.T, d *maDoc) map[string]any {
	t.Helper()
	var md map[string]any
	require.NoError(t, json.Unmarshal(d.CustomMetadata, &md))
	return md
}

// ---------------------------------------------------------------------------
// Tests: the happy path
// ---------------------------------------------------------------------------

func TestMeetingArchive_ArchivesIntoTheKnowledgeBaseInTheRightOrder(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("WeKnora企业版", "内部研发", "AI平台部")

	res := e.mustArchive(m.ID, e.kb, func(r *types.ArchiveMeetingRequest) {
		r.FolderPath = "会议纪要/WeKnora企业版"
		r.ExtraTagNames = []string{" 需求评审 ", "type:会议纪要", "需求评审", ""}
	})

	// The response and the stored meeting agree.
	doc := e.kn.onlyDoc(t)
	assert.Equal(t, m.ID, res.MeetingID)
	assert.Equal(t, types.MeetingStatusArchived, res.Status)
	assert.Equal(t, types.MeetingArchiveArchived, res.ArchiveStatus)
	assert.Equal(t, e.kb.ID, res.ArchivedKBID)
	assert.Equal(t, doc.ID, res.ArchivedKnowledgeID)
	assert.False(t, res.ArchivedAt.IsZero())
	assert.Equal(t,
		[]string{"type:会议纪要", "project:WeKnora企业版", "customer:内部研发", "department:AI平台部", "需求评审"},
		res.TagsAttached, "fixed order, duplicates and blanks dropped")

	got := e.get(m.ID)
	assert.Equal(t, types.MeetingStatusArchived, got.Status)
	assert.Equal(t, types.MeetingArchiveArchived, got.ArchiveStatus)
	assert.Equal(t, e.kb.ID, got.ArchivedKBID)
	assert.Equal(t, doc.ID, got.ArchivedKnowledgeID)
	require.NotNil(t, got.ArchivedAt)
	assert.Empty(t, got.ArchiveError)

	// Draft first, then metadata and folder while still a draft, then publish:
	// no indexing can start before the document is complete.
	assert.Equal(t, []string{"create:draft", "metadata", "move", "update:publish"}, e.kn.opList())
	assert.Equal(t, types.ManualKnowledgeStatusDraft, doc.metadataAt, "metadata is written while the document is a draft")
	assert.Equal(t, []string{"moved-while:draft"}, doc.contentSeen)
	assert.Equal(t, types.ManualKnowledgeStatusPublish, doc.status)
	assert.Equal(t, "会议纪要/WeKnora企业版", doc.folder)

	// The document itself.
	assert.Equal(t, types.MeetingKnowledgeChannel, doc.Channel)
	assert.Equal(t, e.kb.ID, doc.KnowledgeBaseID)
	assert.Equal(t, "MVP 排期会（2026-12-03）", doc.Title)
	var tagNames []string
	for _, tag := range doc.Tags {
		tagNames = append(tagNames, tag.Name)
	}
	assert.Equal(t, res.TagsAttached, tagNames)

	md := maMetadata(t, doc)
	assert.Equal(t, map[string]any{
		"source_type":  "meeting_minutes",
		"meeting_id":   m.ID,
		"meeting_date": "2026-12-03",
		"project":      "WeKnora企业版",
		"customer":     "内部研发",
		"department":   "AI平台部",
		"confirmed_by": "user-1",
	}, md)

	// The content is the canonical rendering of the stored minutes.
	detail, err := e.repo.GetMeetingDetail(e.ctx, e.tenant, m.ID)
	require.NoError(t, err)
	assert.Equal(t, RenderMeetingMarkdown(detail), doc.content)

	// Audit: ids and counts only, never the minutes.
	logs := e.audit.find(types.AuditActionMeetingArchived)
	require.Len(t, logs, 1)
	assert.Equal(t, types.AuditOutcomeSuccess, logs[0].Outcome)
	assert.Equal(t, m.ID, logs[0].ScopeID)
	body := string(logs[0].Details)
	assert.Contains(t, body, doc.ID)
	assert.NotContains(t, body, "后端接口")
	assert.NotContains(t, body, got.Summary)
	assert.Empty(t, e.audit.find(types.AuditActionMeetingArchiveFailed))
}

func TestMeetingArchive_DimensionlessMeetingGetsOnlyTheTypeTagAndLeanMetadata(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("", "", "")
	res := e.mustArchive(m.ID, e.kb)
	assert.Equal(t, []string{"type:会议纪要"}, res.TagsAttached)

	doc := e.kn.onlyDoc(t)
	assert.Equal(t, map[string]any{
		"source_type": "meeting_minutes", "meeting_id": m.ID, "meeting_date": "2026-12-03", "confirmed_by": "user-1",
	}, maMetadata(t, doc))
	assert.Equal(t, []string{"create:draft", "metadata", "update:publish"}, e.kn.opList(), "no folder asked, none moved")
}

func TestMeetingArchive_ArchivedMarkdownReflectsTheHumanEdits(t *testing.T) { // TC-09
	e := newMAEnv(t)
	m := e.generated()
	require.NotEmpty(t, m.Risks)

	summary := "人工修订后的摘要：先定接口，再定 UI。"
	_, err := e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Summary: &summary})
	require.NoError(t, err)
	_, err = e.svc.UpdateActionItem(e.ctx, m.ID, m.ActionItems[2].ID, &types.MeetingActionItemPatch{
		AssigneeName: mtStr("赵六"), AssigneeStatus: msPtr(types.MeetingAssigneeAssigned),
	})
	require.NoError(t, err)
	_, err = e.svc.CreateActionItem(e.ctx, m.ID, &types.MeetingActionItemPatch{Title: mtStr("人工新增的待办")})
	require.NoError(t, err)
	require.NoError(t, e.svc.DeleteRisk(e.ctx, m.ID, m.Risks[0].ID))
	_, err = e.svc.ConfirmMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)

	e.mustArchive(m.ID, e.kb)
	content := e.kn.onlyDoc(t).content

	assert.Contains(t, content, summary)
	assert.NotContains(t, content, "对齐 MVP 排期，确认后端本周五前完成", "the original AI draft is gone")
	assert.Contains(t, content, "人工新增的待办")
	assert.Contains(t, content, "| 登录接口性能优化 | 赵六 |")
	assert.NotContains(t, content, "UI 规范未确认", "the deleted risk is not archived")
	assert.Contains(t, content, "上线时间", "untouched disputes are")
}

// ---------------------------------------------------------------------------
// Tests: the gate (TC-10) and target validation
// ---------------------------------------------------------------------------

func TestMeetingArchive_UnconfirmedMeetingsAreRefusedAndNothingIsWritten(t *testing.T) { // TC-10
	e := newMAEnv(t)

	cases := []struct {
		name   string
		status types.MeetingStatus
		want   error
	}{
		{"draft", types.MeetingStatusDraft, types.ErrMeetingNotConfirmed},
		{"generating", types.MeetingStatusGenerating, types.ErrMeetingNotConfirmed},
		{"generated", types.MeetingStatusGenerated, types.ErrMeetingNotConfirmed},
		{"failed", types.MeetingStatusFailed, types.ErrMeetingNotConfirmed},
		{"archived", types.MeetingStatusArchived, types.ErrMeetingInvalidState},
	}
	for _, c := range cases {
		m := e.create("TC-10 "+c.name, mtSampleTranscript)
		e.setMeetingState(m.ID, c.status, types.MeetingArchiveNotArchived)

		_, err := e.archive(m.ID, e.kb)
		assert.ErrorIs(t, err, c.want, c.name)
		got := e.get(m.ID)
		assert.Equal(t, c.status, got.Status, c.name+": status untouched")
		assert.Equal(t, types.MeetingArchiveNotArchived, got.ArchiveStatus, c.name+": archive status untouched")
	}

	assert.Equal(t, 0, e.kn.docCount(), "no knowledge document was created")
	assert.Empty(t, e.kn.opList())
	assert.Equal(t, 0, e.tags.count(), "no tag was created")
	assert.Equal(t, 0, e.kbs.calls, "the knowledge base is not even probed for an unconfirmed meeting")
	assert.Empty(t, e.audit.find(types.AuditActionMeetingArchived))
	assert.Empty(t, e.audit.find(types.AuditActionMeetingArchiveFailed), "a refusal is not an archive failure")
}

// Vector indexing needs an embedding model; a keyword-only knowledge base does
// not. Both configurations that can index are valid targets.
func TestMeetingArchive_EmbeddingModelIsOnlyRequiredWhenVectorIndexingIsOn(t *testing.T) {
	for _, tc := range []struct {
		name string
		kb   types.KnowledgeBase
		want int // 0 = archived, otherwise the HTTP status
	}{
		{"vector on, model set", types.KnowledgeBase{EmbeddingModelID: "emb-1", IndexingStrategy: types.IndexingStrategy{VectorEnabled: true}}, 0},
		{"vector off, no model (keyword only)", types.KnowledgeBase{IndexingStrategy: types.IndexingStrategy{KeywordEnabled: true}}, 0},
		{"vector on, no model", types.KnowledgeBase{IndexingStrategy: types.IndexingStrategy{VectorEnabled: true, KeywordEnabled: true}}, http.StatusBadRequest},
		{"vector on, blank model", types.KnowledgeBase{EmbeddingModelID: "  ", IndexingStrategy: types.IndexingStrategy{VectorEnabled: true}}, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newMAEnv(t)
			m := e.confirmed("P", "C", "D")
			kb := tc.kb
			kb.ID, kb.TenantID, kb.Type = "kb-embedding-case", e.tenant, types.KnowledgeBaseTypeDocument
			e.kbs.byID[kb.ID] = &kb
			_, err := e.archive(m.ID, &kb)
			if tc.want == 0 {
				assert.NoError(t, err)
				assert.Equal(t, types.MeetingStatusArchived, e.get(m.ID).Status)
				return
			}
			assert.Equal(t, tc.want, maAppErrorCode(t, err))
			got := e.get(m.ID)
			assert.Equal(t, types.MeetingStatusConfirmed, got.Status)
			assert.Equal(t, types.MeetingArchiveNotArchived, got.ArchiveStatus)
			assert.Equal(t, 0, e.kn.docCount())
		})
	}
}

func TestMeetingArchive_BadTargetsAreTheCallersMistakeNotAnArchiveFailure(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "C", "D")

	assertUntouched := func(name string) {
		t.Helper()
		got := e.get(m.ID)
		assert.Equal(t, types.MeetingStatusConfirmed, got.Status, name)
		assert.Equal(t, types.MeetingArchiveNotArchived, got.ArchiveStatus, name)
		assert.Empty(t, got.ArchiveError, name)
		assert.Equal(t, 0, e.kn.docCount(), name)
		assert.Equal(t, 0, e.tags.count(), name)
	}

	// Missing knowledge base -> 404.
	_, err := e.svc.ArchiveMeeting(e.plain, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: "kb-nope"})
	assert.Equal(t, http.StatusNotFound, maAppErrorCode(t, err))
	assertUntouched("missing")

	// Another workspace's knowledge base reads exactly like a missing one.
	_, err = e.svc.ArchiveMeeting(e.plain, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: e.foreign.ID})
	assert.Equal(t, http.StatusNotFound, maAppErrorCode(t, err))
	assertUntouched("foreign")

	// A FAQ knowledge base is the wrong kind -> 400, even with a write grant.
	_, err = e.archive(m.ID, e.faq)
	assert.Equal(t, http.StatusBadRequest, maAppErrorCode(t, err))
	assertUntouched("faq")

	// A vector-indexed knowledge base without an embedding model could never
	// index the document (T10 finding) -> 400 and nothing is written.
	noEmb := &types.KnowledgeBase{
		ID: "kb-no-embedding", TenantID: e.tenant, Type: types.KnowledgeBaseTypeDocument,
		IndexingStrategy: types.IndexingStrategy{VectorEnabled: true, KeywordEnabled: true},
	}
	e.kbs.byID[noEmb.ID] = noEmb
	_, err = e.archive(m.ID, noEmb)
	assert.Equal(t, http.StatusBadRequest, maAppErrorCode(t, err))
	assertUntouched("no embedding model")

	// No write grant for the target -> 403: the service fails closed when the
	// HTTP layer did not resolve access.
	_, err = e.svc.ArchiveMeeting(e.plain, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: e.kb.ID})
	assert.Equal(t, http.StatusForbidden, maAppErrorCode(t, err))
	assertUntouched("ungranted")

	// A grant for a different knowledge base does not carry over.
	_, err = e.svc.ArchiveMeeting(e.ctxFor(e.kb2), m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: e.kb.ID})
	assert.Equal(t, http.StatusForbidden, maAppErrorCode(t, err))
	assertUntouched("wrong grant")

	// Malformed requests.
	_, err = e.svc.ArchiveMeeting(e.ctx, m.ID, nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	_, err = e.svc.ArchiveMeeting(e.ctx, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: "  "})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	tooMany := make([]string, types.MeetingMaxParticipants+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("t%d", i)
	}
	_, err = e.svc.ArchiveMeeting(e.ctx, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: e.kb.ID, ExtraTagNames: tooMany})
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)
	assertUntouched("invalid")

	assert.Empty(t, e.audit.find(types.AuditActionMeetingArchiveFailed))
	// And after all that the meeting still archives fine.
	e.mustArchive(m.ID, e.kb)
}

func TestMeetingArchive_WithoutKnowledgeServicesItIsUnavailable(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("", "", "")
	e.svc.knowledge = nil
	_, err := e.archive(m.ID, e.kb)
	assert.Equal(t, http.StatusServiceUnavailable, maAppErrorCode(t, err))
	assert.Equal(t, types.MeetingArchiveNotArchived, e.get(m.ID).ArchiveStatus)
}

func TestMeetingArchive_AnotherTenantSeesNothingAndChangesNothing(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")
	foreignKB := &types.KnowledgeBase{ID: "kb-of-other", TenantID: e.other, Type: types.KnowledgeBaseTypeDocument}
	e.kbs.byID[foreignKB.ID] = foreignKB
	octx, err := access.WithKBTaskWrite(e.octx, foreignKB, e.other)
	require.NoError(t, err)

	_, err = e.svc.ArchiveMeeting(octx, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: foreignKB.ID})
	assert.ErrorIs(t, err, types.ErrMeetingNotFound)
	assert.Equal(t, types.MeetingStatusConfirmed, e.get(m.ID).Status)
	assert.Equal(t, 0, e.kn.docCount())
	assert.Equal(t, 0, e.kbs.calls, "the meeting is not found before any knowledge base is looked at")

	_, err = e.svc.ArchiveMeeting(context.Background(), m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: e.kb.ID})
	assert.Error(t, err, "no tenant in the context")
}

// ---------------------------------------------------------------------------
// Tests: failure and idempotent retry (TC-12)
// ---------------------------------------------------------------------------

func TestMeetingArchive_FailureKeepsTheMeetingConfirmedAndRetryCreatesOneDocument(t *testing.T) { // TC-12
	// Each stage fails once; every time the retry must end with exactly one
	// document and a clean archived meeting.
	stages := []struct {
		op        string
		stage     string
		docExists bool // does the failed run leave a document behind?
	}{
		{"create", "创建知识文档", false},
		{"metadata", "写入文档元数据", true},
		{"move", "移动到文件夹", true},
		{"publish", "发布并建立索引", true},
	}
	for _, s := range stages {
		t.Run(s.op, func(t *testing.T) {
			e := newMAEnv(t)
			m := e.confirmed("P", "C", "D")
			boom := errors.New("simulated " + s.op + " outage")
			e.kn.setFail(s.op, boom)

			_, err := e.archive(m.ID, e.kb, func(r *types.ArchiveMeetingRequest) { r.FolderPath = "会议纪要" })
			require.ErrorIs(t, err, boom)

			got := e.get(m.ID)
			assert.Equal(t, types.MeetingStatusConfirmed, got.Status, "stays confirmed")
			assert.Equal(t, types.MeetingArchiveFailed, got.ArchiveStatus)
			assert.Contains(t, got.ArchiveError, s.stage)
			assert.Contains(t, got.ArchiveError, boom.Error())
			assert.NotContains(t, got.ArchiveError, got.Summary, "no minutes text in the error")
			assert.Equal(t, s.docExists, e.kn.docCount() == 1)
			if s.docExists {
				assert.Equal(t, e.kn.onlyDoc(t).ID, got.ArchivedKnowledgeID, "the document is remembered for the retry")
			} else {
				assert.Empty(t, got.ArchivedKnowledgeID)
			}

			failed := e.audit.find(types.AuditActionMeetingArchiveFailed)
			require.Len(t, failed, 1)
			assert.Equal(t, types.AuditOutcomeFailed, failed[0].Outcome)
			assert.Contains(t, string(failed[0].Details), `"stage":"`+map[string]string{
				"create": "create_document", "metadata": "metadata", "move": "folder", "publish": "publish",
			}[s.op]+`"`)
			assert.NotContains(t, string(failed[0].Details), got.Summary)
			assert.Empty(t, e.audit.find(types.AuditActionMeetingArchived))

			// Retry with the outage gone.
			e.kn.setFail(s.op, nil)
			res := e.mustArchive(m.ID, e.kb, func(r *types.ArchiveMeetingRequest) { r.FolderPath = "会议纪要" })
			doc := e.kn.onlyDoc(t)
			assert.Equal(t, doc.ID, res.ArchivedKnowledgeID)
			assert.Equal(t, 1, e.kn.opCount("create:draft"), "the document is created once, never twice")
			assert.Equal(t, 1, doc.publishes)
			assert.Equal(t, types.ManualKnowledgeStatusPublish, doc.status)
			assert.Equal(t, "会议纪要", doc.folder)

			got = e.get(m.ID)
			assert.Equal(t, types.MeetingStatusArchived, got.Status)
			assert.Equal(t, types.MeetingArchiveArchived, got.ArchiveStatus)
			assert.Empty(t, got.ArchiveError, "a new run clears the old error")
			assert.Equal(t, doc.ID, got.ArchivedKnowledgeID)
			assert.Len(t, e.audit.find(types.AuditActionMeetingArchived), 1)
		})
	}
}

func TestMeetingArchive_TagFailureIsAnArchiveFailureToo(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")
	e.tags.err = errors.New("tag table is down")
	_, err := e.archive(m.ID, e.kb)
	require.Error(t, err)
	got := e.get(m.ID)
	assert.Equal(t, types.MeetingArchiveFailed, got.ArchiveStatus)
	assert.Contains(t, got.ArchiveError, "处理标签")
	assert.Equal(t, 0, e.kn.docCount(), "no document before the tags are in place")

	e.tags.err = nil
	e.mustArchive(m.ID, e.kb)
	assert.Equal(t, 1, e.kn.docCount())
}

func TestMeetingArchive_ATagRaceIsRetriedOnce(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")
	e.tags.conflictOnce["project:P"] = true
	res := e.mustArchive(m.ID, e.kb)
	assert.Equal(t, []string{"type:会议纪要", "project:P"}, res.TagsAttached)
}

func TestMeetingArchive_AnUnrecordableDraftIsWithdrawn(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")
	e.svc.repo = &maRepo{MeetingRepository: e.repo, setTargetErr: errors.New("db hiccup")}

	_, err := e.archive(m.ID, e.kb)
	require.Error(t, err)
	assert.Equal(t, 0, e.kn.docCount(), "the fresh draft is deleted so nothing unreachable is left behind")
	assert.Equal(t, 1, e.kn.opCount("delete"))
	got := e.get(m.ID)
	assert.Equal(t, types.MeetingArchiveFailed, got.ArchiveStatus)
	assert.Contains(t, got.ArchiveError, "记录归档目标")
	assert.Empty(t, got.ArchivedKnowledgeID)
	assert.Equal(t, 0, e.kn.opCount("update:publish"), "never published")

	e.svc.repo = e.repo
	e.mustArchive(m.ID, e.kb)
	assert.Equal(t, 1, e.kn.docCount())
}

func TestMeetingArchive_ACancelledRequestStillLeavesTheArchivingState(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")

	ctx, cancel := context.WithCancel(e.ctxFor(e.kb))
	e.kn.onCreate = func(context.Context) error {
		cancel() // the client hangs up while the document is being created
		return ctx.Err()
	}
	_, err := e.svc.ArchiveMeeting(ctx, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: e.kb.ID})
	require.ErrorIs(t, err, context.Canceled)

	got := e.get(m.ID)
	assert.Equal(t, types.MeetingArchiveFailed, got.ArchiveStatus, "the failure is persisted on a detached context")
	assert.Equal(t, types.MeetingStatusConfirmed, got.Status)
	require.Len(t, e.audit.find(types.AuditActionMeetingArchiveFailed), 1)

	e.kn.onCreate = nil
	e.mustArchive(m.ID, e.kb)
	assert.Equal(t, types.MeetingArchiveArchived, e.get(m.ID).ArchiveStatus)
}

// ---------------------------------------------------------------------------
// Tests: re-archiving
// ---------------------------------------------------------------------------

func TestMeetingArchive_ReArchiveAfterAnEditUpdatesTheSameDocument(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("旧项目", "客户甲", "")
	first := e.mustArchive(m.ID, e.kb, func(r *types.ArchiveMeetingRequest) { r.ExtraTagNames = []string{"需求评审"} })
	doc := e.kn.onlyDoc(t)

	// Someone files an own tag on the document by hand.
	manual := e.tags.create(e.kb.ID, "我自己的标签")
	doc.Tags = append(doc.Tags, manual)

	// An archived meeting cannot be archived again as is...
	_, err := e.archive(m.ID, e.kb)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidState)
	assert.Equal(t, 1, e.kn.opCount("create:draft"))

	// ...but after unconfirm, edit, confirm it updates the same document.
	_, err = e.svc.UnconfirmMeeting(e.ctx, m.ID)
	require.NoError(t, err)
	got := e.get(m.ID)
	assert.Equal(t, doc.ID, got.ArchivedKnowledgeID, "the reference survives the unconfirm")
	summary := "改过之后的摘要"
	newProject := "新项目"
	_, err = e.svc.UpdateMeeting(e.ctx, m.ID, &types.UpdateMeetingRequest{Summary: &summary, ProjectName: &newProject})
	require.NoError(t, err)
	_, err = e.svc.ConfirmMeeting(e.ctx, m.ID, nil)
	require.NoError(t, err)

	second := e.mustArchive(m.ID, e.kb)
	assert.Equal(t, first.ArchivedKnowledgeID, second.ArchivedKnowledgeID, "same document")
	assert.Equal(t, 1, e.kn.docCount())
	assert.Equal(t, 1, e.kn.opCount("create:draft"), "no second document")
	assert.Equal(t, 2, doc.publishes)
	assert.Contains(t, doc.content, summary)
	assert.Equal(t, "新项目", maMetadata(t, doc)["project"])

	var names []string
	for _, tag := range doc.Tags {
		names = append(names, tag.Name)
	}
	assert.ElementsMatch(t, []string{"type:会议纪要", "project:新项目", "customer:客户甲", "需求评审", "我自己的标签"}, names,
		"managed tags follow the meeting, hand-made and extra tags stay")
	assert.Equal(t, []string{"type:会议纪要", "project:新项目", "customer:客户甲"}, second.TagsAttached)
	assert.Len(t, e.audit.find(types.AuditActionMeetingArchived), 2)
}

func TestMeetingArchive_ADeletedDocumentIsCreatedAgain(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")
	first := e.mustArchive(m.ID, e.kb)

	require.NoError(t, e.kn.DeleteKnowledge(e.ctx, first.ArchivedKnowledgeID)) // a person deleted it
	e.unconfirmAndEdit(m.ID, "文档被删之后重新归档")

	second := e.mustArchive(m.ID, e.kb)
	assert.NotEqual(t, first.ArchivedKnowledgeID, second.ArchivedKnowledgeID)
	doc := e.kn.onlyDoc(t)
	assert.Equal(t, second.ArchivedKnowledgeID, doc.ID)
	assert.Equal(t, second.ArchivedKnowledgeID, e.get(m.ID).ArchivedKnowledgeID)
	logs := e.audit.find(types.AuditActionMeetingArchived)
	require.Len(t, logs, 2)
	assert.Contains(t, string(logs[1].Details), first.ArchivedKnowledgeID, "the audit names the document that was replaced")
}

func TestMeetingArchive_ADifferentKnowledgeBaseGetsItsOwnDocument(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")
	first := e.mustArchive(m.ID, e.kb)

	e.unconfirmAndEdit(m.ID, "换个知识库")
	second := e.mustArchive(m.ID, e.kb2)

	assert.NotEqual(t, first.ArchivedKnowledgeID, second.ArchivedKnowledgeID)
	assert.Equal(t, e.kb2.ID, second.ArchivedKBID)
	assert.Equal(t, 2, e.kn.docCount(), "the old document is left alone; deleting it is a person's decision")
	assert.Equal(t, e.kb.ID, e.kn.doc(first.ArchivedKnowledgeID).KnowledgeBaseID)
	assert.Equal(t, e.kb2.ID, e.kn.doc(second.ArchivedKnowledgeID).KnowledgeBaseID)
	got := e.get(m.ID)
	assert.Equal(t, e.kb2.ID, got.ArchivedKBID)
	assert.Equal(t, second.ArchivedKnowledgeID, got.ArchivedKnowledgeID)
	// Tags live per knowledge base: the second one got its own copies.
	assert.Equal(t, 4, e.tags.count())
	assert.Equal(t, []string{"type:会议纪要", "project:P"}, e.tags.names(tagIDsOf(e.kn.doc(second.ArchivedKnowledgeID))))
}

// ---------------------------------------------------------------------------
// Tests: concurrency (TC-14) and stale runs
// ---------------------------------------------------------------------------

func TestMeetingArchive_ConcurrentArchiveHasOneWinner(t *testing.T) { // TC-14
	e := newMAEnv(t)
	m := e.confirmed("P", "C", "D")
	e.kn.delay = 150 * time.Millisecond // keep the winner inside the knowledge base while the others arrive

	var wins, conflicts atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	ctx := e.ctxFor(e.kb)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := e.svc.ArchiveMeeting(ctx, m.ID, &types.ArchiveMeetingRequest{KnowledgeBaseID: e.kb.ID})
			switch {
			case err == nil:
				wins.Add(1)
			case errors.Is(err, types.ErrMeetingArchiving), errors.Is(err, types.ErrMeetingInvalidState):
				conflicts.Add(1)
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()

	assert.EqualValues(t, 1, wins.Load())
	assert.EqualValues(t, 5, conflicts.Load())
	assert.Equal(t, 1, e.kn.opCount("create:draft"), "only the winner touched the knowledge base")
	assert.Equal(t, 1, e.kn.onlyDoc(t).publishes)
	assert.Len(t, e.audit.find(types.AuditActionMeetingArchived), 1)
	assert.Empty(t, e.audit.find(types.AuditActionMeetingArchiveFailed), "losing a race is not a failure")
	assert.Equal(t, types.MeetingArchiveArchived, e.get(m.ID).ArchiveStatus)
}

func TestMeetingArchive_AFreshRunBlocksAndAStaleRunIsTakenOver(t *testing.T) {
	e := newMAEnv(t)
	m := e.confirmed("P", "", "")

	// Another archive is running right now.
	e.setMeetingState(m.ID, types.MeetingStatusConfirmed, types.MeetingArchiveArchiving)
	require.NoError(t, e.db.Model(&types.Meeting{}).Where("id = ?", m.ID).
		UpdateColumn("updated_at", e.clock).Error)
	_, err := e.archive(m.ID, e.kb)
	assert.ErrorIs(t, err, types.ErrMeetingArchiving)
	assert.Equal(t, 0, e.kbs.calls, "a busy meeting is refused before the knowledge base is touched")
	assert.Equal(t, 0, e.kn.docCount())
	assert.Equal(t, types.MeetingArchiveArchiving, e.get(m.ID).ArchiveStatus, "the other run's state is not disturbed")

	// That run died long ago: this one takes over.
	require.NoError(t, e.db.Model(&types.Meeting{}).Where("id = ?", m.ID).
		UpdateColumn("updated_at", e.clock.Add(-2*types.MeetingArchiveStaleAfter)).Error)
	e.mustArchive(m.ID, e.kb)
	assert.Equal(t, types.MeetingArchiveArchived, e.get(m.ID).ArchiveStatus)
	assert.Equal(t, 1, e.kn.docCount())
}

// ---------------------------------------------------------------------------
// Tests: Markdown rendering
// ---------------------------------------------------------------------------

func maSampleMeeting() *types.Meeting {
	return &types.Meeting{
		ID: "m-1", Title: "MVP 排期会", MeetingDate: types.NewDateOnly(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)),
		ProjectName: "WeKnora", CustomerName: "", DepartmentName: "AI平台部",
		Participants: types.StringArray{"张三", " 李四 ", ""},
		Summary:      "对齐排期。",
		Discussions: types.MeetingDiscussions{{
			Topic: "排期", Points: []string{"后端本周五前完成", ""},
			MeetingEvidence: types.MeetingEvidence{Quote: "后端接口我这周五前出完", LineStart: 2, LineEnd: 3},
		}},
		Conclusions: types.MeetingConclusions{
			{ID: "c-1", Content: "后端本周五交付", MeetingEvidence: types.MeetingEvidence{Quote: "周五", LineStart: 2, LineEnd: 2}},
			{ID: "c-2", Content: "上线时间待定", HasConflict: true, ConflictNote: "甲说周三，乙说周五"},
		},
		ActionItems: []*types.MeetingActionItem{
			{
				Title: "后端接口", Detail: "MVP", AssigneeName: "李四", AssigneeStatus: types.MeetingAssigneeAssigned,
				DueDate: func() *types.DateOnly {
					d := types.NewDateOnly(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
					return &d
				}(),
				Priority: types.MeetingLevelHigh, Status: types.MeetingActionInProgress,
				EvidenceQuote: "我这周五前出完", EvidenceLineStart: 2, EvidenceLineEnd: 2,
			},
			{Title: "UI 规范", AssigneeName: "王五", AssigneeStatus: types.MeetingAssigneeAmbiguous,
				DueDateRaw: "时间待定", DueDateStatus: types.MeetingDueDateAmbiguous, Priority: types.MeetingLevelLow, Status: types.MeetingActionOpen},
			{Title: "性能优化", AssigneeStatus: types.MeetingAssigneeUnassigned, Priority: "weird", Status: types.MeetingActionDone},
		},
		Risks: []*types.MeetingRisk{
			{Kind: types.MeetingRiskKindRisk, Title: "UI 未定", Description: "前端被阻塞", Severity: types.MeetingLevelHigh,
				Impact: "无法排期", Mitigation: "尽快确认", OwnerName: "王五", Status: types.MeetingRiskOpen,
				EvidenceQuote: "时间待定", EvidenceLineStart: 3, EvidenceLineEnd: 3},
			{Kind: types.MeetingRiskKindDispute, Title: "上线时间", Description: "两种说法", Severity: types.MeetingLevelMedium,
				Impact: "甲：周三；乙：周五", Mitigation: "评审后定", Status: types.MeetingRiskConfirmed},
		},
	}
}

func TestRenderMeetingMarkdown_HasTheFixedStructure(t *testing.T) {
	md := RenderMeetingMarkdown(maSampleMeeting())

	// Headings appear in the specified order.
	last := -1
	for _, h := range []string{
		"# MVP 排期会\n", "## 会议基本信息", "## 会议摘要", "## 核心讨论内容", "## 会议结论",
		"## 待办事项", "## 潜在风险、争议与待确认事项", "### 风险", "### 争议", "### 待确认事项",
	} {
		idx := strings.Index(md, h)
		require.GreaterOrEqual(t, idx, 0, "missing %q in:\n%s", h, md)
		require.Greater(t, idx, last, "%q is out of order", h)
		last = idx
	}

	for _, want := range []string{
		"- 会议日期：2026-12-03",
		"- 项目：WeKnora",
		"- 客户：未填写",
		"- 部门：AI平台部",
		"- 参会人：张三、李四",
		"- 会议系统 ID：m-1",
		"### 1. 排期",
		"- 后端本周五前完成",
		"- 原文依据（转写第 2–3 行）：“后端接口我这周五前出完”",
		"1. 后端本周五交付",
		"   - 原文依据（转写第 2 行）：“周五”",
		"2. 上线时间待定",
		"   - 存在分歧：甲说周三，乙说周五",
		"| 任务 | 责任人 | 预计完成时间 | 优先级 | 状态 | 原文依据 |",
		"| 后端接口：MVP | 李四 | 2026-12-04 | 高 | 进行中 | “我这周五前出完”（转写第 2 行） |",
		"| UI 规范 | 王五（待确认） | 时间待定（待确认） | 低 | 待办 | — |",
		"| 性能优化 | 待分配 | 未定 | 中 | 已完成 | — |",
		"- **UI 未定**（严重程度：高，状态：待处理，负责人：王五）",
		"  - 描述：前端被阻塞",
		"  - 影响：无法排期",
		"  - 应对措施：尽快确认",
		"  - 原文依据（转写第 3 行）：“时间待定”",
		"- **上线时间**（严重程度：中，状态：已确认）",
		"  - 争议说明：两种说法",
		"  - 各方立场：甲：周三；乙：周五",
		"  - 建议方案：评审后定",
	} {
		assert.Contains(t, md, want)
	}
	// An empty group says so instead of vanishing.
	assert.Contains(t, md, "### 待确认事项\n\n暂无\n")
	assert.True(t, strings.HasSuffix(md, "\n") && !strings.HasSuffix(md, "\n\n"), "one trailing newline")
}

func TestRenderMeetingMarkdown_IsDeterministicAndSurvivesAnEmptyMeeting(t *testing.T) {
	m := maSampleMeeting()
	assert.Equal(t, RenderMeetingMarkdown(m), RenderMeetingMarkdown(m))

	empty := RenderMeetingMarkdown(&types.Meeting{ID: "m-0"})
	for _, want := range []string{"# 未命名会议", "- 参会人：未填写", "## 会议摘要\n\n暂无", "## 核心讨论内容\n\n暂无",
		"## 会议结论\n\n暂无", "## 待办事项\n\n暂无", "### 风险\n\n暂无"} {
		assert.Contains(t, empty, want)
	}
}

func TestRenderMeetingMarkdown_FreeTextCannotBreakTheStructure(t *testing.T) {
	m := maSampleMeeting()
	m.Title = "## 注入\n的标题"
	m.ActionItems[0].Title = "带|竖线\n和换行"
	m.ActionItems[0].Detail = "细节|二"
	m.ActionItems[0].EvidenceQuote = "引用|里\n也有"
	m.Participants = types.StringArray{"张\n三"}
	m.Discussions[0].Points = []string{"第一行\n# 假标题"}
	md := RenderMeetingMarkdown(m)

	assert.True(t, strings.HasPrefix(md, "# 注入 的标题\n"), "title stays one line without a second heading marker: %q", strings.SplitN(md, "\n", 2)[0])
	assert.Contains(t, md, `| 带\|竖线 和换行：细节\|二 | 李四 |`)
	assert.Contains(t, md, `“引用\|里 也有”`)
	assert.Contains(t, md, "- 参会人：张 三")
	assert.Contains(t, md, "- 第一行 # 假标题")
	assert.True(t, strings.HasPrefix(md, "# "))
	assert.Equal(t, 0, strings.Count(md, "\n# "), "only the document title is a level-1 heading")
	assert.Equal(t, 0, strings.Count(md, "\n# 假标题"))
	// Every table row keeps its six cells: 7 unescaped pipes per row.
	for _, row := range strings.Split(md, "\n") {
		if strings.HasPrefix(row, "| ") {
			assert.Equal(t, 7, strings.Count(strings.ReplaceAll(row, `\|`, ""), "|"), row)
		}
	}
}

// ---------------------------------------------------------------------------
// Tests: small pure helpers
// ---------------------------------------------------------------------------

func TestMeetingArchiveTagNamesAndMerge(t *testing.T) {
	m := &types.Meeting{ProjectName: " P ", DepartmentName: "D"}
	assert.Equal(t, []string{"type:会议纪要", "project:P", "department:D", "额外", "project:P2"},
		meetingArchiveTagNames(m, []string{"额外", "project:P", "额外", " ", "project:P2"}))
	assert.Equal(t, []string{"type:会议纪要"}, meetingArchiveTagNames(&types.Meeting{}, nil))

	for name, managed := range map[string]bool{
		"type:会议纪要": true, "project:x": true, "customer:x": true, "department:x": true,
		"type:其他": false, "需求评审": false, "projects": false,
	} {
		assert.Equal(t, managed, meetingIsManagedTag(name), name)
	}

	current := []*types.KnowledgeTag{
		{ID: "a", Name: "project:old"}, {ID: "b", Name: "手工"}, nil, {ID: "c", Name: "type:会议纪要"}, {ID: "b", Name: "手工"},
	}
	assert.Equal(t, []string{"b", "n1", "n2"}, meetingMergeTagIDs(current, []string{"n1", "b", "n2", ""}))
}

func TestMeetingArchiveGate(t *testing.T) {
	now := time.Now()
	fresh := &types.Meeting{Status: types.MeetingStatusConfirmed, ArchiveStatus: types.MeetingArchiveArchiving, UpdatedAt: now}
	stale := &types.Meeting{Status: types.MeetingStatusConfirmed, ArchiveStatus: types.MeetingArchiveArchiving,
		UpdatedAt: now.Add(-2 * types.MeetingArchiveStaleAfter)}
	assert.NoError(t, meetingArchiveGate(&types.Meeting{Status: types.MeetingStatusConfirmed}, now))
	assert.NoError(t, meetingArchiveGate(&types.Meeting{Status: types.MeetingStatusConfirmed, ArchiveStatus: types.MeetingArchiveFailed}, now))
	assert.NoError(t, meetingArchiveGate(stale, now))
	assert.ErrorIs(t, meetingArchiveGate(fresh, now), types.ErrMeetingArchiving)
	assert.ErrorIs(t, meetingArchiveGate(&types.Meeting{Status: types.MeetingStatusArchived}, now), types.ErrMeetingInvalidState)
	for _, s := range []types.MeetingStatus{
		types.MeetingStatusDraft, types.MeetingStatusGenerating, types.MeetingStatusGenerated, types.MeetingStatusFailed,
	} {
		assert.ErrorIs(t, meetingArchiveGate(&types.Meeting{Status: s}, now), types.ErrMeetingNotConfirmed, string(s))
	}
}
