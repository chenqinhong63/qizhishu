package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ---------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------

type meetingChatCall struct {
	Messages []chat.Message
	Options  chat.ChatOptions
}

type meetingFakeChat struct {
	mu      sync.Mutex
	handler func(call int, c meetingChatCall) (*types.ChatResponse, error)
	calls   []meetingChatCall
}

func (f *meetingFakeChat) Chat(_ context.Context, msgs []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
	f.mu.Lock()
	c := meetingChatCall{Messages: msgs}
	if opts != nil {
		c.Options = *opts
	}
	f.calls = append(f.calls, c)
	n := len(f.calls)
	f.mu.Unlock()
	return f.handler(n, c)
}

func (f *meetingFakeChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	return nil, errors.New("not used")
}
func (f *meetingFakeChat) GetModelName() string { return "fake" }
func (f *meetingFakeChat) GetModelID() string   { return "fake-id" }

func (f *meetingFakeChat) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type meetingFakeModels struct {
	interfaces.ModelService
	chat chat.Chat
	err  error
	gets int
}

func (m *meetingFakeModels) GetChatModel(context.Context, string) (chat.Chat, error) {
	m.gets++
	return m.chat, m.err
}

func mtReply(content string) (*types.ChatResponse, error) {
	return &types.ChatResponse{Content: content, FinishReason: "stop",
		Usage: types.TokenUsage{PromptTokens: 10, CompletionTokens: 5}}, nil
}

func mtReplyCut(content string) (*types.ChatResponse, error) {
	return &types.ChatResponse{Content: content, FinishReason: "length"}, nil
}

func mtNewExtractor(handler func(call int, c meetingChatCall) (*types.ChatResponse, error)) (*MeetingExtractor, *meetingFakeChat, *meetingFakeModels) {
	fake := &meetingFakeChat{handler: handler}
	models := &meetingFakeModels{chat: fake}
	return NewMeetingExtractor(models), fake, models
}

// ---------------------------------------------------------------------------
// Sample data
// ---------------------------------------------------------------------------

const mtSampleTranscript = "张三：今天主要对齐会议纪要 MVP 的排期。\n" +
	"李四：后端接口我这周五前出完。\n" +
	"王五：前端还需要确认下 UI 规范，时间待定。\n" +
	"张三：登录接口性能优化一下，下周一完成。"

func mtStr(s string) *string { return &s }

func mtDay(t *testing.T, s string) types.DateOnly {
	t.Helper()
	d, err := types.ParseDateOnly(s)
	require.NoError(t, err)
	return d
}

func mtSampleInput(t *testing.T) *MeetingExtractInput {
	return &MeetingExtractInput{
		ModelID:      "model-1",
		Title:        "MVP 排期会",
		MeetingDate:  mtDay(t, "2026-12-03"), // a Thursday
		Participants: []string{"张三", "李四", "王五"},
		ProjectName:  "WeKnora",
		Transcript:   mtSampleTranscript,
	}
}

func mtEv(quote string, start, end int) types.MeetingEvidence {
	return types.MeetingEvidence{Quote: quote, LineStart: start, LineEnd: end}
}

func mtSampleExtraction() *types.MeetingExtraction {
	return &types.MeetingExtraction{
		Summary: "对齐 MVP 排期，确认后端本周五前完成，前端等待 UI 规范。",
		Discussions: []types.MeetingDiscussion{
			{Topic: "排期", Points: []string{"后端本周五前完成"}, MeetingEvidence: mtEv("后端接口我这周五前出完", 2, 2)},
		},
		Conclusions: []types.MeetingConclusion{
			{ID: "ignored", Content: "后端本周五前交付", MeetingEvidence: mtEv("后端接口我这周五前出完", 2, 2)},
		},
		ActionItems: []types.ExtractedActionItem{
			{
				Title: "后端接口出完", Detail: "MVP 后端接口", AssigneeName: mtStr("李四"), AssigneeStatus: types.MeetingAssigneeAssigned,
				DueDate: mtStr("2026-12-04"), DueDateRaw: mtStr("这周五前"), DueDateStatus: types.MeetingDueDateSpecified,
				Priority: types.MeetingLevelHigh, MeetingEvidence: mtEv("后端接口我这周五前出完", 2, 2),
			},
			{
				Title: "确认前端 UI 规范", AssigneeName: mtStr("王五"), AssigneeStatus: types.MeetingAssigneeAssigned,
				DueDateRaw: mtStr("时间待定"), DueDateStatus: types.MeetingDueDateAmbiguous,
				Priority: types.MeetingLevelMedium, MeetingEvidence: mtEv("前端还需要确认下 UI 规范", 3, 3),
			},
			{
				Title: "登录接口性能优化", AssigneeStatus: types.MeetingAssigneeUnassigned,
				DueDate: mtStr("2026-12-07"), DueDateRaw: mtStr("下周一"), DueDateStatus: types.MeetingDueDateSpecified,
				Priority: types.MeetingLevelMedium, MeetingEvidence: mtEv("登录接口性能优化一下，下周一完成", 4, 4),
			},
		},
		Risks: []types.ExtractedRisk{
			{Title: "UI 规范未确认", Description: "前端被阻塞", Severity: types.MeetingLevelHigh,
				Impact: "前端无法排期", Mitigation: "尽快确认", OwnerName: mtStr("王五"), MeetingEvidence: mtEv("时间待定", 3, 3)},
		},
		Disputes: []types.ExtractedDispute{
			{Title: "上线时间", Description: "两种说法", Severity: types.MeetingLevelMedium,
				Positions: "甲：周三；乙：周五", SuggestedResolution: "评审后定", MeetingEvidence: mtEv("", 0, 0)},
		},
		OpenQuestions: []types.ExtractedOpenQuestion{
			{Title: "UI 规范何时出", Description: "无人答复", Severity: types.MeetingLevelMedium, MeetingEvidence: mtEv("", 0, 0)},
		},
	}
}

func mtJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

func mtNewNormalizer() *meetingNormalizer {
	return newMeetingNormalizer(splitMeetingLines(mtSampleTranscript), []string{"张三", "李四", "王五"})
}

func mtNormalizeOne(t *testing.T, a types.ExtractedActionItem) types.ExtractedActionItem {
	t.Helper()
	ex := &types.MeetingExtraction{Summary: "s", ActionItems: []types.ExtractedActionItem{a}}
	out, err := mtNewNormalizer().normalize(ex)
	require.NoError(t, err)
	require.Len(t, out.ActionItems, 1)
	return out.ActionItems[0]
}

// ---------------------------------------------------------------------------
// Line numbering and prompts
// ---------------------------------------------------------------------------

func TestMeetingExtract_LineNumbersMatchTheStoredTranscript(t *testing.T) {
	// CRLF, a lone CR, blank lines and a trailing newline.
	transcript := "第一行\r\n\r\n第三行\r第四行\n\n"
	lines := splitMeetingLines(transcript)
	assert.Equal(t, []string{"第一行", "", "第三行", "第四行", "", ""}, lines)

	rendered := renderMeetingEntries(meetingEntries(lines, 0))
	assert.Equal(t, "[L1] 第一行\n[L3] 第三行\n[L4] 第四行", rendered,
		"blank lines are skipped in the prompt but keep their number")

	// Trailing whitespace is trimmed, leading is kept (it can be indentation).
	entries := meetingEntries([]string{"  缩进  ", "x"}, 0)
	assert.Equal(t, "  缩进", entries[0].Text)
}

