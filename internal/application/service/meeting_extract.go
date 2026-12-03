package service

// Meeting transcript -> structured minutes.
//
// This file is the model-facing half of the extraction engine: line numbering,
// prompts, the call/parse/retry loop and the Map-Reduce path for long
// transcripts. meeting_extract_normalize.go holds the deterministic
// post-validation that never trusts the model.
//
// Spec: docs/customization/specs/meeting-mvp-ai-schema.md
//
// Contract with the rest of the system:
//   - Line numbers are 1-based indexes into the transcript after \r\n and \r
//     are replaced by \n and the text is split on \n. The frontend's line view
//     must use the same rule. The stored raw_transcript is never modified.
//   - A model that fails the call itself returns a plain wrapped error, which
//     the queue may retry. A model that answers but cannot be made to produce
//     a complete, valid answer returns ErrMeetingExtractTruncated or
//     ErrMeetingExtractInvalidOutput; retrying the same input will not help.
//   - Partial or truncated JSON is never returned as a result.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ---------------------------------------------------------------------------
// Limits
// ---------------------------------------------------------------------------

const (
	// meetingDirectMaxRunes is the largest numbered transcript sent in one call.
	meetingDirectMaxRunes = 24000
	// meetingSegmentMaxRunes is the size of one Map segment.
	meetingSegmentMaxRunes = 18000
	// meetingSegmentOverlapLines is how many lines two neighbouring segments share.
	meetingSegmentOverlapLines = 10
	// meetingMaxLinePieceRunes bounds one piece of an over-long line, so a
	// transcript pasted without line breaks can still be segmented.
	meetingMaxLinePieceRunes = 6000
	// meetingReduceMaxRunes is the largest merged result handed to the Reduce
	// call; beyond it the deterministic merge is used as is.
	meetingReduceMaxRunes = 30000

	// meetingFragmentRunes is how much of a bad model answer is kept in an error.
	meetingFragmentRunes = 200

	meetingExtractTemperature = 0.1
	// First attempt and the retry budget. The retry is larger because the usual
	// reason for a retry is a cut-off answer; 8192 is also the output ceiling of
	// common hosted models, so a larger ask would be rejected outright.
	meetingExtractBudget      = 4096
	meetingExtractRetryBudget = 8192
)

// ErrMeetingExtractTruncated means the model hit its output limit twice and
// never produced a complete JSON object.
var ErrMeetingExtractTruncated = errors.New("meeting extraction output was truncated")

// ErrMeetingExtractInvalidOutput means the model answered twice without a JSON
// object that satisfies the schema.
var ErrMeetingExtractInvalidOutput = errors.New("meeting extraction output is invalid")

// IsMeetingExtractPermanent reports whether retrying the same input cannot
// help: bad input, or a model that failed the correction round too. A plain
// model-call error (network, rate limit) is not permanent.
func IsMeetingExtractPermanent(err error) bool {
	return errors.Is(err, ErrMeetingExtractTruncated) ||
		errors.Is(err, ErrMeetingExtractInvalidOutput) ||
		errors.Is(err, types.ErrMeetingTranscriptEmpty) ||
		errors.Is(err, types.ErrMeetingTranscriptTooLong) ||
		errors.Is(err, types.ErrMeetingInvalidInput)
}

// ---------------------------------------------------------------------------
// Public types
// ---------------------------------------------------------------------------

// MeetingExtractInput is what the engine needs from a meeting.
type MeetingExtractInput struct {
	ModelID        string
	Title          string
	MeetingDate    types.DateOnly
	Participants   []string
	ProjectName    string
	CustomerName   string
	DepartmentName string
	Transcript     string
}

// MeetingExtractMeta describes how a result was produced. It is stored next to
// the extraction in raw_ai_output.
type MeetingExtractMeta struct {
	ModelID          string   `json:"model_id"`
	Segments         int      `json:"segments"`
	Calls            int      `json:"calls"`
	Retries          int      `json:"retries"`
	Repaired         bool     `json:"repaired"`
	Degraded         bool     `json:"degraded"`
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	Warnings         []string `json:"warnings"`
}

// MeetingExtractResult is a validated, normalised extraction.
type MeetingExtractResult struct {
	Extraction *types.MeetingExtraction `json:"extraction"`
	Meta       MeetingExtractMeta       `json:"meta"`
}

