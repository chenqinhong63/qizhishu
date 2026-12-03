package types

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMeetingEnumsRejectUnknownValues(t *testing.T) {
	assert.True(t, MeetingStatusDraft.IsValid())
	assert.True(t, MeetingStatusArchived.IsValid())
	assert.False(t, MeetingStatus("").IsValid())
	assert.False(t, MeetingStatus("done").IsValid())

	assert.True(t, MeetingArchiveArchiving.IsValid())
	assert.False(t, MeetingArchiveStatus("pending").IsValid())

	assert.True(t, MeetingAssigneeAmbiguous.IsValid())
	assert.False(t, MeetingAssigneeStatus("someone").IsValid())

	assert.True(t, MeetingDueDateUnspecified.IsValid())
	assert.False(t, MeetingDueDateStatus("soon").IsValid())

	assert.True(t, MeetingActionInProgress.IsValid())
	assert.False(t, MeetingActionStatus("blocked").IsValid())

	assert.True(t, MeetingRiskKindOpenQuestion.IsValid())
	assert.False(t, MeetingRiskKind("issue").IsValid())

	assert.True(t, MeetingRiskDismissed.IsValid())
	assert.False(t, MeetingRiskStatus("closed").IsValid())

	assert.True(t, MeetingItemSourceManual.IsValid())
	assert.False(t, MeetingItemSource("import").IsValid())
}

func TestNormalizeMeetingLevelFallsBackToMedium(t *testing.T) {
	assert.Equal(t, MeetingLevelHigh, NormalizeMeetingLevel("high"))
	assert.Equal(t, MeetingLevelLow, NormalizeMeetingLevel("low"))
	assert.Equal(t, MeetingLevelMedium, NormalizeMeetingLevel(""))
	assert.Equal(t, MeetingLevelMedium, NormalizeMeetingLevel("critical"))
}

func TestMeetingStatePredicates(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Minute)
	stale := now.Add(-MeetingGenerationStaleAfter - time.Second)

	cases := []struct {
		name      string
		status    MeetingStatus
		archive   MeetingArchiveStatus
		started   *time.Time
		updated   time.Time
		edit      bool
		generate  bool
		confirm   bool
		unconfirm bool
		archiveOK bool
	}{
		{name: "draft", status: MeetingStatusDraft, edit: true, generate: true},
		{name: "generating fresh", status: MeetingStatusGenerating, started: &fresh},
		{name: "generating stale", status: MeetingStatusGenerating, started: &stale, generate: true},
		{name: "generating without start time", status: MeetingStatusGenerating, generate: true},
		{name: "generated", status: MeetingStatusGenerated, edit: true, generate: true, confirm: true},
		{name: "failed", status: MeetingStatusFailed, edit: true, generate: true},
		{name: "confirmed", status: MeetingStatusConfirmed, archive: MeetingArchiveNotArchived, unconfirm: true, archiveOK: true},
		{name: "confirmed after failed archive", status: MeetingStatusConfirmed, archive: MeetingArchiveFailed, unconfirm: true, archiveOK: true},
		{name: "confirmed archiving fresh", status: MeetingStatusConfirmed, archive: MeetingArchiveArchiving, updated: fresh, unconfirm: true},
		{name: "confirmed archiving stale", status: MeetingStatusConfirmed, archive: MeetingArchiveArchiving, updated: stale, unconfirm: true, archiveOK: true},
		{name: "archived", status: MeetingStatusArchived, archive: MeetingArchiveArchived, unconfirm: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Meeting{
				Status:              tc.status,
				ArchiveStatus:       tc.archive,
				GenerationStartedAt: tc.started,
				UpdatedAt:           tc.updated,
			}
			assert.Equal(t, tc.edit, m.CanEditContent(), "CanEditContent")
			assert.Equal(t, tc.generate, m.CanGenerate(now), "CanGenerate")
			assert.Equal(t, tc.confirm, m.CanConfirm(), "CanConfirm")
			assert.Equal(t, tc.unconfirm, m.CanUnconfirm(), "CanUnconfirm")
			assert.Equal(t, tc.archiveOK, m.CanArchive(now), "CanArchive")
		})
	}
}