func TestMeetingExtract_PromptCarriesBaseDateSchemaAndOptions(t *testing.T) {
	ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) {
		return mtReply(mtJSON(t, mtSampleExtraction()))
	})
	_, err := ex.Extract(context.Background(), mtSampleInput(t))
	require.NoError(t, err)
	require.Equal(t, 1, fake.callCount())

	call := fake.calls[0]
	require.Len(t, call.Messages, 2)
	system, user := call.Messages[0].Content, call.Messages[1].Content
	assert.Equal(t, "system", call.Messages[0].Role)

	assert.Contains(t, user, "会议日期：2026-12-03 (周四)", "relative dates need the date AND the weekday")
	assert.Contains(t, user, "参会人：张三、李四、王五")
	assert.Contains(t, user, "项目：WeKnora")
	assert.NotContains(t, user, "客户：", "empty dimensions are left out")
	assert.Contains(t, user, "[L2] 李四：后端接口我这周五前出完。")
	assert.Contains(t, user, "[L4] 张三：登录接口性能优化一下")

	assert.Contains(t, system, `"open_questions"`, "the schema is repeated in the prompt for models that ignore response_format")
	assert.Contains(t, system, "禁止编造")
	assert.Contains(t, system, "has_conflict=true")

	assert.Equal(t, 4096, call.Options.MaxCompletionTokens)
	assert.InDelta(t, 0.1, call.Options.Temperature, 1e-9)
	require.NotNil(t, call.Options.Thinking)
	assert.False(t, *call.Options.Thinking, "reasoning must not eat the output budget")
	assert.JSONEq(t, string(meetingExtractionSchema), string(call.Options.Format))
}

func TestMeetingExtract_SchemaIsValidAndMatchesTheGoTypes(t *testing.T) {
	var schema map[string]any
	require.NoError(t, json.Unmarshal(meetingExtractionSchema, &schema))

	props := func(m map[string]any) map[string]any { return m["properties"].(map[string]any) }
	keysOf := func(m map[string]any) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		return out
	}
	itemSchema := func(name string) map[string]any {
		return props(schema)[name].(map[string]any)["items"].(map[string]any)
	}
	tags := func(typ reflect.Type) []string {
		var out []string
		var walk func(reflect.Type)
		walk = func(rt reflect.Type) {
			for i := 0; i < rt.NumField(); i++ {
				f := rt.Field(i)
				if f.Anonymous {
					walk(f.Type)
					continue
				}
				out = append(out, strings.Split(f.Tag.Get("json"), ",")[0])
			}
		}
		walk(typ)
		return out
	}

	assert.ElementsMatch(t, keysOf(props(schema)), tags(reflect.TypeOf(types.MeetingExtraction{})))
	assert.ElementsMatch(t, keysOf(props(itemSchema("discussions"))), tags(reflect.TypeOf(types.MeetingDiscussion{})))
	// Conclusions get their id from the service, never from the model.
	assert.ElementsMatch(t, append(keysOf(props(itemSchema("conclusions"))), "id"), tags(reflect.TypeOf(types.MeetingConclusion{})))
	assert.ElementsMatch(t, keysOf(props(itemSchema("action_items"))), tags(reflect.TypeOf(types.ExtractedActionItem{})))
	assert.ElementsMatch(t, keysOf(props(itemSchema("risks"))), tags(reflect.TypeOf(types.ExtractedRisk{})))
	assert.ElementsMatch(t, keysOf(props(itemSchema("disputes"))), tags(reflect.TypeOf(types.ExtractedDispute{})))
	assert.ElementsMatch(t, keysOf(props(itemSchema("open_questions"))), tags(reflect.TypeOf(types.ExtractedOpenQuestion{})))

	// Every property is required, as the spec demands.
	for _, name := range []string{"discussions", "conclusions", "action_items", "risks", "disputes", "open_questions"} {
		item := itemSchema(name)
		assert.Len(t, item["required"], len(props(item)), name)
	}
}

// ---------------------------------------------------------------------------
// TC-01 / TC-04: the normal path and mapping to persistence
// ---------------------------------------------------------------------------

func TestMeetingExtract_TC01_NormalMeeting(t *testing.T) {
	ex, fake, models := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) {
		return mtReply(mtJSON(t, mtSampleExtraction()))
	})
	res, err := ex.Extract(context.Background(), mtSampleInput(t))
	require.NoError(t, err)
	assert.Equal(t, 1, fake.callCount())
	assert.Equal(t, 1, models.gets)

	out := res.Extraction
	require.Len(t, out.ActionItems, 3)
	first := out.ActionItems[0]
	assert.Equal(t, "后端接口出完", first.Title)
	assert.Equal(t, "李四", derefStr(first.AssigneeName))
	assert.Equal(t, types.MeetingAssigneeAssigned, first.AssigneeStatus)
	assert.Equal(t, "2026-12-04", derefStr(first.DueDate), "本周五前 from Thursday 2026-12-03")
	assert.Equal(t, "这周五前", derefStr(first.DueDateRaw), "the original words are kept")
	assert.Equal(t, types.MeetingDueDateSpecified, first.DueDateStatus)
	assert.Equal(t, 2, first.LineStart)
	assert.Equal(t, 2, first.LineEnd)
	assert.Equal(t, "后端接口我这周五前出完", first.Quote)

	require.Len(t, out.Conclusions, 1)
	assert.Equal(t, "c-1", out.Conclusions[0].ID, "ids are assigned here, whatever the model sent")
	assert.NotNil(t, out.Risks)

	assert.Equal(t, 1, res.Meta.Calls)
	assert.Equal(t, 1, res.Meta.Segments)
	assert.False(t, res.Meta.Degraded)
	assert.Equal(t, 10, res.Meta.PromptTokens)
	assert.Equal(t, "model-1", res.Meta.ModelID)

	raw, err := res.RawAIOutput()
	require.NoError(t, err)
	var back MeetingExtractResult
	require.NoError(t, json.Unmarshal(raw, &back))
	assert.Equal(t, out.Summary, back.Extraction.Summary)
	assert.Equal(t, "model-1", back.Meta.ModelID)
}

func TestMeetingExtract_ToGenerationResultMapsEveryKind(t *testing.T) {
	ex, _, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) {
		return mtReply(mtJSON(t, mtSampleExtraction()))
	})
	res, err := ex.Extract(context.Background(), mtSampleInput(t))
	require.NoError(t, err)

	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	gen, err := res.ToGenerationResult(42, "meeting-1", 3, at)
	require.NoError(t, err)

	assert.EqualValues(t, 42, gen.TenantID)
	assert.Equal(t, "meeting-1", gen.MeetingID)
	assert.Equal(t, 3, gen.GenerationVersion)
	assert.Equal(t, "model-1", gen.ModelID)
	assert.Equal(t, at, gen.GeneratedAt)
	assert.NotEmpty(t, gen.RawAIOutput)
	assert.Equal(t, res.Extraction.Summary, gen.Summary)
	require.Len(t, gen.Discussions, 1)
	require.Len(t, gen.Conclusions, 1)

	require.Len(t, gen.ActionItems, 3)
	a := gen.ActionItems[0]
	require.NotNil(t, a.DueDate)
	assert.Equal(t, "2026-12-04", a.DueDate.String())
	assert.Equal(t, types.MeetingActionOpen, a.Status)
	assert.Equal(t, types.MeetingItemSourceAI, a.Source)
	assert.Equal(t, "李四", a.AssigneeName)
	assert.Nil(t, gen.ActionItems[1].DueDate)
	assert.Equal(t, "时间待定", gen.ActionItems[1].DueDateRaw)
	assert.Equal(t, types.MeetingAssigneeUnassigned, gen.ActionItems[2].AssigneeStatus)
	assert.Equal(t, "", gen.ActionItems[2].AssigneeName)

	// risks, then disputes, then open questions, in one table.
	require.Len(t, gen.Risks, 3)
	assert.Equal(t, types.MeetingRiskKindRisk, gen.Risks[0].Kind)
	assert.Equal(t, "王五", gen.Risks[0].OwnerName)
	assert.Equal(t, types.MeetingRiskKindDispute, gen.Risks[1].Kind)
	assert.Equal(t, "甲：周三；乙：周五", gen.Risks[1].Impact, "positions are stored as impact")
	assert.Equal(t, "评审后定", gen.Risks[1].Mitigation, "suggested_resolution is stored as mitigation")
	assert.Equal(t, types.MeetingRiskKindOpenQuestion, gen.Risks[2].Kind)
	for _, r := range gen.Risks {
		assert.Equal(t, types.MeetingRiskOpen, r.Status)
		assert.Equal(t, types.MeetingItemSourceAI, r.Source)
	}
}