// RawAIOutput is the value stored in meetings.raw_ai_output. The service
// compares the human-edited summary, discussions and conclusions with the
// "extraction" part to detect manual edits.
func (r *MeetingExtractResult) RawAIOutput() (types.JSON, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("encode meeting extraction: %w", err)
	}
	return types.JSON(b), nil
}

// MeetingExtractor turns a transcript into a MeetingExtractResult.
type MeetingExtractor struct {
	modelService interfaces.ModelService
}

// NewMeetingExtractor builds an extractor on the shared model service, so the
// call goes through the same concurrency limits and tracing as every other
// chat call.
func NewMeetingExtractor(modelService interfaces.ModelService) *MeetingExtractor {
	return &MeetingExtractor{modelService: modelService}
}

// ---------------------------------------------------------------------------
// Extract
// ---------------------------------------------------------------------------

// Extract runs the full pipeline. It never calls the model for an empty or
// over-long transcript.
func (e *MeetingExtractor) Extract(ctx context.Context, in *MeetingExtractInput) (*MeetingExtractResult, error) {
	if in == nil {
		return nil, fmt.Errorf("%w: input is required", types.ErrMeetingInvalidInput)
	}
	if strings.TrimSpace(in.Transcript) == "" {
		return nil, types.ErrMeetingTranscriptEmpty
	}
	if utf8.RuneCountInString(in.Transcript) > types.MeetingMaxTranscriptRunes {
		return nil, types.ErrMeetingTranscriptTooLong
	}
	if strings.TrimSpace(in.ModelID) == "" {
		return nil, fmt.Errorf("%w: model_id is required", types.ErrMeetingInvalidInput)
	}
	if e == nil || e.modelService == nil {
		return nil, errors.New("meeting extractor has no model service")
	}
	chatModel, err := e.modelService.GetChatModel(ctx, in.ModelID)
	if err != nil {
		return nil, fmt.Errorf("get meeting extraction model: %w", err)
	}

	lines := splitMeetingLines(in.Transcript)
	norm := newMeetingNormalizer(lines, in.Participants)
	run := &meetingRun{
		ctx:   ctx,
		model: chatModel,
		in:    in,
		norm:  norm,
		meta:  &MeetingExtractMeta{ModelID: in.ModelID, Warnings: []string{}},
	}

	entries := meetingEntries(lines, 0)
	numbered := renderMeetingEntries(entries)

	var extraction *types.MeetingExtraction
	if utf8.RuneCountInString(numbered) <= meetingDirectMaxRunes {
		run.meta.Segments = 1
		extraction, err = run.runUnit(buildMeetingSystemPrompt(), buildMeetingUserPrompt(in, numbered, ""))
	} else {
		extraction, err = run.mapReduce(meetingEntries(lines, meetingMaxLinePieceRunes))
	}
	if err != nil {
		return nil, err
	}

	run.meta.Warnings = append(run.meta.Warnings, norm.warnings...)
	if len(run.meta.Warnings) > meetingMaxWarnings {
		run.meta.Warnings = run.meta.Warnings[:meetingMaxWarnings]
	}
	return &MeetingExtractResult{Extraction: extraction, Meta: *run.meta}, nil
}

// meetingRun carries the state of one Extract call.
type meetingRun struct {
	ctx   context.Context
	model chat.Chat
	in    *MeetingExtractInput
	norm  *meetingNormalizer
	meta  *MeetingExtractMeta
}