// An unconfirmed meeting must never be archivable, whatever its archive state.
func TestMeetingNeverArchivableBeforeConfirmation(t *testing.T) {
	now := time.Now()
	for _, status := range []MeetingStatus{
		MeetingStatusDraft, MeetingStatusGenerating, MeetingStatusGenerated, MeetingStatusFailed, MeetingStatusArchived,
	} {
		for _, archive := range []MeetingArchiveStatus{
			MeetingArchiveNotArchived, MeetingArchiveArchiving, MeetingArchiveArchived, MeetingArchiveFailed,
		} {
			m := &Meeting{Status: status, ArchiveStatus: archive, UpdatedAt: now.Add(-24 * time.Hour)}
			assert.Falsef(t, m.CanArchive(now), "status=%s archive=%s", status, archive)
		}
	}
}

func TestParseDateOnly(t *testing.T) {
	d, err := ParseDateOnly("2026-12-03")
	require.NoError(t, err)
	assert.Equal(t, "2026-12-03", d.String())

	d, err = ParseDateOnly("  2026-12-03  ")
	require.NoError(t, err)
	assert.Equal(t, "2026-12-03", d.String())

	for _, bad := range []string{"", "2026-02-30", "下周五", "2026/12/03", "2026-12-03T10:00:00Z", "12-03"} {
		_, err := ParseDateOnly(bad)
		assert.Errorf(t, err, "%q must be rejected", bad)
	}
}

func TestDateOnlyJSON(t *testing.T) {
	d, err := ParseDateOnly("2026-12-03")
	require.NoError(t, err)
	raw, err := json.Marshal(d)
	require.NoError(t, err)
	assert.JSONEq(t, `"2026-12-03"`, string(raw))

	raw, err = json.Marshal(DateOnly{})
	require.NoError(t, err)
	assert.Equal(t, "null", string(raw))

	var out struct {
		A *DateOnly `json:"a"`
		B *DateOnly `json:"b"`
		C *DateOnly `json:"c"`
	}
	require.NoError(t, json.Unmarshal([]byte(`{"a":"2026-12-05","b":"","c":null}`), &out))
	require.NotNil(t, out.A)
	assert.Equal(t, "2026-12-05", out.A.String())
	// An empty string yields a non-nil zero date: the "clear this date" signal.
	require.NotNil(t, out.B)
	assert.True(t, out.B.IsZero())
	assert.Nil(t, out.C)

	assert.Error(t, json.Unmarshal([]byte(`{"a":"下周五"}`), &out))
	assert.Error(t, json.Unmarshal([]byte(`{"a":20261205}`), &out))
}

func TestDateOnlyDatabaseRoundTrip(t *testing.T) {
	d, err := ParseDateOnly("2026-12-03")
	require.NoError(t, err)
	v, err := d.Value()
	require.NoError(t, err)
	assert.Equal(t, "2026-12-03", v)

	v, err = DateOnly{}.Value()
	require.NoError(t, err)
	assert.Nil(t, v, "the zero date must be stored as NULL")

	plus8 := time.FixedZone("UTC+8", 8*3600)
	sources := map[string]any{
		"time utc":      time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC),
		"time +08:00":   time.Date(2026, 12, 3, 0, 0, 0, 0, plus8),
		"string":        "2026-12-03",
		"sqlite stamp":  "2026-12-03 00:00:00+00:00",
		"bytes":         []byte("2026-12-03"),
		"padded string": " 2026-12-03 ",
	}
	for name, src := range sources {
		var got DateOnly
		require.NoErrorf(t, got.Scan(src), name)
		assert.Equalf(t, "2026-12-03", got.String(), name)
	}

	got := DateOnly{Time: time.Now()}
	require.NoError(t, got.Scan(nil))
	assert.True(t, got.IsZero())
	require.NoError(t, got.Scan(""))
	assert.True(t, got.IsZero())

	assert.Error(t, got.Scan(12345))
	assert.Error(t, got.Scan("not a date"))
}

