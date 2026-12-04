import assert from 'node:assert/strict'
import test from 'node:test'
import type { Meeting, MeetingActionItem, MeetingRisk } from '@/api/meeting'
import {
  actionItemFormFrom,
  actionItemInputFromForm,
  archiveTargetKnowledgeBases,
  canArchiveMeeting,
  canGenerateMeeting,
  isGenerationStale,
  canConfirmStatus,
  canUnconfirmStatus,
  emptyActionItemForm,
  emptyConclusionDraft,
  emptyDiscussionDraft,
  emptyRiskForm,
  evidenceCovers,
  generateConflictKind,
  groupRisksByKind,
  hasEvidence,
  hasGeneratedContent,
  isEditableStatus,
  isLockedStatus,
  knowledgeBaseCanIndex,
  minutesFormChanged,
  minutesFormFrom,
  minutesInputFromForm,
  needsPolling,
  normalizeExtraTags,
  openQuestionCount,
  parseLineNumber,
  resolveEvidence,
  riskInputFromForm,
  splitTranscriptLines,
  unassignedActionCount,
  undatedActionCount,
  validateActionItemForm,
  validateMinutesForm,
  validateRiskForm,
} from './meetingWorkbenchState.ts'

function action(over: Partial<MeetingActionItem> = {}): MeetingActionItem {
  return {
    id: 'a1',
    meeting_id: 'm1',
    sort_order: 0,
    title: '发报价单',
    detail: '',
    assignee_user_id: 'u1',
    assignee_name: '张三',
    assignee_status: 'assigned',
    due_date: '2026-12-04',
    due_date_raw: '本周五前',
    due_date_status: 'specified',
    priority: 'high',
    status: 'open',
    source: 'ai',
    is_edited: false,
    evidence_quote: '周五前发出',
    evidence_line_start: 3,
    evidence_line_end: 4,
    created_at: '',
    updated_at: '',
    ...over,
  }
}

function risk(over: Partial<MeetingRisk> = {}): MeetingRisk {
  return {
    id: 'r1',
    meeting_id: 'm1',
    sort_order: 0,
    kind: 'risk',
    title: '进度风险',
    description: '',
    severity: 'medium',
    impact: '',
    mitigation: '',
    owner_name: '',
    status: 'open',
    source: 'ai',
    is_edited: false,
    evidence_quote: '',
    evidence_line_start: 0,
    evidence_line_end: 0,
    created_at: '',
    updated_at: '',
    ...over,
  }
}

test('transcript lines are numbered the way the server numbers them', () => {
  assert.deepEqual(splitTranscriptLines('a\r\nb\rc\nd'), ['a', 'b', 'c', 'd'])
  // Blank lines keep their number: line 3 is "c".
  assert.deepEqual(splitTranscriptLines('a\n\nc'), ['a', '', 'c'])
  assert.deepEqual(splitTranscriptLines(''), [''])
})

test('evidence resolves against the transcript and is dropped when out of range', () => {
  const ref = resolveEvidence({ evidence_quote: ' hi ', evidence_line_start: 2, evidence_line_end: 3 }, 5)
  assert.deepEqual(ref, { start: 2, end: 3, quote: 'hi' })
  // end 0 or before start means a single line
  assert.deepEqual(resolveEvidence({ evidence_line_start: 2, evidence_line_end: 0 }, 5), { start: 2, end: 2, quote: '' })
  assert.deepEqual(resolveEvidence({ evidence_line_start: 4, evidence_line_end: 2 }, 5), { start: 4, end: 4, quote: '' })
  // the end is clamped to the transcript
  assert.deepEqual(resolveEvidence({ evidence_line_start: 4, evidence_line_end: 99 }, 5), { start: 4, end: 5, quote: '' })
  // 0 means none; past the end (transcript edited since) is unusable
  assert.equal(resolveEvidence({ evidence_line_start: 0 }, 5), null)
  assert.equal(resolveEvidence({ evidence_line_start: 6 }, 5), null)
  assert.equal(resolveEvidence({}, 5), null)
})