func TestMeetingExtract_TC04_ManyMixedActionItemsKeepOrderAndCount(t *testing.T) {
	var items []types.ExtractedActionItem
	for i := 1; i <= 8; i++ {
		a := types.ExtractedActionItem{
			Title: fmt.Sprintf("待办%d", i), AssigneeStatus: types.MeetingAssigneeAssigned, AssigneeName: mtStr("李四"),
			DueDate: mtStr("2026-12-07"), DueDateStatus: types.MeetingDueDateSpecified, Priority: types.MeetingLevelMedium,
		}
		switch i % 4 {
		case 1: // person and date
		case 2: // person, no date
			a.DueDate, a.DueDateStatus = nil, types.MeetingDueDateUnspecified
		case 3: // nobody, date
			a.AssigneeName, a.AssigneeStatus = nil, types.MeetingAssigneeUnassigned
		case 0: // vague person, vague date
			a.AssigneeName, a.AssigneeStatus = mtStr("大家"), types.MeetingAssigneeAmbiguous
			a.DueDate, a.DueDateRaw, a.DueDateStatus = nil, mtStr("尽快"), types.MeetingDueDateAmbiguous
		}
		items = append(items, a)
	}
	extraction := mtSampleExtraction()
	extraction.ActionItems = items
	ex, _, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) {
		return mtReply(mtJSON(t, extraction))
	})
	res, err := ex.Extract(context.Background(), mtSampleInput(t))
	require.NoError(t, err)

	require.Len(t, res.Extraction.ActionItems, 8)
	for i, a := range res.Extraction.ActionItems {
		assert.Equal(t, fmt.Sprintf("待办%d", i+1), a.Title, "model order is kept")
	}
	gen, err := res.ToGenerationResult(1, "m", 1, time.Now())
	require.NoError(t, err)
	notAssigned := 0
	for _, a := range gen.ActionItems {
		if a.AssigneeStatus != types.MeetingAssigneeAssigned {
			notAssigned++
		}
	}
	assert.Equal(t, 4, notAssigned, "2 unassigned + 2 ambiguous")
	// Both "大家" items get an explicit "clarify the owner" question.
	asked := 0
	for _, q := range res.Extraction.OpenQuestions {
		if strings.HasPrefix(q.Title, "待明确责任人：") {
			asked++
		}
	}
	assert.Equal(t, 2, asked)
}

// ---------------------------------------------------------------------------
// TC-02: owners are never invented
// ---------------------------------------------------------------------------

func TestMeetingExtract_TC02_OwnersAreNeverInvented(t *testing.T) {
	cases := []struct {
		name       string
		in         *string
		status     types.MeetingAssigneeStatus
		wantName   string
		wantStatus types.MeetingAssigneeStatus
	}{
		{"nil name", nil, types.MeetingAssigneeAssigned, "", types.MeetingAssigneeUnassigned},
		{"blank name", mtStr("   "), types.MeetingAssigneeAssigned, "", types.MeetingAssigneeUnassigned},
		{"待定", mtStr("待定"), types.MeetingAssigneeAssigned, "", types.MeetingAssigneeUnassigned},
		{"未知", mtStr("未知"), types.MeetingAssigneeAssigned, "", types.MeetingAssigneeUnassigned},
		{"未分配", mtStr("未分配"), types.MeetingAssigneeAssigned, "", types.MeetingAssigneeUnassigned},
		{"TBD any case", mtStr("tbd"), types.MeetingAssigneeAssigned, "", types.MeetingAssigneeUnassigned},
		{"placeholder beats ambiguous", mtStr("待定"), types.MeetingAssigneeAmbiguous, "", types.MeetingAssigneeUnassigned},
		{"大家 is a group", mtStr("大家"), types.MeetingAssigneeAssigned, "大家", types.MeetingAssigneeAmbiguous},
		{"开发 is a group", mtStr("开发"), types.MeetingAssigneeAssigned, "开发", types.MeetingAssigneeAmbiguous},
		{"相关同学 is a group", mtStr("相关同学"), types.MeetingAssigneeUnassigned, "相关同学", types.MeetingAssigneeAmbiguous},
		{"unassigned clears a stray name", mtStr("李四"), types.MeetingAssigneeUnassigned, "", types.MeetingAssigneeUnassigned},
		{"known speaker stays assigned", mtStr("李四"), types.MeetingAssigneeAssigned, "李四", types.MeetingAssigneeAssigned},
		{"unknown status with a known name", mtStr("李四"), "", "李四", types.MeetingAssigneeAssigned},
		{"ambiguous keeps the words", mtStr("张三或李四"), types.MeetingAssigneeAmbiguous, "张三或李四", types.MeetingAssigneeAmbiguous},
		{"several known people", mtStr("李四、王五"), types.MeetingAssigneeAssigned, "李四、王五", types.MeetingAssigneeAssigned},
		{"a name nobody said", mtStr("赵六"), types.MeetingAssigneeAssigned, "赵六", types.MeetingAssigneeAmbiguous},
		{"one invented person among real ones", mtStr("李四、孙七"), types.MeetingAssigneeAssigned, "李四、孙七", types.MeetingAssigneeAmbiguous},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mtNormalizeOne(t, types.ExtractedActionItem{Title: "登录接口性能优化", AssigneeName: tc.in, AssigneeStatus: tc.status})
			assert.Equal(t, tc.wantName, derefStr(got.AssigneeName))
			assert.Equal(t, tc.wantStatus, got.AssigneeStatus)
		})
	}

	t.Run("participant who never speaks is still a known person", func(t *testing.T) {
		n := newMeetingNormalizer(splitMeetingLines(mtSampleTranscript), []string{"张三", "赵六丰"})
		out, err := n.normalize(&types.MeetingExtraction{Summary: "s", ActionItems: []types.ExtractedActionItem{
			{Title: "t", AssigneeName: mtStr("赵六丰"), AssigneeStatus: types.MeetingAssigneeAssigned},
		}})
		require.NoError(t, err)
		assert.Equal(t, types.MeetingAssigneeAssigned, out.ActionItems[0].AssigneeStatus)
	})

	t.Run("an ambiguous owner gets exactly one clarification question", func(t *testing.T) {
		ex := &types.MeetingExtraction{Summary: "s", ActionItems: []types.ExtractedActionItem{
			{Title: "性能优化", AssigneeName: mtStr("大家"), AssigneeStatus: types.MeetingAssigneeAmbiguous,
				MeetingEvidence: mtEv("登录接口性能优化一下", 4, 4)},
		}}
		out, err := mtNewNormalizer().normalize(ex)
		require.NoError(t, err)
		require.Len(t, out.OpenQuestions, 1)
		assert.Equal(t, "待明确责任人：性能优化", out.OpenQuestions[0].Title)
		assert.Equal(t, 4, out.OpenQuestions[0].LineStart)

		// Normalising the result again (Map -> Reduce does) must not add another.
		again, err := mtNewNormalizer().normalize(out)
		require.NoError(t, err)
		assert.Len(t, again.OpenQuestions, 1)

		// A question the model already wrote for it counts.
		ex.OpenQuestions = []types.ExtractedOpenQuestion{{Title: "谁来做性能优化？", Description: "性能优化无人认领"}}
		out, err = mtNewNormalizer().normalize(ex)
		require.NoError(t, err)
		assert.Len(t, out.OpenQuestions, 1)
	})

	t.Run("owner of a risk drops placeholders", func(t *testing.T) {
		out, err := mtNewNormalizer().normalize(&types.MeetingExtraction{Summary: "s", Risks: []types.ExtractedRisk{
			{Title: "r1", OwnerName: mtStr("待定")}, {Title: "r2", OwnerName: mtStr("王五")},
		}})
		require.NoError(t, err)
		assert.Nil(t, out.Risks[0].OwnerName)
		assert.Equal(t, "王五", derefStr(out.Risks[1].OwnerName))
	})
}

