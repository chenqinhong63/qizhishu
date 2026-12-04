// Pure logic behind the meeting workbench. Kept free of Vue and of the HTTP
// client so node:test can load it: value imports are relative, type imports
// use "@/" (they are erased).
import type {
  Meeting,
  MeetingActionItem,
  MeetingActionItemInput,
  MeetingActionStatus,
  MeetingAssigneeStatus,
  MeetingDiscussion,
  MeetingConclusion,
  MeetingLevel,
  MeetingRisk,
  MeetingRiskInput,
  MeetingRiskKind,
  MeetingRiskStatus,
  MeetingStatus,
} from '@/api/meeting'
import { countChars } from './meetingListState.ts'

/** Server limit for free text fields (MeetingMaxTextRunes). */
export const MEETING_TEXT_LIMIT = 5000
export const MEETING_TITLE_LIMIT = 255
export const MEETING_NAME_LIMIT = 128
export const MEETING_LIST_LIMIT = 200

// ---------------------------------------------------------------------------
// Transcript lines and evidence
// ---------------------------------------------------------------------------

/**
 * Splits a transcript exactly the way the server numbers it: CRLF and lone CR
 * become LF, then every LF starts a new line. Blank lines keep their number, so
 * the line a model cites ("L12") is always index 11 here.
 */
export function splitTranscriptLines(text: string): string[] {
  return text.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n')
}

export interface EvidenceSource {
  evidence_quote?: string
  evidence_line_start?: number
  evidence_line_end?: number
}

/** A resolved, in-range evidence reference. Lines are 1-based and inclusive. */
export interface EvidenceRef {
  start: number
  end: number
  quote: string
}

/**
 * Resolves a stored evidence reference against the current transcript.
 * Returns null when it carries no usable line (0 means "none" on the server) or
 * points past the end of the transcript, which happens after the transcript was
 * edited without regenerating.
 */
export function resolveEvidence(source: EvidenceSource, totalLines: number): EvidenceRef | null {
  const start = source.evidence_line_start ?? 0
  const rawEnd = source.evidence_line_end ?? 0
  if (!Number.isInteger(start) || start < 1 || start > totalLines) return null
  const end = Number.isInteger(rawEnd) && rawEnd >= start ? Math.min(rawEnd, totalLines) : start
  return { start, end, quote: (source.evidence_quote ?? '').trim() }
}

/** Whether an item has any evidence worth showing a button for. */
export function hasEvidence(source: EvidenceSource): boolean {
  return (source.evidence_line_start ?? 0) > 0 || Boolean((source.evidence_quote ?? '').trim())
}

export function evidenceCovers(ref: EvidenceRef | null, line: number): boolean {
  return ref !== null && line >= ref.start && line <= ref.end
}

// ---------------------------------------------------------------------------
// State machine, mirrored from internal/types/meeting.go
// ---------------------------------------------------------------------------

export function isEditableStatus(status: MeetingStatus): boolean {
  return status === 'draft' || status === 'generated' || status === 'failed'
}

export function isLockedStatus(status: MeetingStatus): boolean {
  return status === 'confirmed' || status === 'archived'
}

export function canGenerateStatus(status: MeetingStatus): boolean {
  return isEditableStatus(status)
}

export function canConfirmStatus(status: MeetingStatus): boolean {
  return status === 'generated'
}

export function canUnconfirmStatus(status: MeetingStatus): boolean {
  return status === 'confirmed' || status === 'archived'
}

/**
 * Mirrors MeetingGenerationStaleAfter / MeetingArchiveStaleAfter in
 * internal/types/meeting.go: the server accepts a new run once the previous one
 * has been silent this long (worker lost, Redis restarted, request dropped).
 */
export const GENERATION_STALE_AFTER_MS = 10 * 60 * 1000
export const ARCHIVE_STALE_AFTER_MS = 10 * 60 * 1000

function elapsedMs(since: string | undefined, nowMs: number): number | null {
  if (!since) return null
  const t = Date.parse(since)
  return Number.isNaN(t) ? null : nowMs - t
}

/** A generating meeting whose run has gone silent may be generated again. */
export function isGenerationStale(
  m: Pick<Meeting, 'status' | 'generation_started_at'>,
  nowMs: number = Date.now(),
): boolean {
  if (m.status !== 'generating') return false
  const elapsed = elapsedMs(m.generation_started_at, nowMs)
  // No start time recorded: the server treats that as stale too.
  return elapsed === null || elapsed > GENERATION_STALE_AFTER_MS
}