func TestMeetingJSONColumns(t *testing.T) {
	v, err := MeetingDiscussions(nil).Value()
	require.NoError(t, err)
	assert.Equal(t, "[]", v, "NOT NULL columns must store an empty list, not NULL or null")
	v, err = MeetingConclusions{}.Value()
	require.NoError(t, err)
	assert.Equal(t, "[]", v)

	discussions := MeetingDiscussions{{
		Topic: "排期", Points: []string{"周五前联调"},
		MeetingEvidence: MeetingEvidence{Quote: "周五前联调", LineStart: 3, LineEnd: 4},
	}}
	v, err = discussions.Value()
	require.NoError(t, err)
	var back MeetingDiscussions
	require.NoError(t, back.Scan(v))
	assert.Equal(t, discussions, back)

	conclusions := MeetingConclusions{{ID: "c-1", Content: "周五上线", HasConflict: true, ConflictNote: "后改为下周"}}
	v, err = conclusions.Value()
	require.NoError(t, err)
	var backC MeetingConclusions
	require.NoError(t, backC.Scan([]byte(v.(string))))
	assert.Equal(t, conclusions, backC)

	for _, empty := range []any{nil, "", "null", []byte("null")} {
		var d MeetingDiscussions
		require.NoError(t, d.Scan(empty))
		assert.NotNil(t, d, "Scan must leave a non-nil empty list")
		assert.Empty(t, d)
	}
	var bad MeetingDiscussions
	assert.Error(t, bad.Scan(42))
	assert.Error(t, bad.Scan("{not json"))
}

func TestMeetingBeforeCreateDefaults(t *testing.T) {
	m := &Meeting{}
	require.NoError(t, m.BeforeCreate(nil))
	assert.NotEmpty(t, m.ID)
	assert.Equal(t, MeetingStatusDraft, m.Status)
	assert.Equal(t, MeetingArchiveNotArchived, m.ArchiveStatus)
	assert.NotNil(t, m.Participants)
	assert.NotNil(t, m.Discussions)
	assert.NotNil(t, m.Conclusions)

	keep := &Meeting{ID: "fixed", Status: MeetingStatusGenerated, ArchiveStatus: MeetingArchiveArchived}
	require.NoError(t, keep.BeforeCreate(nil))
	assert.Equal(t, "fixed", keep.ID)
	assert.Equal(t, MeetingStatusGenerated, keep.Status)
	assert.Equal(t, MeetingArchiveArchived, keep.ArchiveStatus)

	a := &MeetingActionItem{}
	require.NoError(t, a.BeforeCreate(nil))
	assert.NotEmpty(t, a.ID)
	assert.Equal(t, MeetingAssigneeUnassigned, a.AssigneeStatus)
	assert.Equal(t, MeetingDueDateUnspecified, a.DueDateStatus)
	assert.Equal(t, MeetingLevelMedium, a.Priority)
	assert.Equal(t, MeetingActionOpen, a.Status)
	assert.Equal(t, MeetingItemSourceAI, a.Source)

	r := &MeetingRisk{}
	require.NoError(t, r.BeforeCreate(nil))
	assert.NotEmpty(t, r.ID)
	assert.Equal(t, MeetingRiskKindRisk, r.Kind)
	assert.Equal(t, MeetingLevelMedium, r.Severity)
	assert.Equal(t, MeetingRiskOpen, r.Status)
	assert.Equal(t, MeetingItemSourceAI, r.Source)
}

func TestMeetingTableNames(t *testing.T) {
	assert.Equal(t, "meetings", Meeting{}.TableName())
	assert.Equal(t, "meeting_action_items", MeetingActionItem{}.TableName())
	assert.Equal(t, "meeting_risks", MeetingRisk{}.TableName())
}

func TestMeetingJSONShape(t *testing.T) {
	date, err := ParseDateOnly("2026-12-03")
	require.NoError(t, err)
	m := &Meeting{
		ID: "m1", TenantID: 7, Title: "评审会", MeetingDate: date,
		RawTranscript: "张三：开始", Participants: StringArray{"张三"},
		Discussions: MeetingDiscussions{}, Conclusions: MeetingConclusions{},
		Status: MeetingStatusGenerated, ArchiveStatus: MeetingArchiveNotArchived,
		ActionItems: []*MeetingActionItem{}, Risks: []*MeetingRisk{},
	}
	raw, err := json.Marshal(m)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "2026-12-03", got["meeting_date"])
	assert.Equal(t, "m1", got["id"])
	assert.NotContains(t, got, "tenant_id", "tenant id must never be exposed")
	assert.NotContains(t, got, "DeletedAt")
	assert.NotContains(t, got, "deleted_at")
	assert.Contains(t, got, "action_items")
	assert.Contains(t, got, "risks")
	assert.Equal(t, []any{}, got["action_items"], "detail must serialise [] not null")
	assert.NotContains(t, got, "raw_ai_output", "an empty snapshot is omitted")

	due, err := ParseDateOnly("2026-12-05")
	require.NoError(t, err)
	item := &MeetingActionItem{ID: "a1", Title: "出接口文档", DueDate: &due}
	raw, err = json.Marshal(item)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"due_date":"2026-12-05"`)
	assert.NotContains(t, string(raw), "tenant_id")

	unspecified := &MeetingActionItem{ID: "a2", Title: "待定事项"}
	raw, err = json.Marshal(unspecified)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"due_date":null`)
}

