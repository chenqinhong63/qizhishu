package service

// Deterministic post-validation of a model answer (spec section 3). The model
// is never trusted: every rule here is enforced in Go.
//
//  1. owners: generic words and unknown names never become an "assigned" owner;
//  2. due dates: only a real calendar date survives, and only as "specified";
//  3. levels: anything outside high/medium/low becomes medium;
//  4. evidence: line numbers are checked against the transcript and repaired
//     from the quote, or set to 0 (no location) when they cannot be;
//  5. conflicts: a conflicting conclusion always has a note and a dispute or
//     open question next to it;
//  6. empty lists are legitimate and are not padded;
//  7. think blocks and code fences are removed before parsing (see
//     meeting_extract.go);
//  8. unassigned / unscheduled gaps are left to the UI to aggregate; only an
//     ambiguous owner gets an explicit open question (rule 1).

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	meetingMaxWarnings     = 50
	meetingMaxSummaryRunes = 1500
)

// noOwnerTerms are placeholders a model writes when it has no owner. They mean
// "nobody was named".
var noOwnerTerms = map[string]bool{
	"未知": true, "待定": true, "未分配": true, "待分配": true, "待确认": true, "暂无": true, "无": true,
	"tbd": true, "tba": true, "n/a": true, "na": true, "none": true, "null": true, "unknown": true, "unassigned": true,
	"-": true, "—": true, "?": true, "？": true,
}

// groupOwnerTerms are collective references: somebody was named, but not a
// person. They stay visible as an ambiguous owner.
var groupOwnerTerms = map[string]bool{
	"相关同学": true, "相关人员": true, "相关负责人": true, "相关方": true, "开发": true, "开发同学": true,
	"开发人员": true, "大家": true, "各位": true, "所有人": true, "全员": true, "团队": true, "前端": true,
	"后端": true, "测试": true, "产品": true, "运维": true, "我们": true, "各方": true,
}

var (
	meetingLineMarker = regexp.MustCompile(`\[L\d+\]\s*`)
	meetingSpaces     = regexp.MustCompile(`\s+`)
	meetingNameSplit  = regexp.MustCompile(`[、,，/／;；&＆+]|\s+和\s+|\s+and\s+`)
)

// meetingNormalizer validates and normalises extractions against one
// transcript.
type meetingNormalizer struct {
	total          int      // number of transcript lines
	normLines      []string // per line: lower-cased, whitespace collapsed
	transcriptNorm string   // the whole transcript in the same form
	participants   []string
	warnings       []string
}

func newMeetingNormalizer(lines []string, participants []string) *meetingNormalizer {
	n := &meetingNormalizer{total: len(lines), normLines: make([]string, len(lines))}
	for i, l := range lines {
		n.normLines[i] = meetingFold(l)
	}
	n.transcriptNorm = meetingFold(strings.Join(lines, "\n"))
	for _, p := range participants {
		if p = strings.TrimSpace(p); p != "" {
			n.participants = append(n.participants, meetingFold(p))
		}
	}
	return n
}

func meetingFold(s string) string {
	return strings.ToLower(strings.TrimSpace(meetingSpaces.ReplaceAllString(s, " ")))
}

func (n *meetingNormalizer) warn(msg string) {
	if len(n.warnings) < meetingMaxWarnings {
		n.warnings = append(n.warnings, msg)
	}
}

func meetingTruncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:max]))
}