test('hasEvidence is true for a line or a quote, and covers is inclusive', () => {
  assert.equal(hasEvidence({ evidence_line_start: 2 }), true)
  assert.equal(hasEvidence({ evidence_quote: '  x ' }), true)
  assert.equal(hasEvidence({ evidence_quote: '  ', evidence_line_start: 0 }), false)
  const ref = { start: 2, end: 4, quote: '' }
  assert.equal(evidenceCovers(ref, 1), false)
  assert.equal(evidenceCovers(ref, 2), true)
  assert.equal(evidenceCovers(ref, 4), true)
  assert.equal(evidenceCovers(ref, 5), false)
  assert.equal(evidenceCovers(null, 1), false)
})

test('status rules match the server state machine', () => {
  assert.deepEqual(
    (['draft', 'generating', 'generated', 'failed', 'confirmed', 'archived'] as const).map(isEditableStatus),
    [true, false, true, true, false, false],
  )
  assert.deepEqual(
    (['draft', 'generating', 'generated', 'failed', 'confirmed', 'archived'] as const).map(isLockedStatus),
    [false, false, false, false, true, true],
  )
  assert.equal(canConfirmStatus('generated'), true)
  assert.equal(canConfirmStatus('draft'), false)
  assert.equal(canUnconfirmStatus('confirmed'), true)
  assert.equal(canUnconfirmStatus('archived'), true)
  assert.equal(canUnconfirmStatus('generated'), false)
  assert.equal(canArchiveMeeting({ status: 'confirmed', archive_status: 'failed' }), true)
  assert.equal(canArchiveMeeting({ status: 'confirmed', archive_status: 'archiving' }), false)
  // an archived meeting must be unconfirmed and confirmed again first
  assert.equal(canArchiveMeeting({ status: 'archived', archive_status: 'archived' }), false)
  assert.equal(needsPolling({ status: 'generating', archive_status: 'not_archived' }), true)
  assert.equal(needsPolling({ status: 'confirmed', archive_status: 'archiving' }), true)
  assert.equal(needsPolling({ status: 'generated', archive_status: 'not_archived' }), false)
})