// runUnit performs one logical extraction (a whole short transcript, one Map
// segment, or the Reduce step): a call, then at most one correction call.
func (r *meetingRun) runUnit(system, user string) (*types.MeetingExtraction, error) {
	var (
		reason    string
		truncated bool
		fragment  string
	)
	budgets := []int{meetingExtractBudget, meetingExtractRetryBudget}
	for attempt, budget := range budgets {
		prompt := user
		if attempt > 0 {
			r.meta.Retries++
			prompt = user + meetingCorrectionNote(reason, truncated)
			logger.Warnf(r.ctx, "[meeting] extraction retry %d with budget %d: %s", attempt, budget, reason)
		}
		thinking := false
		resp, err := r.model.Chat(r.ctx, []chat.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: prompt},
		}, &chat.ChatOptions{
			Temperature:         meetingExtractTemperature,
			MaxCompletionTokens: budget,
			Thinking:            &thinking,
			Format:              meetingExtractionSchema,
		})
		r.meta.Calls++
		if err != nil {
			return nil, fmt.Errorf("meeting extraction model call: %w", err)
		}
		if resp == nil {
			return nil, errors.New("meeting extraction model call: empty response")
		}
		r.meta.PromptTokens += resp.Usage.PromptTokens
		r.meta.CompletionTokens += resp.Usage.CompletionTokens

		parsed, repaired, perr := parseMeetingExtraction(resp.Content, resp.FinishReason == "length")
		if perr == nil {
			var normalized *types.MeetingExtraction
			if normalized, perr = r.norm.normalize(parsed); perr == nil {
				r.meta.Repaired = r.meta.Repaired || repaired
				return normalized, nil
			}
		}
		reason = perr.Error()
		truncated = errors.Is(perr, errMeetingOutputTruncated)
		fragment = meetingFragment(resp.Content)
	}
	sentinel := ErrMeetingExtractInvalidOutput
	if truncated {
		sentinel = ErrMeetingExtractTruncated
	}
	return nil, fmt.Errorf("%w: %s (model output starts with %q)", sentinel, reason, fragment)
}

func meetingCorrectionNote(reason string, truncated bool) string {
	var b strings.Builder
	b.WriteString("\n\n【纠偏要求】上一次的输出不可用：")
	b.WriteString(reason)
	b.WriteString("\n")
	if truncated {
		b.WriteString("输出在 JSON 结束前被截断。请缩短每条的 detail、description 和 evidence_quote（evidence_quote 不超过 40 字），")
		b.WriteString("但保留全部待办、风险和结论，然后重新完整输出。\n")
	}
	b.WriteString("请只输出一个完整、合法、符合 Schema 的 JSON 对象，不要任何解释文字，不要代码围栏。")
	return b.String()
}

func meetingFragment(content string) string {
	content = strings.TrimSpace(content)
	if utf8.RuneCountInString(content) <= meetingFragmentRunes {
		return content
	}
	return string([]rune(content)[:meetingFragmentRunes])
}

// ---------------------------------------------------------------------------
// Map-Reduce
// ---------------------------------------------------------------------------

func (r *meetingRun) mapReduce(entries []meetingLine) (*types.MeetingExtraction, error) {
	segments := segmentMeetingEntries(entries, meetingSegmentMaxRunes, meetingSegmentOverlapLines)
	r.meta.Segments = len(segments)

	parts := make([]*types.MeetingExtraction, 0, len(segments))
	for i, seg := range segments {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		note := fmt.Sprintf(
			"说明：这是很长的转写的第 %d/%d 段（覆盖 L%d 到 L%d，与相邻段有少量重叠行）。"+
				"只抽取本段出现的内容，行号保持转写中的原始行号；本段没有的内容不要补写。",
			i+1, len(segments), seg[0].No, seg[len(seg)-1].No)
		part, err := r.runUnit(buildMeetingSystemPrompt(),
			buildMeetingUserPrompt(r.in, renderMeetingEntries(seg), note))
		if err != nil {
			return nil, fmt.Errorf("segment %d/%d: %w", i+1, len(segments), err)
		}
		parts = append(parts, part)
	}

	merged := mergeMeetingExtractions(parts)
	return r.reduce(merged), nil
}

// reduce asks the model to merge the deduplicated segment results into one
// minutes document. Every Map result is already validated, so when the Reduce
// step cannot be completed the deterministic merge is returned instead of
// failing the whole run; Meta.Degraded and a warning say so.
func (r *meetingRun) reduce(merged *types.MeetingExtraction) *types.MeetingExtraction {
	payload, err := json.Marshal(merged)
	if err != nil || utf8.RuneCount(payload) > meetingReduceMaxRunes {
		return r.degrade(merged, "merged result is too large for the reduce step")
	}
	user := buildMeetingReducePrompt(r.in, string(payload))
	reduced, err := r.runUnit(buildMeetingSystemPrompt(), user)
	if err != nil {
		if ctxErr := r.ctx.Err(); ctxErr != nil {
			return r.degrade(merged, ctxErr.Error())
		}
		return r.degrade(merged, err.Error())
	}
	// A reduce answer that drops half of the action items is a bad merge, not
	// a deduplication; keep the deterministic result.
	if len(reduced.ActionItems)*2 < len(merged.ActionItems) {
		return r.degrade(merged, fmt.Sprintf("reduce kept only %d of %d action items",
			len(reduced.ActionItems), len(merged.ActionItems)))
	}
	return reduced
}