func TestMeetingEvidenceFieldsStayFlatInJSON(t *testing.T) {
	d := MeetingDiscussion{
		Topic: "排期", Points: []string{"a"},
		MeetingEvidence: MeetingEvidence{Quote: "q", LineStart: 1, LineEnd: 2},
	}
	raw, err := json.Marshal(d)
	require.NoError(t, err)
	assert.JSONEq(t, `{"topic":"排期","points":["a"],"evidence_quote":"q","evidence_line_start":1,"evidence_line_end":2}`, string(raw))
}

// sampleExtraction mirrors the JSON schema in meeting-mvp-ai-schema.md,
// including the nullable fields the model is allowed to emit as null.
const sampleExtraction = `{
  "summary": "对齐下周交付节奏。",
  "discussions": [
    {"topic": "排期", "points": ["接口周五前完成", "前端时间待定"],
     "evidence_quote": "后端接口我这周五前出完", "evidence_line_start": 2, "evidence_line_end": 3}
  ],
  "conclusions": [
    {"content": "周五前完成接口", "has_conflict": false, "conflict_note": "",
     "evidence_quote": "这周五前出完", "evidence_line_start": 2, "evidence_line_end": 2}
  ],
  "action_items": [
    {"title": "出接口文档", "detail": "", "assignee_name": "李四", "assignee_status": "assigned",
     "due_date": "2026-12-04", "due_date_raw": "这周五前", "due_date_status": "specified", "priority": "high",
     "evidence_quote": "后端接口我这周五前出完", "evidence_line_start": 2, "evidence_line_end": 2},
    {"title": "确认 UI 规范", "detail": "", "assignee_name": null, "assignee_status": "unassigned",
     "due_date": null, "due_date_raw": null, "due_date_status": "unspecified", "priority": "medium",
     "evidence_quote": "前端还需要确认下 UI 规范", "evidence_line_start": 3, "evidence_line_end": 3}
  ],
  "risks": [
    {"title": "前端时间未定", "description": "UI 规范未确认", "severity": "medium", "impact": "可能延期",
     "mitigation": "尽快确认", "owner_name": null,
     "evidence_quote": "时间待定", "evidence_line_start": 3, "evidence_line_end": 3}
  ],
  "disputes": [],
  "open_questions": [
    {"title": "UI 规范负责人", "description": "未指定", "severity": "low", "owner_name": null,
     "evidence_quote": "", "evidence_line_start": 0, "evidence_line_end": 0}
  ]
}`

func TestMeetingExtractionDecodesSchemaSample(t *testing.T) {
	var out MeetingExtraction
	require.NoError(t, json.Unmarshal([]byte(sampleExtraction), &out))

	assert.Equal(t, "对齐下周交付节奏。", out.Summary)
	require.Len(t, out.Discussions, 1)
	assert.Equal(t, 2, out.Discussions[0].LineStart)
	assert.Equal(t, "后端接口我这周五前出完", out.Discussions[0].Quote)
	require.Len(t, out.Conclusions, 1)
	assert.Empty(t, out.Conclusions[0].ID, "the model does not produce conclusion ids")

	require.Len(t, out.ActionItems, 2)
	first, second := out.ActionItems[0], out.ActionItems[1]
	require.NotNil(t, first.AssigneeName)
	assert.Equal(t, "李四", *first.AssigneeName)
	require.NotNil(t, first.DueDate)
	assert.Equal(t, "2026-12-04", *first.DueDate)
	assert.Equal(t, MeetingLevelHigh, first.Priority)
	assert.Nil(t, second.AssigneeName, "null assignee must stay nil, not become an empty owner")
	assert.Nil(t, second.DueDate)
	assert.Nil(t, second.DueDateRaw)
	assert.Equal(t, MeetingAssigneeUnassigned, second.AssigneeStatus)
	assert.Equal(t, MeetingDueDateUnspecified, second.DueDateStatus)

	require.Len(t, out.Risks, 1)
	assert.Nil(t, out.Risks[0].OwnerName)
	assert.NotNil(t, out.Disputes)
	assert.Empty(t, out.Disputes)
	require.Len(t, out.OpenQuestions, 1)
	assert.Equal(t, MeetingLevelLow, out.OpenQuestions[0].Severity)
}