test('a silent generating or archiving run can be retried, like the server allows', () => {
  const now = Date.parse('2026-12-04T12:00:00Z')
  const minutesAgo = (n: number) => new Date(now - n * 60_000).toISOString()

  // generating: fresh runs wait, stale (or start time unknown) runs may be retried
  assert.equal(canGenerateMeeting({ status: 'generating', generation_started_at: minutesAgo(2) }, now), false)
  assert.equal(canGenerateMeeting({ status: 'generating', generation_started_at: minutesAgo(11) }, now), true)
  assert.equal(canGenerateMeeting({ status: 'generating' }, now), true)
  assert.equal(canGenerateMeeting({ status: 'draft' }, now), true)
  assert.equal(canGenerateMeeting({ status: 'confirmed' }, now), false)
  assert.equal(isGenerationStale({ status: 'generated', generation_started_at: minutesAgo(60) }, now), false)

  // archiving: only after it has been untouched for the stale window
  const archiving = { status: 'confirmed', archive_status: 'archiving' } as const
  assert.equal(canArchiveMeeting({ ...archiving, updated_at: minutesAgo(1) }, now), false)
  assert.equal(canArchiveMeeting({ ...archiving, updated_at: minutesAgo(11) }, now), true)
  assert.equal(canArchiveMeeting({ ...archiving }, now), false)
  assert.equal(canArchiveMeeting({ status: 'archived', archive_status: 'archiving', updated_at: minutesAgo(60) }, now), false)
})
test('a silent generating or archiving run can be retried, like the server allows', () => {
  const now = Date.parse('2026-12-04T12:00:00Z')
  const minutesAgo = (n: number) => new Date(now - n * 60_000).toISOString()

  // generating: fresh runs wait, stale (or start time unknown) runs may be retried
  assert.equal(canGenerateMeeting({ status: 'generating', generation_started_at: minutesAgo(2) }, now), false)
  assert.equal(canGenerateMeeting({ status: 'generating', generation_started_at: minutesAgo(11) }, now), true)
  assert.equal(canGenerateMeeting({ status: 'generating' }, now), true)
  assert.equal(canGenerateMeeting({ status: 'draft' }, now), true)
  assert.equal(canGenerateMeeting({ status: 'confirmed' }, now), false)
  assert.equal(isGenerationStale({ status: 'generated', generation_started_at: minutesAgo(60) }, now), false)

  // archiving: only after it has been untouched for the stale window
  const archiving = { status: 'confirmed', archive_status: 'archiving' } as const
  assert.equal(canArchiveMeeting({ ...archiving, updated_at: minutesAgo(1) }, now), false)
  assert.equal(canArchiveMeeting({ ...archiving, updated_at: minutesAgo(11) }, now), true)
  assert.equal(canArchiveMeeting({ ...archiving }, now), false)
  assert.equal(canArchiveMeeting({ status: 'archived', archive_status: 'archiving', updated_at: minutesAgo(60) }, now), false)
})
test('generated content detection and the manual-edit conflict', () => {
  const base = { summary: '', discussions: [], conclusions: [], action_items: [], risks: [] } as Pick<
    Meeting,
    'summary' | 'discussions' | 'conclusions' | 'action_items' | 'risks'
  >
  assert.equal(hasGeneratedContent(base), false)
  assert.equal(hasGeneratedContent({ ...base, summary: ' x ' }), true)
  assert.equal(hasGeneratedContent({ ...base, risks: [risk()] }), true)
  assert.equal(generateConflictKind({ status: 409, message: 'meeting has manual edits; set force_overwrite to regenerate' }), 'manualEdits')
  assert.equal(generateConflictKind({ status: 409, message: 'meeting generation is already in progress' }), 'other')
  assert.equal(generateConflictKind({ status: 500, message: 'manual edits' }), 'other')
  assert.equal(generateConflictKind(null), 'other')
})

test('counts used by tabs and the confirm warning', () => {
  const items = [
    action(),
    action({ assignee_status: 'unassigned', assignee_name: '' }),
    action({ assignee_status: 'ambiguous', due_date_status: 'unspecified', due_date: null }),
  ]
  assert.equal(unassignedActionCount(items), 2)
  assert.equal(undatedActionCount(items), 1)
  const risks = [
    risk({ kind: 'open_question' }),
    risk({ kind: 'open_question', status: 'resolved' }),
    risk({ kind: 'dispute' }),
  ]
  assert.equal(openQuestionCount(risks), 1)
  const grouped = groupRisksByKind(risks)
  assert.deepEqual([grouped.risk.length, grouped.dispute.length, grouped.open_question.length], [0, 1, 2])
})

test('line numbers parse strictly', () => {
  assert.equal(parseLineNumber(''), 0)
  assert.equal(parseLineNumber(' 12 '), 12)
  assert.equal(parseLineNumber('0'), null)
  assert.equal(parseLineNumber('-1'), null)
  assert.equal(parseLineNumber('1.5'), null)
  assert.equal(parseLineNumber('abc'), null)
})