func (r *meetingRun) degrade(merged *types.MeetingExtraction, why string) *types.MeetingExtraction {
	r.meta.Degraded = true
	r.norm.warn("reduce step skipped, using the deterministic merge of the segment results: " + why)
	logger.Warnf(r.ctx, "[meeting] reduce degraded: %s", why)
	out, err := r.norm.normalize(merged)
	if err != nil {
		// merged always has a summary; keep the unnormalised merge rather than panic.
		return merged
	}
	return out
}

// mergeMeetingExtractions concatenates the segment results in transcript order
// and drops exact duplicates produced by the overlapping lines. Nothing is
// invented: the summary is the segment summaries joined, to be replaced by the
// Reduce step.
func mergeMeetingExtractions(parts []*types.MeetingExtraction) *types.MeetingExtraction {
	out := &types.MeetingExtraction{}
	seen := map[string]bool{}
	first := func(kind, key string) bool {
		k := kind + "\x00" + meetingDedupKey(key)
		if seen[k] {
			return false
		}
		seen[k] = true
		return true
	}

	var summaries []string
	for _, p := range parts {
		if p == nil {
			continue
		}
		if s := strings.TrimSpace(p.Summary); s != "" {
			summaries = append(summaries, s)
		}
		for _, d := range p.Discussions {
			if first("d", d.Topic) {
				out.Discussions = append(out.Discussions, d)
			}
		}
		for _, c := range p.Conclusions {
			if first("c", c.Content) {
				out.Conclusions = append(out.Conclusions, c)
			}
		}
		for _, a := range p.ActionItems {
			if first("a", a.Title) {
				out.ActionItems = append(out.ActionItems, a)
			}
		}
		for _, x := range p.Risks {
			if first("r", x.Title) {
				out.Risks = append(out.Risks, x)
			}
		}
		for _, x := range p.Disputes {
			if first("x", x.Title) {
				out.Disputes = append(out.Disputes, x)
			}
		}
		for _, x := range p.OpenQuestions {
			if first("q", x.Title) {
				out.OpenQuestions = append(out.OpenQuestions, x)
			}
		}
	}
	out.Summary = meetingTruncateRunes(strings.Join(summaries, "\n"), meetingMaxSummaryRunes)
	return out
}

// ---------------------------------------------------------------------------
// Transcript lines and segments
// ---------------------------------------------------------------------------

// splitMeetingLines normalises line endings and splits on \n. Index i is line
// i+1. Blank lines are kept so that numbering matches the frontend's view.
func splitMeetingLines(transcript string) []string {
	t := strings.ReplaceAll(transcript, "\r\n", "\n")
	t = strings.ReplaceAll(t, "\r", "\n")
	return strings.Split(t, "\n")
}

// meetingLine is one numbered, non-blank line (or a piece of an over-long one).
type meetingLine struct {
	No   int
	Text string
}

// meetingEntries numbers the non-blank lines. Blank lines are skipped in the
// prompt but still consume a number, so [L..] always equals the real line.
// maxPiece > 0 splits longer lines into pieces that share their line number.
func meetingEntries(lines []string, maxPiece int) []meetingLine {
	entries := make([]meetingLine, 0, len(lines))
	for i, line := range lines {
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if maxPiece > 0 && utf8.RuneCountInString(line) > maxPiece {
			runes := []rune(line)
			for from := 0; from < len(runes); from += maxPiece {
				to := from + maxPiece
				if to > len(runes) {
					to = len(runes)
				}
				entries = append(entries, meetingLine{No: i + 1, Text: string(runes[from:to])})
			}
			continue
		}
		entries = append(entries, meetingLine{No: i + 1, Text: line})
	}
	return entries
}

func renderMeetingEntries(entries []meetingLine) string {
	var b strings.Builder
	for i, e := range entries {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "[L%d] %s", e.No, e.Text)
	}
	return b.String()
}