// A model date it cannot express as YYYY-MM-DD must survive decoding so the
// post-validation rules can downgrade it; failing here would drop the whole
// meeting.
func TestMeetingExtractionKeepsInvalidModelDatesForPostValidation(t *testing.T) {
	raw := `{"summary":"s","discussions":[],"conclusions":[],"risks":[],"disputes":[],"open_questions":[],
	  "action_items":[{"title":"t","detail":"","assignee_name":"李四","assignee_status":"assigned",
	  "due_date":"下周五","due_date_raw":"下周五","due_date_status":"specified","priority":"high",
	  "evidence_quote":"","evidence_line_start":0,"evidence_line_end":0}]}`
	var out MeetingExtraction
	require.NoError(t, json.Unmarshal([]byte(raw), &out))
	require.Len(t, out.ActionItems, 1)
	require.NotNil(t, out.ActionItems[0].DueDate)
	assert.Equal(t, "下周五", *out.ActionItems[0].DueDate)
}

func TestMeetingListFilterValidate(t *testing.T) {
	f := &MeetingListFilter{Keyword: "  评审  ", ProjectName: " A "}
	require.NoError(t, f.Validate())
	assert.Equal(t, 1, f.Page)
	assert.Equal(t, MeetingListDefaultPageSize, f.PageSize)
	assert.Equal(t, "评审", f.Keyword)
	assert.Equal(t, "A", f.ProjectName)
	assert.Equal(t, 0, f.Offset())
	assert.Equal(t, 20, f.Limit())

	f = &MeetingListFilter{Page: 3, PageSize: 1000}
	require.NoError(t, f.Validate())
	assert.Equal(t, MeetingListMaxPageSize, f.PageSize, "page_size is clamped to 100")
	assert.Equal(t, 200, f.Offset())

	f = &MeetingListFilter{Status: MeetingStatusGenerated, ArchiveStatus: MeetingArchiveFailed, DateFrom: "2026-12-01", DateTo: "2026-12-31"}
	require.NoError(t, f.Validate())
	from, to, err := f.DateRange()
	require.NoError(t, err)
	require.NotNil(t, from)
	require.NotNil(t, to)
	assert.Equal(t, "2026-12-01", from.String())
	assert.Equal(t, "2026-12-31", to.String())

	for name, bad := range map[string]*MeetingListFilter{
		"bad status":         {Status: "done"},
		"bad archive status": {ArchiveStatus: "pending"},
		"bad date_from":      {DateFrom: "yesterday"},
		"bad date_to":        {DateTo: "2026-13-01"},
		"inverted range":     {DateFrom: "2026-12-31", DateTo: "2026-12-01"},
		"long keyword":       {Keyword: strings.Repeat("字", MeetingMaxKeywordRunes+1)},
		"long project":       {ProjectName: strings.Repeat("a", MeetingMaxDimensionRunes+1)},
	} {
		err := bad.Validate()
		require.Errorf(t, err, name)
		assert.Truef(t, errors.Is(err, ErrMeetingInvalidInput), "%s: %v", name, err)
	}
}