// ---------------------------------------------------------------------------
// TC-03: due dates are never invented
// ---------------------------------------------------------------------------

func TestMeetingExtract_TC03_DueDatesAreNeverInvented(t *testing.T) {
	cases := []struct {
		name       string
		due, raw   *string
		status     types.MeetingDueDateStatus
		wantDue    string
		wantRaw    string
		wantStatus types.MeetingDueDateStatus
	}{
		{"nothing said", nil, nil, types.MeetingDueDateUnspecified, "", "", types.MeetingDueDateUnspecified},
		{"unspecified forces no date", mtStr("2026-12-10"), nil, types.MeetingDueDateUnspecified, "", "", types.MeetingDueDateUnspecified},
		{"尽快 is ambiguous", nil, mtStr("尽快"), types.MeetingDueDateAmbiguous, "", "尽快", types.MeetingDueDateAmbiguous},
		{"ambiguous forces no date", mtStr("2026-12-10"), mtStr("下阶段"), types.MeetingDueDateAmbiguous, "", "下阶段", types.MeetingDueDateAmbiguous},
		{"unspecified but words present", nil, mtStr("尽快"), types.MeetingDueDateUnspecified, "", "尽快", types.MeetingDueDateAmbiguous},
		{"valid date", mtStr("2026-12-04"), mtStr("本周五前"), types.MeetingDueDateSpecified, "2026-12-04", "本周五前", types.MeetingDueDateSpecified},
		{"2月30日 does not exist", mtStr("2026-02-30"), nil, types.MeetingDueDateSpecified, "", "2026-02-30", types.MeetingDueDateAmbiguous},
		{"words in the date field", mtStr("下周五"), nil, types.MeetingDueDateSpecified, "", "下周五", types.MeetingDueDateAmbiguous},
		{"words in the date field keep a real raw", mtStr("下周五"), mtStr("下周五之前"), types.MeetingDueDateSpecified, "", "下周五之前", types.MeetingDueDateAmbiguous},
		{"unpadded date", mtStr("2026-12-4"), nil, types.MeetingDueDateSpecified, "", "2026-12-4", types.MeetingDueDateAmbiguous},
		{"specified without a date, with words", nil, mtStr("下周一"), types.MeetingDueDateSpecified, "", "下周一", types.MeetingDueDateAmbiguous},
		{"specified without anything", nil, nil, types.MeetingDueDateSpecified, "", "", types.MeetingDueDateUnspecified},
		{"date with time of day", mtStr("2026-12-04T18:00:00"), nil, types.MeetingDueDateSpecified, "2026-12-04", "", types.MeetingDueDateSpecified},
		{"date with space and time", mtStr("2026-12-04 18:00"), nil, types.MeetingDueDateSpecified, "2026-12-04", "", types.MeetingDueDateSpecified},
		{"no status, a date", mtStr("2026-12-04"), nil, "", "2026-12-04", "", types.MeetingDueDateSpecified},
		{"no status, only words", nil, mtStr("月底"), "", "", "月底", types.MeetingDueDateAmbiguous},
		{"no status, nothing", nil, nil, "", "", "", types.MeetingDueDateUnspecified},
		{"leap day", mtStr("2028-02-29"), nil, types.MeetingDueDateSpecified, "2028-02-29", "", types.MeetingDueDateSpecified},
		{"not a leap year", mtStr("2026-02-29"), nil, types.MeetingDueDateSpecified, "", "2026-02-29", types.MeetingDueDateAmbiguous},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mtNormalizeOne(t, types.ExtractedActionItem{
				Title: "t", AssigneeStatus: types.MeetingAssigneeUnassigned,
				DueDate: tc.due, DueDateRaw: tc.raw, DueDateStatus: tc.status,
			})
			assert.Equal(t, tc.wantDue, derefStr(got.DueDate))
			assert.Equal(t, tc.wantRaw, derefStr(got.DueDateRaw))
			assert.Equal(t, tc.wantStatus, got.DueDateStatus)
			if tc.wantDue == "" {
				assert.Nil(t, got.DueDate, "no date is nil, never an empty string")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// TC-05: conflicts, plus levels and limits
// ---------------------------------------------------------------------------

func TestMeetingExtract_TC05_ConflictsAreNeverSilent(t *testing.T) {
	t.Run("a conflicting conclusion with no dispute gets a note and an open question", func(t *testing.T) {
		out, err := mtNewNormalizer().normalize(&types.MeetingExtraction{Summary: "s",
			Conclusions: []types.MeetingConclusion{
				{Content: "12 月 10 日全量发布", MeetingEvidence: mtEv("", 2, 2)},
				{Content: "先灰度 12 月 15 日再全量", HasConflict: true, MeetingEvidence: mtEv("后端接口我这周五前出完", 0, 0)},
			}})
		require.NoError(t, err)
		require.Len(t, out.Conclusions, 2, "both sides are kept")
		assert.Equal(t, []string{"c-1", "c-2"}, []string{out.Conclusions[0].ID, out.Conclusions[1].ID})
		assert.True(t, out.Conclusions[1].HasConflict)
		assert.NotEmpty(t, out.Conclusions[1].ConflictNote)
		require.Len(t, out.OpenQuestions, 1)
		assert.Contains(t, out.OpenQuestions[0].Title, "先灰度")
		assert.Equal(t, types.MeetingLevelHigh, out.OpenQuestions[0].Severity)
		assert.Equal(t, 2, out.OpenQuestions[0].LineStart, "evidence is repaired from the quote and carried over")
	})

	t.Run("a dispute already listed is enough", func(t *testing.T) {
		out, err := mtNewNormalizer().normalize(&types.MeetingExtraction{Summary: "s",
			Conclusions: []types.MeetingConclusion{{Content: "x", HasConflict: true, ConflictNote: "前后矛盾"}},
			Disputes:    []types.ExtractedDispute{{Title: "发布时间"}}})
		require.NoError(t, err)
		assert.Empty(t, out.OpenQuestions)
		assert.Equal(t, "前后矛盾", out.Conclusions[0].ConflictNote)
	})

	t.Run("no conflict means no note", func(t *testing.T) {
		out, err := mtNewNormalizer().normalize(&types.MeetingExtraction{Summary: "s",
			Conclusions: []types.MeetingConclusion{{Content: "x", ConflictNote: "stale note"}}})
		require.NoError(t, err)
		assert.Empty(t, out.Conclusions[0].ConflictNote)
		assert.Empty(t, out.OpenQuestions)
	})
}

func TestMeetingExtract_EnumsLimitsAndEmptyLists(t *testing.T) {
	long := strings.Repeat("长", 2000)
	out, err := mtNewNormalizer().normalize(&types.MeetingExtraction{
		Summary: long,
		ActionItems: []types.ExtractedActionItem{
			{Title: "a", Priority: "urgent"},
			{Title: "   "}, // dropped: no title
		},
		Risks:         []types.ExtractedRisk{{Title: "r", Severity: ""}, {Title: ""}},
		Disputes:      []types.ExtractedDispute{{Title: "d", Severity: "critical"}},
		OpenQuestions: []types.ExtractedOpenQuestion{{Title: "q", Severity: "HIGH"}},
		Discussions:   []types.MeetingDiscussion{{Topic: ""}, {Topic: "议题", Points: []string{"", "  ", "要点"}}},
		Conclusions:   []types.MeetingConclusion{{Content: ""}},
	})
	require.NoError(t, err)
	assert.Len(t, []rune(out.Summary), meetingMaxSummaryRunes)
	require.Len(t, out.ActionItems, 1)
	assert.Equal(t, types.MeetingLevelMedium, out.ActionItems[0].Priority)
	require.Len(t, out.Risks, 1)
	assert.Equal(t, types.MeetingLevelMedium, out.Risks[0].Severity)
	assert.Equal(t, "r", out.Risks[0].Description, "a missing description falls back to the title")
	assert.Equal(t, types.MeetingLevelMedium, out.Disputes[0].Severity)
	assert.Equal(t, types.MeetingLevelMedium, out.OpenQuestions[0].Severity, "levels are case sensitive: HIGH is unknown")
	require.Len(t, out.Discussions, 1)
	assert.Equal(t, []string{"要点"}, out.Discussions[0].Points)
	assert.Empty(t, out.Conclusions)

	// Empty lists stay empty, not nil (they must serialise as []).
	empty, err := mtNewNormalizer().normalize(&types.MeetingExtraction{Summary: "只有摘要"})
	require.NoError(t, err)
	b, err := json.Marshal(empty)
	require.NoError(t, err)
	for _, k := range []string{"discussions", "conclusions", "action_items", "risks", "disputes", "open_questions"} {
		assert.Contains(t, string(b), `"`+k+`":[]`)
	}

	_, err = mtNewNormalizer().normalize(&types.MeetingExtraction{Summary: "   "})
	assert.Error(t, err, "an empty summary is not a usable answer")

	tooMany := &types.MeetingExtraction{Summary: "s"}
	for i := 0; i < types.MeetingMaxListItems+5; i++ {
		tooMany.ActionItems = append(tooMany.ActionItems, types.ExtractedActionItem{Title: fmt.Sprintf("t%d", i)})
	}
	capped, err := mtNewNormalizer().normalize(tooMany)
	require.NoError(t, err)
	assert.Len(t, capped.ActionItems, types.MeetingMaxListItems)
}

// ---------------------------------------------------------------------------
// Evidence
// ---------------------------------------------------------------------------

func TestMeetingExtract_EvidenceLinesAreCheckedAndRepaired(t *testing.T) {
	norm := mtNewNormalizer() // 4 lines
	cases := []struct {
		name               string
		in                 types.MeetingEvidence
		wantStart, wantEnd int
		wantQuote          string
	}{
		{"valid", mtEv("李四：后端接口", 2, 2), 2, 2, "李四：后端接口"},
		{"valid range", mtEv("", 2, 3), 2, 3, ""},
		{"end missing", mtEv("", 3, 0), 3, 3, ""},
		{"end past the transcript is clamped", mtEv("", 3, 99), 3, 4, ""},
		{"start past the transcript, quote found", mtEv("下周一完成", 99, 99), 4, 4, "下周一完成"},
		{"start past the transcript, quote not found", mtEv("根本不存在的话", 99, 99), 0, 0, "根本不存在的话"},
		{"end before start, quote found", mtEv("UI 规范", 4, 2), 3, 3, "UI 规范"},
		{"end before start, no quote", mtEv("", 4, 2), 0, 0, ""},
		{"no location, quote found", mtEv("后端接口我这周五前出完", 0, 0), 2, 2, "后端接口我这周五前出完"},
		{"no location, no quote", mtEv("", 0, 0), 0, 0, ""},
		{"negative numbers", mtEv("", -3, -1), 0, 0, ""},
		{"quote with the prompt's line marker", mtEv("[L2] 李四：后端接口我这周五前出完。", 0, 0), 2, 2, "李四：后端接口我这周五前出完。"},
		{"case and spacing do not matter", mtEv("ui   规范", 0, 0), 3, 3, "ui   规范"},
		{"quote over two lines", mtEv("后端接口我这周五前出完。\n前端还需要确认", 0, 0), 2, 3, "后端接口我这周五前出完。\n前端还需要确认"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := norm.evidence(tc.in)
			assert.Equal(t, tc.wantStart, got.LineStart, "start")
			assert.Equal(t, tc.wantEnd, got.LineEnd, "end")
			assert.Equal(t, tc.wantQuote, got.Quote)
		})
	}

	long := norm.evidence(mtEv(strings.Repeat("字", 900), 1, 1))
	assert.Len(t, []rune(long.Quote), 400)
}

// ---------------------------------------------------------------------------
// TC-06: malformed, truncated and non-JSON answers
// ---------------------------------------------------------------------------

func TestMeetingExtract_TC06_LightMalformationsAreRepairedWithoutARetry(t *testing.T) {
	good := mtJSON(t, mtSampleExtraction())
	withTrailingComma := strings.TrimSuffix(good, "}") + ",}"

	cases := map[string]string{
		"think block and trailing comma": "<think>先想想怎么整理……</think>\n" + withTrailingComma,
		"code fence":                     "```json\n" + good + "\n```",
		"code fence, no language":        "```\n" + good + "\n```",
		"prose around the object":        "好的，纪要如下：\n" + good + "\n希望对你有帮助。",
	}

	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReply(content) })
			res, err := ex.Extract(context.Background(), mtSampleInput(t))
			require.NoError(t, err)
			assert.Equal(t, 1, fake.callCount(), "a light repair is not a retry")
			assert.Equal(t, 0, res.Meta.Retries)
			assert.Len(t, res.Extraction.ActionItems, 3)
		})
	}

	t.Run("repair is recorded", func(t *testing.T) {
		ex, _, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReply(withTrailingComma) })
		res, err := ex.Extract(context.Background(), mtSampleInput(t))
		require.NoError(t, err)
		assert.True(t, res.Meta.Repaired)
	})
}

