package service

import (
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// RenderMeetingMarkdown turns the (human-confirmed) minutes of a meeting into
// the canonical Markdown document that is archived into a knowledge base.
//
// The output is deterministic: the same meeting always renders the same bytes,
// so re-archiving unchanged minutes rewrites an identical document. The fixed
// headings let the Markdown chunker build useful breadcrumbs ("会议纪要 >
// 待办事项"), and every section is always present, with "暂无" when empty, so
// retrieval never depends on which sections the model happened to fill.
//
// m must carry its action items and risks (GetMeetingDetail). Free text is
// kept on one line wherever it sits inside a list or a table, so a stray
// newline, "|" or heading marker in a person's wording cannot break the
// structure around it.
func RenderMeetingMarkdown(m *types.Meeting) string {
	var b strings.Builder
	line := func(format string, args ...any) {
		fmt.Fprintf(&b, format, args...)
		b.WriteByte('\n')
	}
	blank := func() { b.WriteByte('\n') }

	line("# %s", meetingMdTitle(m.Title))
	blank()

	line("## 会议基本信息")
	blank()
	line("- 会议日期：%s", meetingMdValue(m.MeetingDate.String()))
	line("- 项目：%s", meetingMdValue(m.ProjectName))
	line("- 客户：%s", meetingMdValue(m.CustomerName))
	line("- 部门：%s", meetingMdValue(m.DepartmentName))
	line("- 参会人：%s", meetingMdValue(strings.Join(meetingMdOneLineAll(m.Participants), "、")))
	line("- 会议系统 ID：%s", m.ID)
	blank()

	line("## 会议摘要")
	blank()
	if summary := strings.TrimSpace(m.Summary); summary != "" {
		line("%s", summary)
	} else {
		line("暂无")
	}
	blank()

	line("## 核心讨论内容")
	blank()
	if len(m.Discussions) == 0 {
		line("暂无")
		blank()
	}
	for i, d := range m.Discussions {
		line("### %d. %s", i+1, meetingMdValue(meetingMdOneLine(d.Topic)))
		blank()
		for _, p := range d.Points {
			if p = meetingMdOneLine(p); p != "" {
				line("- %s", p)
			}
		}
		if ev := meetingMdEvidenceLine(d.MeetingEvidence); ev != "" {
			line("- %s", ev)
		}
		blank()
	}

	line("## 会议结论")
	blank()
	if len(m.Conclusions) == 0 {
		line("暂无")
		blank()
	}
	for i, c := range m.Conclusions {
		line("%d. %s", i+1, meetingMdValue(meetingMdOneLine(c.Content)))
		if c.HasConflict {
			if note := meetingMdOneLine(c.ConflictNote); note != "" {
				line("   - 存在分歧：%s", note)
			} else {
				line("   - 存在分歧")
			}
		}
		if ev := meetingMdEvidenceLine(c.MeetingEvidence); ev != "" {
			line("   - %s", ev)
		}
	}
	if len(m.Conclusions) > 0 {
		blank()
	}

	line("## 待办事项")
	blank()
	if len(m.ActionItems) == 0 {
		line("暂无")
	} else {
		line("| 任务 | 责任人 | 预计完成时间 | 优先级 | 状态 | 原文依据 |")
		line("| --- | --- | --- | --- | --- | --- |")
		for _, a := range m.ActionItems {
			line("| %s | %s | %s | %s | %s | %s |",
				meetingMdCell(meetingMdActionTask(a)),
				meetingMdCell(meetingMdAssignee(a)),
				meetingMdCell(meetingMdDue(a)),
				meetingMdLevelLabel(a.Priority),
				meetingMdActionStatusLabel(a.Status),
				meetingMdCell(meetingMdEvidenceCell(a.EvidenceQuote, a.EvidenceLineStart, a.EvidenceLineEnd)))
		}
	}
	blank()

	line("## 潜在风险、争议与待确认事项")
	blank()
	for _, group := range []struct {
		kind  types.MeetingRiskKind
		title string
	}{
		{types.MeetingRiskKindRisk, "风险"},
		{types.MeetingRiskKindDispute, "争议"},
		{types.MeetingRiskKindOpenQuestion, "待确认事项"},
	} {
		line("### %s", group.title)
		blank()
		count := 0
		for _, r := range m.Risks {
			if r.Kind != group.kind {
				continue
			}
			count++
			meetingMdWriteRisk(line, r)
		}
		if count == 0 {
			line("暂无")
		}
		blank()
	}

	return strings.TrimRight(b.String(), "\n") + "\n"
}

func meetingMdWriteRisk(line func(string, ...any), r *types.MeetingRisk) {
	head := []string{"严重程度：" + meetingMdLevelLabel(r.Severity), "状态：" + meetingMdRiskStatusLabel(r.Status)}
	if owner := meetingMdOneLine(r.OwnerName); owner != "" {
		head = append(head, "负责人："+owner)
	}
	line("- **%s**（%s）", meetingMdValue(meetingMdOneLine(r.Title)), strings.Join(head, "，"))

	descLabel, impactLabel, mitigationLabel := "描述", "影响", "应对措施"
	if r.Kind == types.MeetingRiskKindDispute {
		descLabel, impactLabel, mitigationLabel = "争议说明", "各方立场", "建议方案"
	}
	for _, f := range []struct{ label, text string }{
		{descLabel, r.Description},
		{impactLabel, r.Impact},
		{mitigationLabel, r.Mitigation},
	} {
		if text := meetingMdOneLine(f.text); text != "" {
			line("  - %s：%s", f.label, text)
		}
	}
	if ev := meetingMdEvidenceLine(types.MeetingEvidence{
		Quote: r.EvidenceQuote, LineStart: r.EvidenceLineStart, LineEnd: r.EvidenceLineEnd,
	}); ev != "" {
		line("  - %s", ev)
	}
}

// ---------------------------------------------------------------------------
// Text helpers
// ---------------------------------------------------------------------------

// meetingMdOneLine collapses every run of whitespace, newlines included, into
// one space.
func meetingMdOneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func meetingMdOneLineAll(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item = meetingMdOneLine(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// meetingMdValue shows a placeholder instead of an empty value.
func meetingMdValue(s string) string {
	if strings.TrimSpace(s) == "" {
		return "未填写"
	}
	return s
}

// meetingMdTitle keeps the document title on one line and free of the heading
// marker, which would otherwise start a second heading.
func meetingMdTitle(title string) string {
	title = strings.TrimLeft(meetingMdOneLine(title), "# ")
	if title == "" {
		return "未命名会议"
	}
	return title
}

// meetingMdCell makes text safe inside a table cell.
func meetingMdCell(s string) string {
	s = strings.ReplaceAll(meetingMdOneLine(s), "|", "\\|")
	if s == "" {
		return "—"
	}
	return s
}

func meetingMdLines(start, end int) string {
	switch {
	case start > 0 && end > start:
		return fmt.Sprintf("转写第 %d–%d 行", start, end)
	case start > 0:
		return fmt.Sprintf("转写第 %d 行", start)
	}
	return ""
}

// meetingMdEvidenceLine is the "原文依据" list entry under a statement.
func meetingMdEvidenceLine(e types.MeetingEvidence) string {
	quote := meetingMdOneLine(e.Quote)
	lines := meetingMdLines(e.LineStart, e.LineEnd)
	switch {
	case quote == "" && lines == "":
		return ""
	case quote == "":
		return "原文依据：" + lines
	case lines == "":
		return "原文依据：“" + quote + "”"
	}
	return "原文依据（" + lines + "）：“" + quote + "”"
}

func meetingMdEvidenceCell(quote string, start, end int) string {
	quote = meetingMdOneLine(quote)
	lines := meetingMdLines(start, end)
	switch {
	case quote == "":
		return lines
	case lines == "":
		return "“" + quote + "”"
	}
	return "“" + quote + "”（" + lines + "）"
}

// ---------------------------------------------------------------------------
// Action items and labels
// ---------------------------------------------------------------------------

func meetingMdActionTask(a *types.MeetingActionItem) string {
	title := meetingMdOneLine(a.Title)
	if detail := meetingMdOneLine(a.Detail); detail != "" {
		return title + "：" + detail
	}
	return title
}

// meetingMdAssignee states plainly when nobody owns the task, so a question
// like "谁负责 X" is answered with "待分配" instead of a guess.
func meetingMdAssignee(a *types.MeetingActionItem) string {
	name := meetingMdOneLine(a.AssigneeName)
	switch a.AssigneeStatus {
	case types.MeetingAssigneeAssigned:
		if name != "" {
			return name
		}
		return "待分配"
	case types.MeetingAssigneeAmbiguous:
		if name != "" {
			return name + "（待确认）"
		}
		return "待确认"
	}
	if name != "" {
		return name
	}
	return "待分配"
}

func meetingMdDue(a *types.MeetingActionItem) string {
	raw := meetingMdOneLine(a.DueDateRaw)
	if a.DueDate != nil && !a.DueDate.IsZero() {
		return a.DueDate.String()
	}
	switch a.DueDateStatus {
	case types.MeetingDueDateAmbiguous:
		if raw != "" {
			return raw + "（待确认）"
		}
		return "待确认"
	}
	if raw != "" {
		return raw
	}
	return "未定"
}

func meetingMdLevelLabel(l types.MeetingLevel) string {
	switch types.NormalizeMeetingLevel(l) {
	case types.MeetingLevelHigh:
		return "高"
	case types.MeetingLevelLow:
		return "低"
	}
	return "中"
}

func meetingMdActionStatusLabel(s types.MeetingActionStatus) string {
	switch s {
	case types.MeetingActionInProgress:
		return "进行中"
	case types.MeetingActionDone:
		return "已完成"
	case types.MeetingActionCancelled:
		return "已取消"
	}
	return "待办"
}

func meetingMdRiskStatusLabel(s types.MeetingRiskStatus) string {
	switch s {
	case types.MeetingRiskConfirmed:
		return "已确认"
	case types.MeetingRiskMitigated:
		return "已缓解"
	case types.MeetingRiskResolved:
		return "已解决"
	case types.MeetingRiskDismissed:
		return "已忽略"
	}
	return "待处理"
}