export function canGenerateMeeting(
  m: Pick<Meeting, 'status' | 'generation_started_at'>,
  nowMs: number = Date.now(),
): boolean {
  return canGenerateStatus(m.status) || isGenerationStale(m, nowMs)
}

/** An rchiving meeting that has not moved for a while may be archived again. */
export function isArchiveStale(
  m: Pick<Meeting, 'archive_status'> & Partial<Pick<Meeting, 'updated_at'>>,
  nowMs: number = Date.now(),
): boolean {
  if (m.archive_status !== 'archiving') return false
  const elapsed = elapsedMs(m.updated_at, nowMs)
  return elapsed !== null && elapsed > ARCHIVE_STALE_AFTER_MS
}

export function canArchiveMeeting(
  m: Pick<Meeting, 'status' | 'archive_status'> & Partial<Pick<Meeting, 'updated_at'>>,
  nowMs: number = Date.now(),
): boolean {
  if (m.status !== 'confirmed') return false
  if (m.archive_status !== 'archiving') return true
  return isArchiveStale({ archive_status: m.archive_status, updated_at: m.updated_at }, nowMs)
}

/** The page keeps refreshing while the server works on its own. */
export function needsPolling(m: Pick<Meeting, 'status' | 'archive_status'>): boolean {
  return m.status === 'generating' || m.archive_status === 'archiving'
}

/** Whether the meeting holds anything a regeneration would replace. */
export function hasGeneratedContent(m: Pick<Meeting, 'summary' | 'discussions' | 'conclusions' | 'action_items' | 'risks'>): boolean {
  return (
    m.summary.trim() !== '' ||
    m.discussions.length > 0 ||
    m.conclusions.length > 0 ||
    m.action_items.length > 0 ||
    m.risks.length > 0
  )
}

/** Why a generate request was refused, as far as the page needs to tell. */
export function generateConflictKind(err: unknown): 'manualEdits' | 'other' {
  const e = err as { status?: number; message?: string } | null
  if (e?.status === 409 && /manual edits|force_overwrite/i.test(e.message ?? '')) return 'manualEdits'
  return 'other'
}

// ---------------------------------------------------------------------------
// Counts shown on tabs and in the confirm dialog
// ---------------------------------------------------------------------------

export function unassignedActionCount(items: Pick<MeetingActionItem, 'assignee_status'>[]): number {
  return items.filter((a) => a.assignee_status !== 'assigned').length
}

export function undatedActionCount(items: Pick<MeetingActionItem, 'due_date_status'>[]): number {
  return items.filter((a) => a.due_date_status !== 'specified').length
}

export function openQuestionCount(risks: Pick<MeetingRisk, 'kind' | 'status'>[]): number {
  return risks.filter((r) => r.kind === 'open_question' && r.status === 'open').length
}

export const RISK_KINDS: readonly MeetingRiskKind[] = ['risk', 'dispute', 'open_question']

export function groupRisksByKind<T extends Pick<MeetingRisk, 'kind'>>(risks: T[]): Record<MeetingRiskKind, T[]> {
  const grouped: Record<MeetingRiskKind, T[]> = { risk: [], dispute: [], open_question: [] }
  for (const r of risks) (grouped[r.kind] ?? grouped.risk).push(r)
  return grouped
}

type Theme = 'default' | 'primary' | 'success' | 'warning' | 'danger'

export function levelTheme(level: MeetingLevel): Theme {
  return level === 'high' ? 'danger' : level === 'medium' ? 'warning' : 'default'
}

export function actionStatusTheme(status: MeetingActionStatus): Theme {
  switch (status) {
    case 'done':
      return 'success'
    case 'in_progress':
      return 'primary'
    default:
      return 'default'
  }
}

export function riskStatusTheme(status: MeetingRiskStatus): Theme {
  switch (status) {
    case 'open':
      return 'warning'
    case 'confirmed':
      return 'danger'
    case 'mitigated':
    case 'resolved':
      return 'success'
    default:
      return 'default'
  }
}

export const MEETING_LEVELS: readonly MeetingLevel[] = ['high', 'medium', 'low']
export const ACTION_STATUSES: readonly MeetingActionStatus[] = ['open', 'in_progress', 'done', 'cancelled']
export const RISK_STATUSES: readonly MeetingRiskStatus[] = ['open', 'confirmed', 'mitigated', 'resolved', 'dismissed']