func meetingEntryRunes(e meetingLine) int {
	// "[L" + digits + "] " + text + newline
	return utf8.RuneCountInString(e.Text) + len(fmt.Sprint(e.No)) + 4
}

// segmentMeetingEntries cuts entries into segments of at most maxRunes (a
// single entry larger than that gets a segment of its own) where each segment
// repeats the last overlap entries of the previous one.
func segmentMeetingEntries(entries []meetingLine, maxRunes, overlap int) [][]meetingLine {
	var segments [][]meetingLine
	start := 0
	for start < len(entries) {
		size, end := 0, start
		for end < len(entries) {
			n := meetingEntryRunes(entries[end])
			if size+n > maxRunes && end > start {
				break
			}
			size += n
			end++
		}
		segments = append(segments, entries[start:end])
		if end >= len(entries) {
			break
		}
		next := end - overlap
		if next <= start {
			next = end
		}
		start = next
	}
	return segments
}

// ---------------------------------------------------------------------------
// Parsing
// ---------------------------------------------------------------------------

// errMeetingOutputTruncated marks a parse failure caused by a cut-off answer.
var errMeetingOutputTruncated = errors.New("the output was cut off before the JSON object was complete")

var meetingRequiredKeys = []string{
	"summary", "discussions", "conclusions", "action_items", "risks", "disputes", "open_questions",
}

// parseMeetingExtraction extracts the JSON object from a model answer: think
// blocks and code fences are removed, light malformations are repaired, and an
// answer that had to be force-closed is reported as truncated instead of being
// accepted. repaired reports that a light repair was needed.
func parseMeetingExtraction(content string, finishedByLength bool) (ex *types.MeetingExtraction, repaired bool, err error) {
	cleaned := stripMeetingFence(tools.StripThinkBlocks(content))
	start := strings.IndexByte(cleaned, '{')
	if start < 0 {
		if strings.TrimSpace(cleaned) == "" && finishedByLength {
			return nil, false, errMeetingOutputTruncated
		}
		return nil, false, errors.New("the answer contains no JSON object")
	}
	candidate := cleaned[start:]

	var object json.RawMessage
	if derr := json.NewDecoder(strings.NewReader(candidate)).Decode(&object); derr != nil {
		fixed, truncated := tools.RepairJSONDetail(candidate)
		if truncated || finishedByLength {
			return nil, false, errMeetingOutputTruncated
		}
		if derr = json.NewDecoder(strings.NewReader(fixed)).Decode(&object); derr != nil {
			return nil, false, fmt.Errorf("the answer is not valid JSON: %v", derr)
		}
		repaired = true
	}

	var keys map[string]json.RawMessage
	if kerr := json.Unmarshal(object, &keys); kerr != nil {
		return nil, false, fmt.Errorf("the top level must be a JSON object: %v", kerr)
	}
	var missing []string
	for _, k := range meetingRequiredKeys {
		if _, ok := keys[k]; !ok {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return nil, false, fmt.Errorf("required keys are missing: %s", strings.Join(missing, ", "))
	}

	var parsed types.MeetingExtraction
	dec := json.NewDecoder(bytes.NewReader(object))
	if derr := dec.Decode(&parsed); derr != nil {
		return nil, false, fmt.Errorf("a field has the wrong type: %v", derr)
	}
	return &parsed, repaired, nil
}

// stripMeetingFence removes a Markdown code fence (also an unterminated one,
// which a truncated answer leaves behind).
func stripMeetingFence(s string) string {
	s = strings.TrimSpace(s)
	open := strings.Index(s, "```")
	if open < 0 {
		return s
	}
	rest := s[open+3:]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[nl+1:]
	} else {
		return ""
	}
	if closing := strings.LastIndex(rest, "```"); closing >= 0 {
		rest = rest[:closing]
	}
	return strings.TrimSpace(rest)
}

// ---------------------------------------------------------------------------
// Prompts
// ---------------------------------------------------------------------------

var meetingWeekdays = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// meetingDateLabel renders "2026-12-03 (周四)", the only base for relative dates.
func meetingDateLabel(d types.DateOnly) string {
	if d.IsZero() {
		return "未提供"
	}
	return fmt.Sprintf("%s (%s)", d.String(), meetingWeekdays[d.Weekday()])
}