func TestCreateMeetingRequestValidate(t *testing.T) {
	req := &CreateMeetingRequest{
		Title:        "  Q4 评审会  ",
		ProjectName:  " 项目A ",
		Participants: []string{" 张三 ", "", "  ", "李四"},
	}
	require.NoError(t, req.Validate())
	assert.Equal(t, "Q4 评审会", req.Title)
	assert.Equal(t, "项目A", req.ProjectName)
	assert.Equal(t, []string{"张三", "李四"}, req.Participants)

	// A draft may be created without any transcript.
	assert.NoError(t, (&CreateMeetingRequest{Title: "草稿"}).Validate())

	cases := map[string]*CreateMeetingRequest{
		"missing title":    {Title: "   "},
		"title too long":   {Title: strings.Repeat("会", MeetingMaxTitleRunes+1)},
		"project too long": {Title: "t", ProjectName: strings.Repeat("a", MeetingMaxDimensionRunes+1)},
		"customer long":    {Title: "t", CustomerName: strings.Repeat("a", MeetingMaxDimensionRunes+1)},
		"department long":  {Title: "t", DepartmentName: strings.Repeat("a", MeetingMaxDimensionRunes+1)},
		"participant long": {Title: "t", Participants: []string{strings.Repeat("a", MeetingMaxDimensionRunes+1)}},
		"too many people":  {Title: "t", Participants: make([]string, 0)},
	}
	many := make([]string, MeetingMaxParticipants+1)
	for i := range many {
		many[i] = "p"
	}
	cases["too many people"].Participants = many
	for name, bad := range cases {
		err := bad.Validate()
		require.Errorf(t, err, name)
		assert.Truef(t, errors.Is(err, ErrMeetingInvalidInput), "%s: %v", name, err)
	}
}

func TestCreateMeetingRequestTranscriptLimitCountsRunes(t *testing.T) {
	// 100,000 Chinese characters are 300,000 bytes: the limit is in characters.
	atLimit := &CreateMeetingRequest{Title: "t", RawTranscript: strings.Repeat("会", MeetingMaxTranscriptRunes)}
	assert.NoError(t, atLimit.Validate())

	over := &CreateMeetingRequest{Title: "t", RawTranscript: strings.Repeat("会", MeetingMaxTranscriptRunes+1)}
	err := over.Validate()
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrMeetingTranscriptTooLong))
}

func TestUpdateMeetingRequestValidate(t *testing.T) {
	empty := ""
	title := "  新标题 "
	assert.NoError(t, (&UpdateMeetingRequest{}).Validate(), "an empty patch is valid")

	req := &UpdateMeetingRequest{Title: &title, Participants: []string{" 张三 ", ""}}
	require.NoError(t, req.Validate())
	assert.Equal(t, "新标题", *req.Title)
	assert.Equal(t, []string{"张三"}, req.Participants)

	// An explicit empty participants list means "clear it" and stays non-nil.
	clear := &UpdateMeetingRequest{Participants: []string{}}
	require.NoError(t, clear.Validate())
	assert.NotNil(t, clear.Participants)

	long := strings.Repeat("字", MeetingMaxTextRunes+1)
	tooLongTranscript := strings.Repeat("会", MeetingMaxTranscriptRunes+1)
	manyConclusions := make([]MeetingConclusion, MeetingMaxListItems+1)
	for i := range manyConclusions {
		manyConclusions[i] = MeetingConclusion{Content: "c"}
	}
	for name, bad := range map[string]*UpdateMeetingRequest{
		"empty title":          {Title: &empty},
		"cleared date":         {MeetingDate: &DateOnly{}},
		"summary too long":     {Summary: &long},
		"transcript too long":  {RawTranscript: &tooLongTranscript},
		"discussion no topic":  {Discussions: []MeetingDiscussion{{Topic: "  "}}},
		"conclusion no text":   {Conclusions: []MeetingConclusion{{Content: ""}}},
		"too many conclusions": {Conclusions: manyConclusions},
	} {
		require.Errorf(t, bad.Validate(), name)
	}
}