// ---------------------------------------------------------------------------
// Action item form
// ---------------------------------------------------------------------------

export interface ActionItemForm {
  title: string
  detail: string
  assigneeName: string
  /** YYYY-MM-DD or '' */
  dueDate: string
  dueDateRaw: string
  priority: MeetingLevel
  status: MeetingActionStatus
  evidenceQuote: string
  /** Empty string means "no line". */
  evidenceStart: string
  evidenceEnd: string
}

export type ItemFormError =
  | 'titleRequired'
  | 'titleTooLong'
  | 'detailTooLong'
  | 'assigneeTooLong'
  | 'quoteTooLong'
  | 'descriptionTooLong'
  | 'textTooLong'
  | 'lineInvalid'
  | 'lineOrder'

export function emptyActionItemForm(): ActionItemForm {
  return {
    title: '',
    detail: '',
    assigneeName: '',
    dueDate: '',
    dueDateRaw: '',
    priority: 'medium',
    status: 'open',
    evidenceQuote: '',
    evidenceStart: '',
    evidenceEnd: '',
  }
}

const lineText = (n: number | undefined) => (n && n > 0 ? String(n) : '')

export function actionItemFormFrom(item: MeetingActionItem): ActionItemForm {
  return {
    title: item.title,
    detail: item.detail,
    assigneeName: item.assignee_status === 'assigned' ? item.assignee_name : '',
    dueDate: item.due_date ?? '',
    dueDateRaw: item.due_date_raw,
    priority: item.priority,
    status: item.status,
    evidenceQuote: item.evidence_quote,
    evidenceStart: lineText(item.evidence_line_start),
    evidenceEnd: lineText(item.evidence_line_end),
  }
}

/** Parses a line-number text box: '' is 0 (none), anything else must be a whole number >= 1. */
export function parseLineNumber(text: string): number | null {
  const t = text.trim()
  if (t === '') return 0
  if (!/^\d+$/.test(t)) return null
  const n = Number(t)
  return n >= 1 ? n : null
}

function lineErrors(startText: string, endText: string): ItemFormError[] {
  const start = parseLineNumber(startText)
  const end = parseLineNumber(endText)
  if (start === null || end === null) return ['lineInvalid']
  if (end !== 0 && start === 0) return ['lineInvalid']
  if (end !== 0 && end < start) return ['lineOrder']
  return []
}

export function validateActionItemForm(form: ActionItemForm): ItemFormError[] {
  const errors: ItemFormError[] = []
  const title = form.title.trim()
  if (!title) errors.push('titleRequired')
  else if (countChars(title) > MEETING_TEXT_LIMIT) errors.push('titleTooLong')
  if (countChars(form.detail) > MEETING_TEXT_LIMIT) errors.push('detailTooLong')
  if (countChars(form.assigneeName.trim()) > MEETING_NAME_LIMIT || countChars(form.dueDateRaw.trim()) > MEETING_NAME_LIMIT) {
    errors.push('assigneeTooLong')
  }
  if (countChars(form.evidenceQuote) > MEETING_TEXT_LIMIT) errors.push('quoteTooLong')
  errors.push(...lineErrors(form.evidenceStart, form.evidenceEnd))
  return errors
}

/**
 * The request body for a form. The assignee and due-date statuses follow what
 * the person typed: a name means "assigned", a date means "specified", and
 * leaving either empty is an explicit "unassigned" / "unspecified".
 */
export function actionItemInputFromForm(form: ActionItemForm, original?: MeetingActionItem): MeetingActionItemInput {
  const name = form.assigneeName.trim()
  const input: MeetingActionItemInput = {
    title: form.title.trim(),
    detail: form.detail.trim(),
    priority: form.priority,
    status: form.status,
    due_date_raw: form.dueDateRaw.trim(),
    evidence_quote: form.evidenceQuote.trim(),
    evidence_line_start: parseLineNumber(form.evidenceStart) ?? 0,
    evidence_line_end: parseLineNumber(form.evidenceEnd) ?? 0,
  }
  if (name) {
    input.assignee_name = name
    input.assignee_status = 'assigned'
    // A different name no longer refers to the linked account.
    if (original && original.assignee_name !== name) input.assignee_user_id = ''
  } else {
    input.assignee_name = ''
    input.assignee_user_id = ''
    input.assignee_status = 'unassigned'
  }
  if (form.dueDate) {
    input.due_date = form.dueDate
    input.due_date_status = 'specified'
  } else {
    input.due_date = ''
    input.due_date_status = 'unspecified'
  }
  return input
}