func TestMeetingExtract_TC06_TruncatedOutputIsRetriedOnceThenFails(t *testing.T) {
	good := mtJSON(t, mtSampleExtraction())
	cut := good[:len(good)/2] // missing the rest of the document and every closing bracket

	t.Run("truncated then complete", func(t *testing.T) {
		ex, fake, _ := mtNewExtractor(func(call int, _ meetingChatCall) (*types.ChatResponse, error) {
			if call == 1 {
				return mtReplyCut(cut)
			}
			return mtReply(good)
		})
		res, err := ex.Extract(context.Background(), mtSampleInput(t))
		require.NoError(t, err)
		assert.Equal(t, 2, fake.callCount())
		assert.Equal(t, 1, res.Meta.Retries)
		assert.Equal(t, 4096, fake.calls[0].Options.MaxCompletionTokens)
		assert.Equal(t, 8192, fake.calls[1].Options.MaxCompletionTokens, "the retry gets more room")
		retryPrompt := fake.calls[1].Messages[1].Content
		assert.Contains(t, retryPrompt, "纠偏要求")
		assert.Contains(t, retryPrompt, "截断")
		assert.Contains(t, retryPrompt, "[L2] 李四", "the retry still carries the transcript")
		assert.Len(t, res.Extraction.ActionItems, 3)
	})

	t.Run("truncated twice is a failure and nothing half-parsed is returned", func(t *testing.T) {
		ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReplyCut(cut) })
		res, err := ex.Extract(context.Background(), mtSampleInput(t))
		require.Error(t, err)
		assert.Nil(t, res)
		assert.ErrorIs(t, err, ErrMeetingExtractTruncated)
		assert.True(t, IsMeetingExtractPermanent(err))
		assert.Equal(t, 2, fake.callCount(), "exactly one correction attempt")
		assert.Contains(t, err.Error(), "model output starts with")
	})

	t.Run("truncation is detected even when the provider says stop", func(t *testing.T) {
		ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReply(cut) })
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		assert.ErrorIs(t, err, ErrMeetingExtractTruncated)
		assert.Equal(t, 2, fake.callCount())
	})

	t.Run("cut inside a string, with an open fence", func(t *testing.T) {
		content := "```json\n" + good[:60]
		ex, _, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReply(content) })
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		assert.ErrorIs(t, err, ErrMeetingExtractTruncated)
	})

	t.Run("a closed-looking answer that the provider flagged as length is still refused when it needed repair", func(t *testing.T) {
		repairable := strings.TrimSuffix(good, "}") + ",}"
		ex, _, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReplyCut(repairable) })
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		assert.ErrorIs(t, err, ErrMeetingExtractTruncated)
	})

	t.Run("an empty answer cut by the limit counts as truncated", func(t *testing.T) {
		ex, _, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReplyCut("<think>想了很久") })
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		assert.ErrorIs(t, err, ErrMeetingExtractTruncated)
	})
}