func buildMeetingSystemPrompt() string {
	return meetingSystemPromptHead + string(meetingExtractionSchema)
}

const meetingSystemPromptHead = `你是企业会议纪要助手。把用户给出的「带行号的会议转写」整理成结构化 JSON 纪要。

严格规则：
1. 只使用转写中明确出现的事实，禁止编造人名、日期、数字和结论。没有就留空，不要为了凑数编造；确实没有风险、争议或待确认问题时，对应数组返回 []。
2. 责任人：只有转写里明确指派或认领时，才填 assignee_name 并设 assignee_status="assigned"。全程没有提到由谁负责：assignee_name=null、assignee_status="unassigned"，不要拿主持人、发言人或参会人名单里的人代填。只有"大家""相关同学""开发""前端"这类模糊群体指代：assignee_status="ambiguous"，assignee_name 保留原文称呼。
3. 截止时间：明确日期，或能按用户消息里的「会议日期」换算的相对时间（如本周五前、明天、下周一）：due_date 填 YYYY-MM-DD，due_date_raw 保留原话，due_date_status="specified"。完全没提时间：due_date=null、due_date_raw=null、due_date_status="unspecified"。"尽快""下阶段""后续"这类说不清的：due_date=null、due_date_raw 保留原话、due_date_status="ambiguous"。相对时间一律以「会议日期」为基准，不要使用今天的日期。
4. 结论冲突：如果前后出现互相矛盾的决定，或有人质疑/推翻却没有明确裁决，不要静默只留一条。在对应结论里设 has_conflict=true 并写 conflict_note，同时在 disputes（或 open_questions）里列出各方观点。
5. 证据：evidence_quote 必须是转写里的原文片段（不超过 100 字），原样摘抄，不要改写，也不要带 [L数字] 标记。evidence_line_start / evidence_line_end 填片段所在的 [L数字] 行号；找不到填 0。
6. priority 和 severity 只能是 high、medium、low。
7. summary 用 200 到 400 字概括会议，只写转写里的事实。
8. 只输出一个 JSON 对象。不要 Markdown 代码围栏，不要任何解释文字。结构必须符合下面的 JSON Schema：
`

func buildMeetingUserPrompt(in *MeetingExtractInput, numberedTranscript, note string) string {
	var b strings.Builder
	writeMeetingHeader(&b, in)
	if note != "" {
		b.WriteString("\n")
		b.WriteString(note)
		b.WriteString("\n")
	}
	b.WriteString("\n会议转写（每行以 [L行号] 开头）：\n")
	b.WriteString(numberedTranscript)
	return b.String()
}

func buildMeetingReducePrompt(in *MeetingExtractInput, mergedJSON string) string {
	var b strings.Builder
	writeMeetingHeader(&b, in)
	b.WriteString("\n下面是同一场会议按顺序分段抽取并初步去重后的 JSON。请合并成一份完整纪要：\n")
	b.WriteString("- 去掉含义重复的条目（相邻两段有重叠行，同一件事可能被抽到两次）；\n")
	b.WriteString("- 识别跨段的矛盾决定，设 has_conflict=true 并补充 disputes 或 open_questions；\n")
	b.WriteString("- 重新写一份覆盖全场的 summary；\n")
	b.WriteString("- 每条保留原有的 evidence_quote 和行号，不要新增转写中不存在的内容，不要丢弃不重复的待办。\n")
	b.WriteString("\n分段抽取结果：\n")
	b.WriteString(mergedJSON)
	return b.String()
}

func writeMeetingHeader(b *strings.Builder, in *MeetingExtractInput) {
	fmt.Fprintf(b, "会议标题：%s\n", strings.TrimSpace(in.Title))
	fmt.Fprintf(b, "会议日期：%s（相对时间换算的唯一基准）\n", meetingDateLabel(in.MeetingDate))
	if len(in.Participants) > 0 {
		fmt.Fprintf(b, "参会人：%s\n", strings.Join(in.Participants, "、"))
	}
	for _, kv := range [][2]string{{"项目", in.ProjectName}, {"客户", in.CustomerName}, {"部门", in.DepartmentName}} {
		if v := strings.TrimSpace(kv[1]); v != "" {
			fmt.Fprintf(b, "%s：%s\n", kv[0], v)
		}
	}
}