export function assigneeStatusLabelKey(status: MeetingAssigneeStatus): 'assigned' | 'unassigned' | 'ambiguous' {
  return status
}

// ---------------------------------------------------------------------------
// Risk form
// ---------------------------------------------------------------------------

export interface RiskForm {
  kind: MeetingRiskKind
  title: string
  description: string
  severity: MeetingLevel
  impact: string
  mitigation: string
  ownerName: string
  status: MeetingRiskStatus
  evidenceQuote: string
  evidenceStart: string
  evidenceEnd: string
}

export function emptyRiskForm(kind: MeetingRiskKind = 'risk'): RiskForm {
  return {
    kind,
    title: '',
    description: '',
    severity: 'medium',
    impact: '',
    mitigation: '',
    ownerName: '',
    status: 'open',
    evidenceQuote: '',
    evidenceStart: '',
    evidenceEnd: '',
  }
}

export function riskFormFrom(r: MeetingRisk): RiskForm {
  return {
    kind: r.kind,
    title: r.title,
    description: r.description,
    severity: r.severity,
    impact: r.impact,
    mitigation: r.mitigation,
    ownerName: r.owner_name,
    status: r.status,
    evidenceQuote: r.evidence_quote,
    evidenceStart: lineText(r.evidence_line_start),
    evidenceEnd: lineText(r.evidence_line_end),
  }
}

export function validateRiskForm(form: RiskForm): ItemFormError[] {
  const errors: ItemFormError[] = []
  const title = form.title.trim()
  if (!title) errors.push('titleRequired')
  else if (countChars(title) > MEETING_TITLE_LIMIT) errors.push('titleTooLong')
  if (
    countChars(form.description) > MEETING_TEXT_LIMIT ||
    countChars(form.impact) > MEETING_TEXT_LIMIT ||
    countChars(form.mitigation) > MEETING_TEXT_LIMIT
  ) {
    errors.push('descriptionTooLong')
  }
  if (countChars(form.ownerName.trim()) > MEETING_NAME_LIMIT) errors.push('assigneeTooLong')
  if (countChars(form.evidenceQuote) > MEETING_TEXT_LIMIT) errors.push('quoteTooLong')
  errors.push(...lineErrors(form.evidenceStart, form.evidenceEnd))
  return errors
}

export function riskInputFromForm(form: RiskForm): MeetingRiskInput {
  return {
    kind: form.kind,
    title: form.title.trim(),
    description: form.description.trim(),
    severity: form.severity,
    impact: form.impact.trim(),
    mitigation: form.mitigation.trim(),
    owner_name: form.ownerName.trim(),
    status: form.status,
    evidence_quote: form.evidenceQuote.trim(),
    evidence_line_start: parseLineNumber(form.evidenceStart) ?? 0,
    evidence_line_end: parseLineNumber(form.evidenceEnd) ?? 0,
  }
}

// ---------------------------------------------------------------------------
// Minutes (summary, discussions, conclusions) form
// ---------------------------------------------------------------------------

export interface DiscussionDraft {
  topic: string
  /** One discussion point per line. */
  pointsText: string
  source: MeetingDiscussion | null
}

export interface ConclusionDraft {
  id: string
  content: string
  hasConflict: boolean
  conflictNote: string
  source: MeetingConclusion | null
}

export interface MinutesForm {
  summary: string
  discussions: DiscussionDraft[]
  conclusions: ConclusionDraft[]
}

export type MinutesFormError = 'summaryTooLong' | 'topicRequired' | 'contentRequired' | 'textTooLong' | 'tooMany'

export function minutesFormFrom(m: Pick<Meeting, 'summary' | 'discussions' | 'conclusions'>): MinutesForm {
  return {
    summary: m.summary,
    discussions: m.discussions.map((d) => ({ topic: d.topic, pointsText: d.points.join('\n'), source: d })),
    conclusions: m.conclusions.map((c) => ({
      id: c.id,
      content: c.content,
      hasConflict: c.has_conflict,
      conflictNote: c.conflict_note,
      source: c,
    })),
  }
}

export function emptyDiscussionDraft(): DiscussionDraft {
  return { topic: '', pointsText: '', source: null }
}

export function emptyConclusionDraft(): ConclusionDraft {
  return { id: '', content: '', hasConflict: false, conflictNote: '', source: null }
}