test('an action item form needs a title and consistent evidence lines', () => {
  const form = emptyActionItemForm()
  assert.deepEqual(validateActionItemForm(form), ['titleRequired'])
  form.title = '  发报价单 '
  assert.deepEqual(validateActionItemForm(form), [])
  form.evidenceStart = '5'
  form.evidenceEnd = '3'
  assert.deepEqual(validateActionItemForm(form), ['lineOrder'])
  form.evidenceStart = ''
  form.evidenceEnd = '3'
  assert.deepEqual(validateActionItemForm(form), ['lineInvalid'])
  form.evidenceStart = 'x'
  assert.deepEqual(validateActionItemForm(form), ['lineInvalid'])
  form.evidenceStart = '1'
  form.evidenceEnd = ''
  assert.deepEqual(validateActionItemForm(form), [])
  form.title = '字'.repeat(5001)
  assert.deepEqual(validateActionItemForm(form), ['titleTooLong'])
})

test('the action item request follows what the person typed', () => {
  const original = action()
  const form = actionItemFormFrom(original)
  assert.equal(form.assigneeName, '张三')
  assert.equal(form.dueDate, '2026-12-04')
  assert.equal(form.evidenceStart, '3')

  // unchanged name keeps the linked account (no assignee_user_id sent)
  let input = actionItemInputFromForm(form, original)
  assert.equal(input.assignee_status, 'assigned')
  assert.equal(input.assignee_user_id, undefined)
  assert.equal(input.due_date_status, 'specified')
  assert.equal(input.due_date, '2026-12-04')

  // a different name drops the link
  form.assigneeName = ' 李四 '
  input = actionItemInputFromForm(form, original)
  assert.equal(input.assignee_name, '李四')
  assert.equal(input.assignee_user_id, '')

  // clearing both fields is an explicit "unassigned" and "unspecified"
  form.assigneeName = ''
  form.dueDate = ''
  input = actionItemInputFromForm(form, original)
  assert.deepEqual(
    [input.assignee_status, input.assignee_name, input.assignee_user_id, input.due_date_status, input.due_date],
    ['unassigned', '', '', 'unspecified', ''],
  )

  // an ambiguous assignee is shown empty, so saving it unchanged resolves it to unassigned
  const ambiguous = action({ assignee_status: 'ambiguous', assignee_name: '' })
  assert.equal(actionItemFormFrom(ambiguous).assigneeName, '')

  // evidence: empty boxes are 0 (none)
  const bare = emptyActionItemForm()
  bare.title = 't'
  const bareInput = actionItemInputFromForm(bare)
  assert.deepEqual([bareInput.evidence_line_start, bareInput.evidence_line_end], [0, 0])
})

test('a risk form needs a title and builds a full request', () => {
  const form = emptyRiskForm('dispute')
  assert.deepEqual(validateRiskForm(form), ['titleRequired'])
  form.title = ' 发布时间分歧 '
  form.ownerName = ' 王五 '
  form.evidenceStart = '7'
  const input = riskInputFromForm(form)
  assert.equal(input.kind, 'dispute')
  assert.equal(input.title, '发布时间分歧')
  assert.equal(input.owner_name, '王五')
  assert.equal(input.evidence_line_start, 7)
  assert.equal(input.evidence_line_end, 0)
  form.description = 'x'.repeat(5001)
  assert.deepEqual(validateRiskForm(form), ['descriptionTooLong'])
})