// meetingDedupKey is the identity of an item for merging: case, spacing and
// punctuation are ignored.
func meetingDedupKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// normalize returns a cleaned copy of ex. It fails only when the answer has no
// summary, which the caller treats like any other invalid answer.
func (n *meetingNormalizer) normalize(ex *types.MeetingExtraction) (*types.MeetingExtraction, error) {
	summary := meetingTruncateRunes(ex.Summary, meetingMaxSummaryRunes)
	if summary == "" {
		return nil, errors.New("summary is empty")
	}
	out := &types.MeetingExtraction{
		Summary:       summary,
		Discussions:   []types.MeetingDiscussion{},
		Conclusions:   []types.MeetingConclusion{},
		ActionItems:   []types.ExtractedActionItem{},
		Risks:         []types.ExtractedRisk{},
		Disputes:      []types.ExtractedDispute{},
		OpenQuestions: []types.ExtractedOpenQuestion{},
	}

	for _, d := range ex.Discussions {
		topic := meetingTruncateRunes(d.Topic, 200)
		if topic == "" {
			n.warn("dropped a discussion without a topic")
			continue
		}
		points := make([]string, 0, len(d.Points))
		for _, p := range d.Points {
			if p = meetingTruncateRunes(p, 500); p != "" {
				points = append(points, p)
			}
		}
		out.Discussions = append(out.Discussions, types.MeetingDiscussion{
			Topic: topic, Points: points, MeetingEvidence: n.evidence(d.MeetingEvidence),
		})
	}

	conflicts := 0
	for _, c := range ex.Conclusions {
		content := meetingTruncateRunes(c.Content, 500)
		if content == "" {
			n.warn("dropped a conclusion without content")
			continue
		}
		note := ""
		if c.HasConflict {
			conflicts++
			note = meetingTruncateRunes(c.ConflictNote, 400)
			if note == "" {
				note = "存在冲突，请对照原文人工确认"
			}
		}
		out.Conclusions = append(out.Conclusions, types.MeetingConclusion{
			ID:      fmt.Sprintf("c-%d", len(out.Conclusions)+1),
			Content: content, HasConflict: c.HasConflict, ConflictNote: note,
			MeetingEvidence: n.evidence(c.MeetingEvidence),
		})
	}

	for _, a := range ex.ActionItems {
		if item, ok := n.actionItem(a); ok {
			out.ActionItems = append(out.ActionItems, item)
		}
	}
	for _, r := range ex.Risks {
		title := meetingTruncateRunes(r.Title, 200)
		if title == "" {
			n.warn("dropped a risk without a title")
			continue
		}
		out.Risks = append(out.Risks, types.ExtractedRisk{
			Title:           title,
			Description:     firstNonEmpty(meetingTruncateRunes(r.Description, 800), title),
			Severity:        types.NormalizeMeetingLevel(r.Severity),
			Impact:          meetingTruncateRunes(r.Impact, 500),
			Mitigation:      meetingTruncateRunes(r.Mitigation, 500),
			OwnerName:       strPtr(n.riskOwner(derefStr(r.OwnerName))),
			MeetingEvidence: n.evidence(r.MeetingEvidence),
		})
	}
	for _, d := range ex.Disputes {
		title := meetingTruncateRunes(d.Title, 200)
		if title == "" {
			n.warn("dropped a dispute without a title")
			continue
		}
		out.Disputes = append(out.Disputes, types.ExtractedDispute{
			Title:               title,
			Description:         firstNonEmpty(meetingTruncateRunes(d.Description, 800), title),
			Severity:            types.NormalizeMeetingLevel(d.Severity),
			Positions:           meetingTruncateRunes(d.Positions, 600),
			SuggestedResolution: meetingTruncateRunes(d.SuggestedResolution, 500),
			MeetingEvidence:     n.evidence(d.MeetingEvidence),
		})
	}
	for _, q := range ex.OpenQuestions {
		title := meetingTruncateRunes(q.Title, 200)
		if title == "" {
			n.warn("dropped an open question without a title")
			continue
		}
		out.OpenQuestions = append(out.OpenQuestions, types.ExtractedOpenQuestion{
			Title:           title,
			Description:     firstNonEmpty(meetingTruncateRunes(q.Description, 800), title),
			Severity:        types.NormalizeMeetingLevel(q.Severity),
			OwnerName:       strPtr(n.riskOwner(derefStr(q.OwnerName))),
			MeetingEvidence: n.evidence(q.MeetingEvidence),
		})
	}

	n.addAmbiguousOwnerQuestions(out)
	n.ensureConflictsAreListed(out, conflicts)
	n.capLists(out)
	return out, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Action items: owner and due date
// ---------------------------------------------------------------------------

func (n *meetingNormalizer) actionItem(a types.ExtractedActionItem) (types.ExtractedActionItem, bool) {
	title := meetingTruncateRunes(a.Title, 300)
	if title == "" {
		n.warn("dropped an action item without a title")
		return types.ExtractedActionItem{}, false
	}
	name, assignee := n.resolveAssignee(derefStr(a.AssigneeName), a.AssigneeStatus, title)
	due, raw, dueStatus := n.resolveDueDate(derefStr(a.DueDate), derefStr(a.DueDateRaw), a.DueDateStatus, title)
	return types.ExtractedActionItem{
		Title:           title,
		Detail:          meetingTruncateRunes(a.Detail, 600),
		AssigneeName:    strPtr(name),
		AssigneeStatus:  assignee,
		DueDate:         strPtr(due),
		DueDateRaw:      strPtr(raw),
		DueDateStatus:   dueStatus,
		Priority:        types.NormalizeMeetingLevel(a.Priority),
		MeetingEvidence: n.evidence(a.MeetingEvidence),
	}, true
}

// resolveAssignee enforces rule 1. It returns the owner text to store ("" for
// none) and the status that matches it.
func (n *meetingNormalizer) resolveAssignee(
	rawName string,
	status types.MeetingAssigneeStatus,
	title string,
) (string, types.MeetingAssigneeStatus) {
	name := meetingTruncateRunes(rawName, types.MeetingMaxDimensionRunes)
	key := strings.ToLower(strings.Trim(name, " \t\u3000。.，,"))

	switch {
	case key == "" || noOwnerTerms[key]:
		return "", types.MeetingAssigneeUnassigned
	case groupOwnerTerms[key]:
		return name, types.MeetingAssigneeAmbiguous
	case status == types.MeetingAssigneeUnassigned:
		// The model contradicts itself; the status says nobody owns it.
		return "", types.MeetingAssigneeUnassigned
	case status == types.MeetingAssigneeAmbiguous:
		return name, types.MeetingAssigneeAmbiguous
	}

	// "assigned" (or an unknown status with a name): a person that appears
	// nowhere in the transcript or participant list was invented.
	if !n.knowsPerson(name) {
		n.warn(fmt.Sprintf("owner %q of %q is not in the transcript or participants; marked ambiguous", name, title))
		return name, types.MeetingAssigneeAmbiguous
	}
	return name, types.MeetingAssigneeAssigned
}

// knowsPerson reports whether every person in name (split on 、/, etc.) is a
// participant or appears in the transcript.
func (n *meetingNormalizer) knowsPerson(name string) bool {
	parts := meetingNameSplit.Split(name, -1)
	seen := 0
	for _, p := range parts {
		p = meetingFold(p)
		if p == "" {
			continue
		}
		seen++
		if strings.Contains(n.transcriptNorm, p) {
			continue
		}
		known := false
		for _, participant := range n.participants {
			if participant == p || strings.Contains(participant, p) || strings.Contains(p, participant) {
				known = true
				break
			}
		}
		if !known {
			return false
		}
	}
	return seen > 0
}

// riskOwner cleans the owner of a risk or open question: placeholders mean
// "no owner", and no status exists for it to downgrade.
func (n *meetingNormalizer) riskOwner(raw string) string {
	name := meetingTruncateRunes(raw, types.MeetingMaxDimensionRunes)
	key := strings.ToLower(strings.Trim(name, " \t\u3000。.，,"))
	if key == "" || noOwnerTerms[key] {
		return ""
	}
	return name
}

// resolveDueDate enforces rule 2. due is "" or a valid YYYY-MM-DD.
func (n *meetingNormalizer) resolveDueDate(
	rawDue, rawText string,
	status types.MeetingDueDateStatus,
	title string,
) (due, raw string, out types.MeetingDueDateStatus) {
	raw = meetingTruncateRunes(rawText, types.MeetingMaxDimensionRunes)
	rawDue = strings.TrimSpace(rawDue)

	invalid := false
	if rawDue != "" {
		if d, ok := parseMeetingDueDate(rawDue); ok {
			due = d
		} else {
			invalid = true
		}
	}

	switch {
	case invalid:
		// "下周五" or 2026-02-30 in the date field: keep the words, drop the date.
		if raw == "" {
			raw = meetingTruncateRunes(rawDue, types.MeetingMaxDimensionRunes)
		}
		n.warn(fmt.Sprintf("due date %q of %q is not a valid calendar date; marked ambiguous", rawDue, title))
		return "", raw, types.MeetingDueDateAmbiguous
	case status == types.MeetingDueDateUnspecified:
		if raw != "" {
			return "", raw, types.MeetingDueDateAmbiguous
		}
		return "", "", types.MeetingDueDateUnspecified
	case status == types.MeetingDueDateAmbiguous:
		return "", raw, types.MeetingDueDateAmbiguous
	case status == types.MeetingDueDateSpecified:
		if due == "" {
			if raw != "" {
				return "", raw, types.MeetingDueDateAmbiguous
			}
			return "", "", types.MeetingDueDateUnspecified
		}
		return due, raw, types.MeetingDueDateSpecified
	}
	// Unknown or empty status: derive it from what is present.
	switch {
	case due != "":
		return due, raw, types.MeetingDueDateSpecified
	case raw != "":
		return "", raw, types.MeetingDueDateAmbiguous
	}
	return "", "", types.MeetingDueDateUnspecified
}

// parseMeetingDueDate accepts YYYY-MM-DD, and a date followed by a time
// ("2026-12-04T18:00:00", "2026-12-04 18:00"), which models sometimes emit.
func parseMeetingDueDate(s string) (string, bool) {
	if len(s) > 10 && (s[10] == 'T' || s[10] == ' ') {
		s = s[:10]
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

// ---------------------------------------------------------------------------
// Evidence
// ---------------------------------------------------------------------------

// evidence enforces rule 4: valid line numbers or 0 ("no location").
func (n *meetingNormalizer) evidence(ev types.MeetingEvidence) types.MeetingEvidence {
	quote := meetingTruncateRunes(meetingLineMarker.ReplaceAllString(ev.Quote, ""), 400)
	start, end := ev.LineStart, ev.LineEnd
	if start >= 1 && end == 0 {
		end = start
	}
	if start >= 1 && start <= n.total && end > n.total {
		end = n.total
	}
	if !(start >= 1 && start <= n.total && end >= start) {
		start, end = 0, 0
		if s, e, ok := n.findQuote(quote); ok {
			start, end = s, e
		}
	}
	return types.MeetingEvidence{Quote: quote, LineStart: start, LineEnd: end}
}

// findQuote locates a quote in the transcript. A quote that spans lines is
// located by its first line.
func (n *meetingNormalizer) findQuote(quote string) (start, end int, ok bool) {
	var parts []string
	for _, p := range strings.Split(quote, "\n") {
		if p = meetingFold(p); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return 0, 0, false
	}
	whole := strings.Join(parts, " ")
	for i, line := range n.normLines {
		if strings.Contains(line, whole) {
			return i + 1, i + 1, true
		}
	}
	for i, line := range n.normLines {
		if strings.Contains(line, parts[0]) {
			end := i + len(parts)
			if end > n.total {
				end = n.total
			}
			return i + 1, end, true
		}
	}
	return 0, 0, false
}

// ---------------------------------------------------------------------------
// Cross-item rules
// ---------------------------------------------------------------------------

// addAmbiguousOwnerQuestions adds "owner to be clarified" open questions for
// action items whose owner is only a group (rule 1).
func (n *meetingNormalizer) addAmbiguousOwnerQuestions(out *types.MeetingExtraction) {
	for _, a := range out.ActionItems {
		if a.AssigneeStatus != types.MeetingAssigneeAmbiguous {
			continue
		}
		covered := false
		for _, q := range out.OpenQuestions {
			if strings.Contains(q.Title, a.Title) || strings.Contains(q.Description, a.Title) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		out.OpenQuestions = append(out.OpenQuestions, types.ExtractedOpenQuestion{
			Title:           meetingTruncateRunes("待明确责任人："+a.Title, 200),
			Description:     meetingTruncateRunes(fmt.Sprintf("待办「%s」的责任人在会上只说了「%s」，没有落到具体个人，请人工指定。", a.Title, derefStr(a.AssigneeName)), 800),
			Severity:        types.MeetingLevelMedium,
			MeetingEvidence: a.MeetingEvidence,
		})
	}
}

// ensureConflictsAreListed enforces rule 5: a conflicting conclusion is never
// the only trace of the disagreement.
func (n *meetingNormalizer) ensureConflictsAreListed(out *types.MeetingExtraction, conflicts int) {
	if conflicts == 0 || len(out.Disputes)+len(out.OpenQuestions) > 0 {
		return
	}
	for _, c := range out.Conclusions {
		if !c.HasConflict {
			continue
		}
		out.OpenQuestions = append(out.OpenQuestions, types.ExtractedOpenQuestion{
			Title:           meetingTruncateRunes("结论存在冲突："+c.Content, 200),
			Description:     firstNonEmpty(c.ConflictNote, "结论存在冲突，请人工裁决"),
			Severity:        types.MeetingLevelHigh,
			MeetingEvidence: c.MeetingEvidence,
		})
	}
	n.warn("a conflicting conclusion had no dispute or open question; added open questions")
}

func (n *meetingNormalizer) capLists(out *types.MeetingExtraction) {
	max := types.MeetingMaxListItems
	if len(out.Discussions) > max {
		out.Discussions = out.Discussions[:max]
		n.warn("discussions were capped")
	}
	if len(out.Conclusions) > max {
		out.Conclusions = out.Conclusions[:max]
		n.warn("conclusions were capped")
	}
	if len(out.ActionItems) > max {
		out.ActionItems = out.ActionItems[:max]
		n.warn("action items were capped")
	}
	if len(out.Risks)+len(out.Disputes)+len(out.OpenQuestions) > max {
		n.warn("risks, disputes and open questions exceed the per-meeting limit")
		if len(out.Risks) > max {
			out.Risks = out.Risks[:max]
		}
	}
}

// ---------------------------------------------------------------------------
// Mapping to persistence
// ---------------------------------------------------------------------------

// ToGenerationResult maps a validated extraction to what the repository stores.
// Risks, disputes and open questions share one table (kind tells them apart);
// a dispute's positions and suggested resolution are stored as impact and
// mitigation.
func (r *MeetingExtractResult) ToGenerationResult(
	tenantID uint64,
	meetingID string,
	generationVersion int,
	generatedAt time.Time,
) (*types.MeetingGenerationResult, error) {
	raw, err := r.RawAIOutput()
	if err != nil {
		return nil, err
	}
	ex := r.Extraction
	res := &types.MeetingGenerationResult{
		TenantID:          tenantID,
		MeetingID:         meetingID,
		GenerationVersion: generationVersion,
		ModelID:           r.Meta.ModelID,
		Summary:           ex.Summary,
		Discussions:       types.MeetingDiscussions(ex.Discussions),
		Conclusions:       types.MeetingConclusions(ex.Conclusions),
		RawAIOutput:       raw,
		GeneratedAt:       generatedAt,
	}

	for _, a := range ex.ActionItems {
		item := &types.MeetingActionItem{
			ID: uuid.NewString(), TenantID: tenantID, MeetingID: meetingID,
			Title: a.Title, Detail: a.Detail,
			AssigneeName: derefStr(a.AssigneeName), AssigneeStatus: a.AssigneeStatus,
			DueDateRaw: derefStr(a.DueDateRaw), DueDateStatus: a.DueDateStatus,
			Priority: a.Priority, Status: types.MeetingActionOpen,
			EvidenceQuote: a.Quote, EvidenceLineStart: a.LineStart, EvidenceLineEnd: a.LineEnd,
			Source: types.MeetingItemSourceAI,
		}
		if a.DueDate != nil {
			d, err := types.ParseDateOnly(*a.DueDate)
			if err != nil {
				return nil, fmt.Errorf("normalised due date %q is invalid: %w", *a.DueDate, err)
			}
			item.DueDate = &d
		}
		res.ActionItems = append(res.ActionItems, item)
	}

	newRisk := func(kind types.MeetingRiskKind, title, desc string, sev types.MeetingLevel,
		impact, mitigation, owner string, ev types.MeetingEvidence) *types.MeetingRisk {
		return &types.MeetingRisk{
			ID: uuid.NewString(), TenantID: tenantID, MeetingID: meetingID,
			Kind: kind, Title: title, Description: desc, Severity: sev,
			Impact: impact, Mitigation: mitigation, OwnerName: owner, Status: types.MeetingRiskOpen,
			EvidenceQuote: ev.Quote, EvidenceLineStart: ev.LineStart, EvidenceLineEnd: ev.LineEnd,
			Source: types.MeetingItemSourceAI,
		}
	}
	for _, x := range ex.Risks {
		res.Risks = append(res.Risks, newRisk(types.MeetingRiskKindRisk, x.Title, x.Description, x.Severity,
			x.Impact, x.Mitigation, derefStr(x.OwnerName), x.MeetingEvidence))
	}
	for _, x := range ex.Disputes {
		res.Risks = append(res.Risks, newRisk(types.MeetingRiskKindDispute, x.Title, x.Description, x.Severity,
			x.Positions, x.SuggestedResolution, "", x.MeetingEvidence))
	}
	for _, x := range ex.OpenQuestions {
		res.Risks = append(res.Risks, newRisk(types.MeetingRiskKindOpenQuestion, x.Title, x.Description, x.Severity,
			"", "", derefStr(x.OwnerName), x.MeetingEvidence))
	}
	return res, nil
}