function pointsOf(text: string): string[] {
  return text
    .split('\n')
    .map((p) => p.trim())
    .filter(Boolean)
}

export function validateMinutesForm(form: MinutesForm): MinutesFormError[] {
  const errors = new Set<MinutesFormError>()
  if (countChars(form.summary) > MEETING_TEXT_LIMIT) errors.add('summaryTooLong')
  if (form.discussions.length > MEETING_LIST_LIMIT || form.conclusions.length > MEETING_LIST_LIMIT) errors.add('tooMany')
  for (const d of form.discussions) {
    if (!d.topic.trim()) errors.add('topicRequired')
    if (countChars(d.topic) > MEETING_TEXT_LIMIT || countChars(d.pointsText) > MEETING_TEXT_LIMIT) errors.add('textTooLong')
  }
  for (const c of form.conclusions) {
    if (!c.content.trim()) errors.add('contentRequired')
    if (countChars(c.content) > MEETING_TEXT_LIMIT || countChars(c.conflictNote) > MEETING_TEXT_LIMIT) errors.add('textTooLong')
  }
  return [...errors]
}

/**
 * The update body for the minutes form. Evidence of an existing entry is kept
 * as it was; new entries carry none (0 = no line). A conflict note is dropped
 * when the conflict flag is off, matching how the server renders it.
 */
export function minutesInputFromForm(form: MinutesForm) {
  const discussions: MeetingDiscussion[] = form.discussions.map((d) => ({
    topic: d.topic.trim(),
    points: pointsOf(d.pointsText),
    evidence_quote: d.source?.evidence_quote ?? '',
    evidence_line_start: d.source?.evidence_line_start ?? 0,
    evidence_line_end: d.source?.evidence_line_end ?? 0,
  }))
  const conclusions: MeetingConclusion[] = form.conclusions.map((c) => ({
    id: c.id,
    content: c.content.trim(),
    has_conflict: c.hasConflict,
    conflict_note: c.hasConflict ? c.conflictNote.trim() : '',
    evidence_quote: c.source?.evidence_quote ?? '',
    evidence_line_start: c.source?.evidence_line_start ?? 0,
    evidence_line_end: c.source?.evidence_line_end ?? 0,
  }))
  return { summary: form.summary.trim(), discussions, conclusions }
}

export function minutesFormChanged(form: MinutesForm, m: Pick<Meeting, 'summary' | 'discussions' | 'conclusions'>): boolean {
  return JSON.stringify(minutesInputFromForm(form)) !== JSON.stringify(minutesInputFromForm(minutesFormFrom(m)))
}

// ---------------------------------------------------------------------------
// Archive target
// ---------------------------------------------------------------------------

export interface KnowledgeBaseLike {
  id: string
  name: string
  type?: string
  tenant_id?: number | string
  is_temporary?: boolean
  embedding_model_id?: string
  indexing_strategy?: { vector_enabled?: boolean }
}

/**
 * Knowledge bases a meeting can be archived into: document type, of the
 * caller's own workspace (the server refuses anything else), not temporary.
 * Shared bases from other workspaces are left out for that reason.
 */
export function archiveTargetKnowledgeBases<T extends KnowledgeBaseLike>(
  list: T[],
  tenantId: number | string | null | undefined,
): T[] {
  return list.filter((kb) => {
    if (!kb?.id) return false
    if (kb.is_temporary) return false
    if (kb.type && kb.type !== 'document') return false
    if (tenantId !== null && tenantId !== undefined && kb.tenant_id !== undefined) {
      return String(kb.tenant_id) === String(tenantId)
    }
    return true
  })
}

/**
 * Whether archived minutes could be indexed there. Vector indexing needs an
 * embedding model; a base with vector indexing switched off does not. The
 * server refuses the rest with a 400, so the picker greys them out first.
 */
export function knowledgeBaseCanIndex(kb: KnowledgeBaseLike): boolean {
  if ((kb.embedding_model_id ?? '').trim() !== '') return true
  return kb.indexing_strategy?.vector_enabled === false
}
/** Tag names typed by the user: trimmed, no blanks, no duplicates, capped. */
export function normalizeExtraTags(tags: string[], max = 20): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of tags) {
    const tag = raw.trim()
    if (!tag || seen.has(tag)) continue
    seen.add(tag)
    out.push(tag)
    if (out.length >= max) break
  }
  return out
}