func TestMeetingExtract_TC06_NonJSONAndInvalidAnswers(t *testing.T) {
	good := mtJSON(t, mtSampleExtraction())

	t.Run("plain language twice", func(t *testing.T) {
		ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) {
			return mtReply("抱歉，我无法处理这个请求。")
		})
		res, err := ex.Extract(context.Background(), mtSampleInput(t))
		assert.Nil(t, res)
		assert.ErrorIs(t, err, ErrMeetingExtractInvalidOutput)
		assert.NotErrorIs(t, err, ErrMeetingExtractTruncated)
		assert.True(t, IsMeetingExtractPermanent(err))
		assert.Contains(t, err.Error(), "抱歉，我无法处理这个请求。", "the start of the answer is kept for diagnosis")
		assert.Equal(t, 2, fake.callCount())
		assert.Contains(t, fake.calls[1].Messages[1].Content, "no JSON object")
	})

	t.Run("plain language then a valid answer", func(t *testing.T) {
		ex, _, _ := mtNewExtractor(func(call int, _ meetingChatCall) (*types.ChatResponse, error) {
			if call == 1 {
				return mtReply("好的")
			}
			return mtReply(good)
		})
		res, err := ex.Extract(context.Background(), mtSampleInput(t))
		require.NoError(t, err)
		assert.Equal(t, 1, res.Meta.Retries)
	})

	t.Run("missing top-level keys are named in the correction", func(t *testing.T) {
		ex, fake, _ := mtNewExtractor(func(call int, _ meetingChatCall) (*types.ChatResponse, error) {
			if call == 1 {
				return mtReply(`{"summary":"只有摘要","discussions":[],"conclusions":[]}`)
			}
			return mtReply(good)
		})
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		require.NoError(t, err)
		assert.Contains(t, fake.calls[1].Messages[1].Content, "action_items")
		assert.Contains(t, fake.calls[1].Messages[1].Content, "open_questions")
	})

	t.Run("an empty summary is retried", func(t *testing.T) {
		bad := mtSampleExtraction()
		bad.Summary = "  "
		ex, fake, _ := mtNewExtractor(func(call int, _ meetingChatCall) (*types.ChatResponse, error) {
			if call == 1 {
				return mtReply(mtJSON(t, bad))
			}
			return mtReply(good)
		})
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		require.NoError(t, err)
		assert.Contains(t, fake.calls[1].Messages[1].Content, "summary is empty")
	})

	t.Run("a field of the wrong type is retried, then fails", func(t *testing.T) {
		bad := strings.Replace(good, `"evidence_line_start":2`, `"evidence_line_start":"第二行"`, 1)
		require.NotEqual(t, good, bad)
		ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReply(bad) })
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		assert.ErrorIs(t, err, ErrMeetingExtractInvalidOutput)
		assert.Equal(t, 2, fake.callCount())
	})

	t.Run("a top-level array is not an extraction", func(t *testing.T) {
		ex, _, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReply("[1,2,3]") })
		_, err := ex.Extract(context.Background(), mtSampleInput(t))
		assert.ErrorIs(t, err, ErrMeetingExtractInvalidOutput)
	})

	t.Run("null lists are fine, they mean empty", func(t *testing.T) {
		content := `{"summary":"s","discussions":null,"conclusions":null,"action_items":null,"risks":null,"disputes":null,"open_questions":null}`
		ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return mtReply(content) })
		res, err := ex.Extract(context.Background(), mtSampleInput(t))
		require.NoError(t, err)
		assert.Equal(t, 1, fake.callCount())
		assert.Empty(t, res.Extraction.ActionItems)
		assert.NotNil(t, res.Extraction.ActionItems)
	})
}

func TestMeetingExtract_ModelErrorsAreNotRetriedHereAndAreNotPermanent(t *testing.T) {
	boom := errors.New("429 rate limited")
	ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) { return nil, boom })
	res, err := ex.Extract(context.Background(), mtSampleInput(t))
	assert.Nil(t, res)
	assert.ErrorIs(t, err, boom, "the cause stays reachable")
	assert.False(t, IsMeetingExtractPermanent(err), "the queue may retry a transient failure")
	assert.Equal(t, 1, fake.callCount())

	// A model that cannot even be loaded fails the same way.
	models := &meetingFakeModels{err: errors.New("no such model")}
	_, err = NewMeetingExtractor(models).Extract(context.Background(), mtSampleInput(t))
	require.Error(t, err)
	assert.False(t, IsMeetingExtractPermanent(err))

	// The second call failing is also an error, not a silent partial result.
	good := mtJSON(t, mtSampleExtraction())
	ex, _, _ = mtNewExtractor(func(call int, _ meetingChatCall) (*types.ChatResponse, error) {
		if call == 1 {
			return mtReply("not json")
		}
		return nil, boom
	})
	_, err = ex.Extract(context.Background(), mtSampleInput(t))
	assert.ErrorIs(t, err, boom)
	_ = good
}

// ---------------------------------------------------------------------------
// TC-07: input checks
// ---------------------------------------------------------------------------