func TestMeetingActionItemPatchValidate(t *testing.T) {
	title := "  出接口文档  "
	patch := &MeetingActionItemPatch{Title: &title}
	require.NoError(t, patch.Validate(true))
	assert.Equal(t, "出接口文档", *patch.Title)

	assert.NoError(t, (&MeetingActionItemPatch{}).Validate(false), "an empty update patch is valid")
	require.Error(t, (&MeetingActionItemPatch{}).Validate(true), "create needs a title")

	blank := "   "
	require.Error(t, (&MeetingActionItemPatch{Title: &blank}).Validate(false))

	badStatus := MeetingActionStatus("blocked")
	badPriority := MeetingLevel("urgent")
	badAssignee := MeetingAssigneeStatus("x")
	badDue := MeetingDueDateStatus("x")
	longName := strings.Repeat("a", MeetingMaxDimensionRunes+1)
	neg := -1
	start, end := 5, 3
	for name, bad := range map[string]*MeetingActionItemPatch{
		"status":        {Status: &badStatus},
		"priority":      {Priority: &badPriority},
		"assignee":      {AssigneeStatus: &badAssignee},
		"due status":    {DueDateStatus: &badDue},
		"name too long": {AssigneeName: &longName},
		"negative line": {EvidenceLineStart: &neg},
		"inverted line": {EvidenceLineStart: &start, EvidenceLineEnd: &end},
	} {
		err := bad.Validate(false)
		require.Errorf(t, err, name)
		assert.Truef(t, errors.Is(err, ErrMeetingInvalidInput), "%s: %v", name, err)
	}

	zero := 0
	assert.NoError(t, (&MeetingActionItemPatch{EvidenceLineStart: &start, EvidenceLineEnd: &zero}).Validate(false),
		"end 0 means no location and is allowed")
}

func TestMeetingRiskPatchValidate(t *testing.T) {
	title := "转写超时风险"
	kind := MeetingRiskKindDispute
	severity := MeetingLevelHigh
	status := MeetingRiskMitigated
	require.NoError(t, (&MeetingRiskPatch{Title: &title, Kind: &kind, Severity: &severity, Status: &status}).Validate(true))
	require.Error(t, (&MeetingRiskPatch{}).Validate(true), "create needs a title")
	assert.NoError(t, (&MeetingRiskPatch{}).Validate(false))

	badKind := MeetingRiskKind("issue")
	badSeverity := MeetingLevel("critical")
	badStatus := MeetingRiskStatus("closed")
	for name, bad := range map[string]*MeetingRiskPatch{
		"kind":     {Kind: &badKind},
		"severity": {Severity: &badSeverity},
		"status":   {Status: &badStatus},
	} {
		err := bad.Validate(false)
		require.Errorf(t, err, name)
		assert.Truef(t, errors.Is(err, ErrMeetingInvalidInput), "%s: %v", name, err)
	}
}

func TestArchiveMeetingRequestValidate(t *testing.T) {
	req := &ArchiveMeetingRequest{KnowledgeBaseID: "  kb-1 ", FolderPath: " 会议纪要 ", ExtraTagNames: []string{" 评审 ", "", "  "}}
	require.NoError(t, req.Validate())
	assert.Equal(t, "kb-1", req.KnowledgeBaseID)
	assert.Equal(t, "会议纪要", req.FolderPath)
	assert.Equal(t, []string{"评审"}, req.ExtraTagNames)

	err := (&ArchiveMeetingRequest{KnowledgeBaseID: "  "}).Validate()
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrMeetingInvalidInput))
}

func TestMeetingExtractPayloadAndTaskID(t *testing.T) {
	assert.Equal(t, "meeting-extract:m-1:v3", MeetingExtractTaskID("m-1", 3))

	payload := MeetingExtractPayload{TenantID: 7, MeetingID: "m-1", GenerationVersion: 3, ModelID: "builtin-deepseek-chat"}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	assert.JSONEq(t, `{"tenant_id":7,"meeting_id":"m-1","generation_version":3,"model_id":"builtin-deepseek-chat"}`, string(raw),
		"empty tracing and optional fields must not appear in the payload")

	var back MeetingExtractPayload
	require.NoError(t, json.Unmarshal(raw, &back))
	assert.Equal(t, payload, back)

	// Embedding TracingContext makes the payload a Langfuse carrier.
	var _ LangfuseTracingCarrier = &payload
}

func TestMeetingErrorsAreDistinct(t *testing.T) {
	all := []error{
		ErrMeetingNotFound, ErrMeetingActionItemNotFound, ErrMeetingRiskNotFound,
		ErrMeetingInvalidInput, ErrMeetingTranscriptEmpty, ErrMeetingTranscriptTooLong,
		ErrMeetingInvalidState, ErrMeetingGenerating, ErrMeetingArchiving, ErrMeetingNotConfirmed,
		ErrMeetingHasManualEdits, ErrMeetingStaleGeneration,
	}
	for i, a := range all {
		for j, b := range all {
			if i != j {
				assert.Falsef(t, errors.Is(a, b), "%v must not match %v", a, b)
			}
		}
	}
}