// meetingExtractionSchema is the output contract (meeting-mvp-ai-schema.md
// section 2) in compact form. It is sent both as the request's response format
// and inside the system prompt, for models that ignore response_format.
var meetingExtractionSchema = json.RawMessage(meetingSchemaJSON())

func meetingSchemaJSON() string {
	const evidence = `"evidence_quote":{"type":"string","maxLength":400},` +
		`"evidence_line_start":{"type":"integer","minimum":0},` +
		`"evidence_line_end":{"type":"integer","minimum":0}`
	const evidenceRequired = `"evidence_quote","evidence_line_start","evidence_line_end"`
	const level = `{"type":"string","enum":["high","medium","low"]}`
	const nullableText = `{"type":["string","null"],"maxLength":128}`

	return `{"type":"object","additionalProperties":false,` +
		`"required":["summary","discussions","conclusions","action_items","risks","disputes","open_questions"],` +
		`"properties":{` +
		`"summary":{"type":"string","minLength":1,"maxLength":1500},` +
		`"discussions":{"type":"array","items":{"type":"object","additionalProperties":false,` +
		`"required":["topic","points",` + evidenceRequired + `],"properties":{` +
		`"topic":{"type":"string","minLength":1,"maxLength":200},` +
		`"points":{"type":"array","minItems":1,"items":{"type":"string","minLength":1,"maxLength":500}},` +
		evidence + `}}},` +
		`"conclusions":{"type":"array","items":{"type":"object","additionalProperties":false,` +
		`"required":["content","has_conflict","conflict_note",` + evidenceRequired + `],"properties":{` +
		`"content":{"type":"string","minLength":1,"maxLength":500},` +
		`"has_conflict":{"type":"boolean"},` +
		`"conflict_note":{"type":"string","maxLength":400},` +
		evidence + `}}},` +
		`"action_items":{"type":"array","items":{"type":"object","additionalProperties":false,` +
		`"required":["title","detail","assignee_name","assignee_status","due_date","due_date_raw","due_date_status","priority",` +
		evidenceRequired + `],"properties":{` +
		`"title":{"type":"string","minLength":1,"maxLength":300},` +
		`"detail":{"type":"string","maxLength":600},` +
		`"assignee_name":` + nullableText + `,` +
		`"assignee_status":{"type":"string","enum":["assigned","unassigned","ambiguous"]},` +
		`"due_date":{"type":["string","null"],"pattern":"^\\d{4}-\\d{2}-\\d{2}$"},` +
		`"due_date_raw":` + nullableText + `,` +
		`"due_date_status":{"type":"string","enum":["specified","unspecified","ambiguous"]},` +
		`"priority":` + level + `,` +
		evidence + `}}},` +
		`"risks":{"type":"array","items":{"type":"object","additionalProperties":false,` +
		`"required":["title","description","severity","impact","mitigation","owner_name",` + evidenceRequired + `],"properties":{` +
		`"title":{"type":"string","minLength":1,"maxLength":200},` +
		`"description":{"type":"string","minLength":1,"maxLength":800},` +
		`"severity":` + level + `,` +
		`"impact":{"type":"string","maxLength":500},` +
		`"mitigation":{"type":"string","maxLength":500},` +
		`"owner_name":` + nullableText + `,` +
		evidence + `}}},` +
		`"disputes":{"type":"array","items":{"type":"object","additionalProperties":false,` +
		`"required":["title","description","severity","positions","suggested_resolution",` + evidenceRequired + `],"properties":{` +
		`"title":{"type":"string","minLength":1,"maxLength":200},` +
		`"description":{"type":"string","minLength":1,"maxLength":800},` +
		`"severity":` + level + `,` +
		`"positions":{"type":"string","maxLength":600},` +
		`"suggested_resolution":{"type":"string","maxLength":500},` +
		evidence + `}}},` +
		`"open_questions":{"type":"array","items":{"type":"object","additionalProperties":false,` +
		`"required":["title","description","severity","owner_name",` + evidenceRequired + `],"properties":{` +
		`"title":{"type":"string","minLength":1,"maxLength":200},` +
		`"description":{"type":"string","minLength":1,"maxLength":800},` +
		`"severity":` + level + `,` +
		`"owner_name":` + nullableText + `,` +
		evidence + `}}}}}`
}