func TestMeetingExtract_TC07_BadInputNeverReachesTheModel(t *testing.T) {
	ex, fake, models := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) {
		t.Fatal("the model must not be called")
		return nil, nil
	})

	for _, transcript := range []string{"", "   ", "\n\n\t \r\n"} {
		in := mtSampleInput(t)
		in.Transcript = transcript
		_, err := ex.Extract(context.Background(), in)
		assert.ErrorIs(t, err, types.ErrMeetingTranscriptEmpty, "%q", transcript)
		assert.True(t, IsMeetingExtractPermanent(err))
	}

	in := mtSampleInput(t)
	in.Transcript = strings.Repeat("字", types.MeetingMaxTranscriptRunes+1)
	_, err := ex.Extract(context.Background(), in)
	assert.ErrorIs(t, err, types.ErrMeetingTranscriptTooLong)

	in = mtSampleInput(t)
	in.ModelID = "  "
	_, err = ex.Extract(context.Background(), in)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)

	_, err = ex.Extract(context.Background(), nil)
	assert.ErrorIs(t, err, types.ErrMeetingInvalidInput)

	assert.Zero(t, fake.callCount())
	assert.Zero(t, models.gets, "not even the model lookup happens")

	// Exactly at the limit is accepted (then fails later on the fake, which is fine).
	in = mtSampleInput(t)
	in.Transcript = strings.Repeat("字", types.MeetingMaxTranscriptRunes)
	_, err = NewMeetingExtractor(&meetingFakeModels{err: errors.New("stop here")}).Extract(context.Background(), in)
	assert.NotErrorIs(t, err, types.ErrMeetingTranscriptTooLong)
}

// ---------------------------------------------------------------------------
// TC-08: long transcripts
// ---------------------------------------------------------------------------

var (
	meetingLineRef   = regexp.MustCompile(`\[L(\d+)\]`)
	meetingSegmentRe = regexp.MustCompile(`第 (\d+)/(\d+) 段`)
)

func mtLongTranscript(lines int) string {
	var b strings.Builder
	for i := 1; i <= lines; i++ {
		if i > 1 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "发言%d：%s", i, strings.Repeat("内容", 20))
	}
	return b.String()
}

func mtLineRange(prompt string) (first, last int) {
	refs := meetingLineRef.FindAllStringSubmatch(prompt, -1)
	first, _ = strconv.Atoi(refs[0][1])
	last, _ = strconv.Atoi(refs[len(refs)-1][1])
	return first, last
}

// mtSegmentReply answers a Map call with one action item located at the first
// line of the segment and one that every segment reports (the overlap case).
func mtSegmentReply(t *testing.T, prompt string) (*types.ChatResponse, error) {
	first, last := mtLineRange(prompt)
	ex := &types.MeetingExtraction{
		Summary: fmt.Sprintf("段摘要 L%d-L%d", first, last),
		ActionItems: []types.ExtractedActionItem{
			{Title: fmt.Sprintf("待办@L%d", first), AssigneeStatus: types.MeetingAssigneeUnassigned,
				DueDateStatus: types.MeetingDueDateUnspecified, MeetingEvidence: mtEv("", first, first)},
			{Title: "每段都提到的待办", AssigneeStatus: types.MeetingAssigneeUnassigned,
				DueDateStatus: types.MeetingDueDateUnspecified, MeetingEvidence: mtEv("", first, first)},
		},
	}
	return mtReply(mtJSON(t, ex))
}

func TestMeetingExtract_TC08_ShortTranscriptIsOneCall(t *testing.T) {
	ex, fake, _ := mtNewExtractor(func(int, meetingChatCall) (*types.ChatResponse, error) {
		return mtReply(mtJSON(t, mtSampleExtraction()))
	})
	in := mtSampleInput(t)
	in.Transcript = mtLongTranscript(300) // ~15k characters, under the 24k threshold
	res, err := ex.Extract(context.Background(), in)
	require.NoError(t, err)
	assert.Equal(t, 1, fake.callCount())
	assert.Equal(t, 1, res.Meta.Segments)
}

func TestMeetingExtract_TC08_LongTranscriptUsesMapReduce(t *testing.T) {
	in := mtSampleInput(t)
	in.Transcript = mtLongTranscript(800) // ~40k characters
	require.Greater(t, len([]rune(in.Transcript)), 35000)

	ex, fake, _ := mtNewExtractor(func(call int, c meetingChatCall) (*types.ChatResponse, error) {
		prompt := c.Messages[1].Content
		if strings.Contains(prompt, "分段抽取结果") {
			reduced := &types.MeetingExtraction{
				Summary: "全场合并摘要",
				ActionItems: []types.ExtractedActionItem{
					{Title: "待办@L1", AssigneeStatus: types.MeetingAssigneeUnassigned, DueDateStatus: types.MeetingDueDateUnspecified},
					{Title: "每段都提到的待办", AssigneeStatus: types.MeetingAssigneeUnassigned, DueDateStatus: types.MeetingDueDateUnspecified},
				},
				Conclusions: []types.MeetingConclusion{{Content: "跨段结论", HasConflict: true, ConflictNote: "前后矛盾"}},
				Disputes:    []types.ExtractedDispute{{Title: "跨段冲突"}},
			}
			return mtReply(mtJSON(t, reduced))
		}
		return mtSegmentReply(t, prompt)
	})
	res, err := ex.Extract(context.Background(), in)
	require.NoError(t, err)

	segments := res.Meta.Segments
	require.GreaterOrEqual(t, segments, 2)
	assert.Equal(t, segments+1, fake.callCount(), "one call per segment plus one reduce")
	assert.False(t, res.Meta.Degraded)
	assert.Equal(t, "全场合并摘要", res.Extraction.Summary, "the reduce answer is used")
	require.Len(t, res.Extraction.Conclusions, 1)
	assert.True(t, res.Extraction.Conclusions[0].HasConflict)

	// Every non-blank line is covered, numbers are global, neighbours overlap.
	covered := map[int]bool{}
	var ranges [][2]int
	for i := 0; i < segments; i++ {
		c := fake.calls[i]
		prompt := c.Messages[1].Content
		m := meetingSegmentRe.FindStringSubmatch(prompt)
		require.NotNil(t, m, "segment %d announces its position", i)
		assert.Equal(t, strconv.Itoa(i+1), m[1])
		assert.Equal(t, strconv.Itoa(segments), m[2])
		assert.LessOrEqual(t, len([]rune(prompt)), meetingSegmentMaxRunes+2000, "segment %d stays within the limit plus header", i)
		first, last := mtLineRange(prompt)
		ranges = append(ranges, [2]int{first, last})
		for l := first; l <= last; l++ {
			covered[l] = true
		}
	}
	for l := 1; l <= 800; l++ {
		assert.True(t, covered[l], "line %d is in some segment", l)
	}
	assert.Equal(t, 1, ranges[0][0])
	assert.Equal(t, 800, ranges[len(ranges)-1][1], "the last segment ends at the real last line")
	for i := 1; i < len(ranges); i++ {
		assert.Less(t, ranges[i][0], ranges[i-1][1], "segment %d overlaps the previous one", i)
		assert.Greater(t, ranges[i][0], ranges[i-1][0], "and still makes progress")
	}

	// The reduce prompt got the deduplicated merge, not the raw segment outputs.
	reducePrompt := fake.calls[segments].Messages[1].Content
	assert.Equal(t, 1, strings.Count(reducePrompt, `"每段都提到的待办"`), "overlap duplicates were merged before the reduce call")
	assert.Contains(t, reducePrompt, "会议日期：2026-12-03 (周四)")
	assert.Contains(t, reducePrompt, "不要丢弃不重复的待办")
}