test('the minutes form round-trips and keeps existing evidence', () => {
  const m = {
    summary: ' 摘要 ',
    discussions: [
      { topic: '议题', points: ['a', 'b'], evidence_quote: 'q', evidence_line_start: 2, evidence_line_end: 3 },
    ],
    conclusions: [
      { id: 'c-1', content: '结论', has_conflict: true, conflict_note: '冲突', evidence_quote: 'q2', evidence_line_start: 5, evidence_line_end: 5 },
    ],
  }
  const form = minutesFormFrom(m)
  assert.equal(form.discussions[0].pointsText, 'a\nb')
  assert.equal(minutesFormChanged(form, m), false)

  form.discussions[0].pointsText = 'a\n\n  c  \n'
  form.conclusions[0].content = ' 新结论 '
  assert.equal(minutesFormChanged(form, m), true)
  const input = minutesInputFromForm(form)
  assert.equal(input.summary, '摘要')
  assert.deepEqual(input.discussions[0].points, ['a', 'c'])
  assert.equal(input.discussions[0].evidence_line_start, 2)
  assert.equal(input.conclusions[0].content, '新结论')
  assert.equal(input.conclusions[0].id, 'c-1')
  assert.equal(input.conclusions[0].evidence_line_end, 5)

  // the conflict note is dropped when the flag is off
  form.conclusions[0].hasConflict = false
  assert.equal(minutesInputFromForm(form).conclusions[0].conflict_note, '')

  // new entries carry no evidence and get their id from the server
  form.discussions.push({ ...emptyDiscussionDraft(), topic: '新议题' })
  form.conclusions.push({ ...emptyConclusionDraft(), content: '另一条' })
  const grown = minutesInputFromForm(form)
  assert.equal(grown.discussions[1].evidence_line_start, 0)
  assert.equal(grown.conclusions[1].id, '')
})

test('minutes validation flags blank entries and oversized text', () => {
  const form = minutesFormFrom({ summary: '', discussions: [], conclusions: [] })
  assert.deepEqual(validateMinutesForm(form), [])
  form.discussions.push(emptyDiscussionDraft())
  form.conclusions.push(emptyConclusionDraft())
  assert.deepEqual(validateMinutesForm(form).sort(), ['contentRequired', 'topicRequired'])
  form.discussions[0].topic = 't'
  form.conclusions[0].content = 'c'
  form.summary = 'x'.repeat(5001)
  assert.deepEqual(validateMinutesForm(form), ['summaryTooLong'])
})

test('archive targets are the caller own document knowledge bases', () => {
  const list = [
    { id: 'a', name: 'A', type: 'document', tenant_id: 7 },
    { id: 'b', name: 'B', type: 'faq', tenant_id: 7 },
    { id: 'c', name: 'C', type: 'document', tenant_id: 8 },
    { id: 'd', name: 'D', tenant_id: 7 },
    { id: 'e', name: 'E', type: 'document', tenant_id: 7, is_temporary: true },
    { id: '', name: 'F', type: 'document', tenant_id: 7 },
  ]
  assert.deepEqual(archiveTargetKnowledgeBases(list, 7).map((k) => k.id), ['a', 'd'])
  assert.deepEqual(archiveTargetKnowledgeBases(list, '7').map((k) => k.id), ['a', 'd'])
  // without a known tenant the list is not narrowed by tenant
  assert.deepEqual(archiveTargetKnowledgeBases(list, null).map((k) => k.id), ['a', 'c', 'd'])
})

test('a knowledge base can take minutes only if it can index them', () => {
  // vector indexing needs an embedding model (the server answers 400 otherwise)
  assert.equal(knowledgeBaseCanIndex({ id: 'a', name: 'A', embedding_model_id: 'emb-1' }), true)
  assert.equal(knowledgeBaseCanIndex({ id: 'a', name: 'A', embedding_model_id: '' }), false)
  assert.equal(knowledgeBaseCanIndex({ id: 'a', name: 'A', embedding_model_id: '  ' }), false)
  assert.equal(knowledgeBaseCanIndex({ id: 'a', name: 'A' }), false)
  // vector indexing switched off: no embedding model needed
  assert.equal(knowledgeBaseCanIndex({ id: 'a', name: 'A', embedding_model_id: '', indexing_strategy: { vector_enabled: false } }), true)
  assert.equal(knowledgeBaseCanIndex({ id: 'a', name: 'A', embedding_model_id: '', indexing_strategy: { vector_enabled: true } }), false)
})

test('extra tags are trimmed, unique and capped', () => {
  assert.deepEqual(normalizeExtraTags([' a ', '', 'a', 'b ']), ['a', 'b'])
  assert.equal(normalizeExtraTags(Array.from({ length: 30 }, (_, i) => `t${i}`)).length, 20)
})