func TestMeetingExtract_TC08_ReduceFailureDegradesToTheDeterministicMerge(t *testing.T) {
	in := mtSampleInput(t)
	in.Transcript = mtLongTranscript(800)

	run := func(reduce func() (*types.ChatResponse, error)) *MeetingExtractResult {
		ex, _, _ := mtNewExtractor(func(call int, c meetingChatCall) (*types.ChatResponse, error) {
			if strings.Contains(c.Messages[1].Content, "分段抽取结果") {
				return reduce()
			}
			return mtSegmentReply(t, c.Messages[1].Content)
		})
		res, err := ex.Extract(context.Background(), in)
		require.NoError(t, err)
		return res
	}

	t.Run("reduce returns garbage", func(t *testing.T) {
		res := run(func() (*types.ChatResponse, error) { return mtReply("无法合并") })
		assert.True(t, res.Meta.Degraded)
		assert.Contains(t, strings.Join(res.Meta.Warnings, "|"), "reduce step skipped")
		titles := map[string]int{}
		for _, a := range res.Extraction.ActionItems {
			titles[a.Title]++
		}
		assert.Equal(t, 1, titles["每段都提到的待办"], "duplicates are merged")
		assert.GreaterOrEqual(t, len(res.Extraction.ActionItems), res.Meta.Segments+1, "nothing from the segments was lost")
		assert.NotEmpty(t, res.Extraction.Summary)
		assert.LessOrEqual(t, len([]rune(res.Extraction.Summary)), meetingMaxSummaryRunes)
	})

	t.Run("reduce drops most action items", func(t *testing.T) {
		res := run(func() (*types.ChatResponse, error) {
			return mtReply(mtJSON(t, &types.MeetingExtraction{Summary: "太短的合并"}))
		})
		assert.True(t, res.Meta.Degraded)
		assert.NotEqual(t, "太短的合并", res.Extraction.Summary)
		assert.NotEmpty(t, res.Extraction.ActionItems)
	})

	t.Run("reduce call fails outright", func(t *testing.T) {
		res := run(func() (*types.ChatResponse, error) { return nil, errors.New("timeout") })
		assert.True(t, res.Meta.Degraded)
		assert.NotEmpty(t, res.Extraction.ActionItems)
	})
}

func TestMeetingExtract_TC08_ASegmentThatCannotBeExtractedFailsTheRun(t *testing.T) {
	in := mtSampleInput(t)
	in.Transcript = mtLongTranscript(800)
	ex, _, _ := mtNewExtractor(func(call int, c meetingChatCall) (*types.ChatResponse, error) {
		if m := meetingSegmentRe.FindStringSubmatch(c.Messages[1].Content); m != nil && m[1] == "2" {
			return mtReply("not json")
		}
		return mtSegmentReply(t, c.Messages[1].Content)
	})
	res, err := ex.Extract(context.Background(), in)
	assert.Nil(t, res)
	assert.ErrorIs(t, err, ErrMeetingExtractInvalidOutput)
	assert.Contains(t, err.Error(), "segment 2/")
}

func TestMeetingExtract_TC08_CancellationStopsBetweenSegments(t *testing.T) {
	in := mtSampleInput(t)
	in.Transcript = mtLongTranscript(800)
	ctx, cancel := context.WithCancel(context.Background())
	ex, fake, _ := mtNewExtractor(func(call int, c meetingChatCall) (*types.ChatResponse, error) {
		cancel() // the caller gives up during the first segment
		return mtSegmentReply(t, c.Messages[1].Content)
	})
	_, err := ex.Extract(ctx, in)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, fake.callCount(), "no further segment is started")
}

func TestMeetingExtract_TC08_ATranscriptWithoutLineBreaksStillSegments(t *testing.T) {
	in := mtSampleInput(t)
	in.Transcript = strings.Repeat("一句话没有换行。", 6000) // 48,000 characters on one line
	ex, fake, _ := mtNewExtractor(func(call int, c meetingChatCall) (*types.ChatResponse, error) {
		if strings.Contains(c.Messages[1].Content, "分段抽取结果") {
			return mtReply("x")
		}
		return mtSegmentReply(t, c.Messages[1].Content)
	})
	res, err := ex.Extract(context.Background(), in)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, res.Meta.Segments, 2)
	for i := 0; i < res.Meta.Segments; i++ {
		first, last := mtLineRange(fake.calls[i].Messages[1].Content)
		assert.Equal(t, 1, first, "every piece belongs to the one real line")
		assert.Equal(t, 1, last)
		assert.LessOrEqual(t, len([]rune(fake.calls[i].Messages[1].Content)), meetingSegmentMaxRunes+2000)
	}
}

func TestMeetingExtract_SegmentationProperties(t *testing.T) {
	var entries []meetingLine
	for i := 1; i <= 100; i++ {
		entries = append(entries, meetingLine{No: i, Text: strings.Repeat("字", 50)})
	}
	segs := segmentMeetingEntries(entries, 1000, 10)
	require.Greater(t, len(segs), 2)
	assert.Equal(t, 1, segs[0][0].No)
	assert.Equal(t, 100, segs[len(segs)-1][len(segs[len(segs)-1])-1].No)
	for i, s := range segs {
		size := 0
		for _, e := range s {
			size += meetingEntryRunes(e)
		}
		assert.LessOrEqual(t, size, 1000, "segment %d", i)
		if i > 0 {
			shared := 0
			for _, e := range s {
				if e.No <= segs[i-1][len(segs[i-1])-1].No {
					shared++
				}
			}
			assert.Equal(t, 10, shared, "segment %d repeats the last 10 lines of the previous one", i)
		}
	}

	// A single entry larger than the limit still gets its own segment, and the
	// loop always terminates.
	big := []meetingLine{{No: 1, Text: strings.Repeat("字", 5000)}, {No: 2, Text: "短"}}
	got := segmentMeetingEntries(big, 100, 10)
	require.Len(t, got, 2)
	assert.Equal(t, 1, got[0][0].No)
	assert.Equal(t, 2, got[1][0].No)

	// Overlap larger than a whole segment cannot cause an endless loop.
	assert.NotPanics(t, func() { segmentMeetingEntries(entries, 120, 50) })
	assert.Empty(t, segmentMeetingEntries(nil, 100, 10))
}

func TestMeetingExtract_MergeDropsDuplicatesAndKeepsOrder(t *testing.T) {
	a := &types.MeetingExtraction{Summary: "一", ActionItems: []types.ExtractedActionItem{{Title: "A"}, {Title: "B"}},
		Risks: []types.ExtractedRisk{{Title: "R"}}, Discussions: []types.MeetingDiscussion{{Topic: "T"}}}
	b := &types.MeetingExtraction{Summary: "二", ActionItems: []types.ExtractedActionItem{{Title: " a "}, {Title: "C"}},
		Risks: []types.ExtractedRisk{{Title: "r"}, {Title: "R2"}}, Discussions: []types.MeetingDiscussion{{Topic: "t"}}}
	merged := mergeMeetingExtractions([]*types.MeetingExtraction{a, nil, b})

	titles := func() (out []string) {
		for _, x := range merged.ActionItems {
			out = append(out, x.Title)
		}
		return
	}()
	assert.Equal(t, []string{"A", "B", "C"}, titles, "case and spacing do not make a new item")
	assert.Len(t, merged.Risks, 2)
	assert.Len(t, merged.Discussions, 1)
	assert.Equal(t, "一\n二", merged.Summary)

	assert.Equal(t, meetingDedupKey("登录 接口，性能!"), meetingDedupKey("登录接口性能"))
	assert.NotEqual(t, meetingDedupKey("后端接口"), meetingDedupKey("前端接口"))
}

func TestMeetingExtract_IsPermanent(t *testing.T) {
	for _, err := range []error{
		ErrMeetingExtractTruncated, ErrMeetingExtractInvalidOutput, types.ErrMeetingTranscriptEmpty,
		types.ErrMeetingTranscriptTooLong, types.ErrMeetingInvalidInput,
		fmt.Errorf("wrapped: %w", ErrMeetingExtractTruncated),
	} {
		assert.True(t, IsMeetingExtractPermanent(err), err.Error())
	}
	for _, err := range []error{nil, errors.New("timeout"), context.Canceled, context.DeadlineExceeded} {
		assert.False(t, IsMeetingExtractPermanent(err))
	}
}
