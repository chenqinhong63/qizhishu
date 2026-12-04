import { get, post, put, del } from '@/utils/request'
import { buildMeetingListParams } from './meetingShared'

// Shapes mirror internal/types/meeting.go; the contract is
// docs/customization/specs/meeting-mvp-api.md. Every endpoint is scoped to the
// caller's workspace by the server. These routes accept a signed-in session
// only (no API key).

export type MeetingStatus = 'draft' | 'generating' | 'generated' | 'failed' | 'confirmed' | 'archived'
export type MeetingArchiveStatus = 'not_archived' | 'archiving' | 'archived' | 'failed'
export type MeetingAssigneeStatus = 'assigned' | 'unassigned' | 'ambiguous'
export type MeetingDueDateStatus = 'specified' | 'unspecified' | 'ambiguous'
export type MeetingLevel = 'high' | 'medium' | 'low'
export type MeetingActionStatus = 'open' | 'in_progress' | 'done' | 'cancelled'
export type MeetingRiskKind = 'risk' | 'dispute' | 'open_question'
export type MeetingRiskStatus = 'open' | 'confirmed' | 'mitigated' | 'resolved' | 'dismissed'
export type MeetingItemSource = 'ai' | 'manual'

export {
  MEETING_ARCHIVE_STATUSES,
  MEETING_LIMITS,
  MEETING_STATUSES,
  buildMeetingListParams,
} from './meetingShared'

/** Where a statement came from in the transcript. Lines are 1-based; 0 means none. */
export interface MeetingEvidence {
  evidence_quote: string
  evidence_line_start: number
  evidence_line_end: number
}

export interface MeetingDiscussion extends MeetingEvidence {
  topic: string
  points: string[]
}

export interface MeetingConclusion extends MeetingEvidence {
  id: string
  content: string
  has_conflict: boolean
  conflict_note: string
}

export interface MeetingActionItem extends MeetingEvidence {
  id: string
  meeting_id: string
  sort_order: number
  title: string
  detail: string
  assignee_user_id: string
  assignee_name: string
  assignee_status: MeetingAssigneeStatus
  /** YYYY-MM-DD, or null when unknown. */
  due_date: string | null
  due_date_raw: string
  due_date_status: MeetingDueDateStatus
  priority: MeetingLevel
  status: MeetingActionStatus
  source: MeetingItemSource
  is_edited: boolean
  created_at: string
  updated_at: string
}

export interface MeetingRisk extends MeetingEvidence {
  id: string
  meeting_id: string
  sort_order: number
  kind: MeetingRiskKind
  title: string
  description: string
  severity: MeetingLevel
  impact: string
  mitigation: string
  owner_name: string
  status: MeetingRiskStatus
  source: MeetingItemSource
  is_edited: boolean
  created_at: string
  updated_at: string
}

/** The detail record; the list returns MeetingListItem instead. */
export interface Meeting {
  id: string
  title: string
  /** YYYY-MM-DD */
  meeting_date: string | null
  project_name: string
  customer_name: string
  department_name: string
  participants: string[]
  raw_transcript: string
  transcript_hash: string
  transcript_length: number
  summary: string
  discussions: MeetingDiscussion[]
  conclusions: MeetingConclusion[]
  status: MeetingStatus
  generation_version: number
  model_id: string
  last_task_id: string
  generation_started_at?: string
  generated_at?: string
  generation_error: string
  archive_status: MeetingArchiveStatus
  archived_kb_id: string
  archived_knowledge_id: string
  archive_error: string
  archived_at?: string
  created_by: string
  updated_by: string
  confirmed_by: string
  confirmed_at?: string
  created_at: string
  updated_at: string
  action_items: MeetingActionItem[]
  risks: MeetingRisk[]
}

export interface MeetingListItem {
  id: string
  title: string
  meeting_date: string | null
  project_name: string
  customer_name: string
  department_name: string
  status: MeetingStatus
  archive_status: MeetingArchiveStatus
  archived_kb_id: string
  archived_knowledge_id: string
  action_item_count: number
  unassigned_action_count: number
  risk_count: number
  created_by: string
  created_at: string
  updated_at: string
}

export interface MeetingListQuery {
  page?: number
  page_size?: number
  keyword?: string
  status?: MeetingStatus | ''
  archive_status?: MeetingArchiveStatus | ''
  project_name?: string
  customer_name?: string
  department_name?: string
  /** YYYY-MM-DD, inclusive. */
  date_from?: string
  date_to?: string
}

export interface CreateMeetingInput {
  title: string
  meeting_date?: string
  project_name?: string
  customer_name?: string
  department_name?: string
  participants?: string[]
  raw_transcript?: string
}

/** A field left out is kept; for the arrays, [] clears them. */
export interface UpdateMeetingInput {
  title?: string
  meeting_date?: string
  project_name?: string
  customer_name?: string
  department_name?: string
  participants?: string[]
  raw_transcript?: string
  summary?: string
  discussions?: MeetingDiscussion[]
  conclusions?: MeetingConclusion[]
}

/** Create and update share it; on update a field left out is kept. due_date "" clears the date. */
export interface MeetingActionItemInput {
  title?: string
  detail?: string
  assignee_user_id?: string
  assignee_name?: string
  assignee_status?: MeetingAssigneeStatus
  due_date?: string
  due_date_raw?: string
  due_date_status?: MeetingDueDateStatus
  priority?: MeetingLevel
  status?: MeetingActionStatus
  evidence_quote?: string
  evidence_line_start?: number
  evidence_line_end?: number
}

export interface MeetingRiskInput {
  kind?: MeetingRiskKind
  title?: string
  description?: string
  severity?: MeetingLevel
  impact?: string
  mitigation?: string
  owner_name?: string
  status?: MeetingRiskStatus
  evidence_quote?: string
  evidence_line_start?: number
  evidence_line_end?: number
}

export interface GenerateMeetingInput {
  /** Empty uses the workspace default chat model. */
  model_id?: string
  /** Allow regenerating over human edits (it replaces every action item and risk). */
  force_overwrite?: boolean
}

export interface GenerateMeetingResult {
  meeting_id: string
  status: MeetingStatus
  generation_version: number
  model_id: string
  task_id: string
}

export interface ConfirmMeetingResult {
  meeting: Meeting
  warnings: { unassigned_action_count: number; open_question_count: number }
}

export interface ArchiveMeetingInput {
  knowledge_base_id: string
  folder_path?: string
  extra_tag_names?: string[]
}

export interface ArchiveMeetingResult {
  meeting_id: string
  status: MeetingStatus
  archive_status: MeetingArchiveStatus
  archived_kb_id: string
  archived_knowledge_id: string
  archived_at: string
  tags_attached: string[]
}

const base = '/api/v1/meetings'
const enc = encodeURIComponent

export function listMeetings(query: MeetingListQuery = {}) {
  return get<{
    success: boolean
    data: MeetingListItem[]
    total: number
    page: number
    page_size: number
  }>(base, { params: buildMeetingListParams(query) })
}

export function createMeeting(input: CreateMeetingInput) {
  return post<{ success: boolean; data: Meeting }>(base, input)
}

export function getMeeting(id: string) {
  return get<{ success: boolean; data: Meeting }>(`${base}/${enc(id)}`)
}

export function updateMeeting(id: string, input: UpdateMeetingInput) {
  return put<{ success: boolean; data: Meeting }>(`${base}/${enc(id)}`, input)
}

export function deleteMeeting(id: string) {
  return del<{ success: boolean }>(`${base}/${enc(id)}`)
}

/** Answers 202: extraction runs in the background, poll getMeeting until status leaves "generating". */
export function generateMeeting(id: string, input: GenerateMeetingInput = {}) {
  return post<{ success: boolean; data: GenerateMeetingResult }>(`${base}/${enc(id)}/generate`, input)
}

export function createMeetingActionItem(id: string, input: MeetingActionItemInput) {
  return post<{ success: boolean; data: MeetingActionItem }>(`${base}/${enc(id)}/action-items`, input)
}

export function updateMeetingActionItem(id: string, itemId: string, input: MeetingActionItemInput) {
  return put<{ success: boolean; data: MeetingActionItem }>(
    `${base}/${enc(id)}/action-items/${enc(itemId)}`,
    input,
  )
}

export function deleteMeetingActionItem(id: string, itemId: string) {
  return del<{ success: boolean }>(`${base}/${enc(id)}/action-items/${enc(itemId)}`)
}

export function createMeetingRisk(id: string, input: MeetingRiskInput) {
  return post<{ success: boolean; data: MeetingRisk }>(`${base}/${enc(id)}/risks`, input)
}

export function updateMeetingRisk(id: string, riskId: string, input: MeetingRiskInput) {
  return put<{ success: boolean; data: MeetingRisk }>(`${base}/${enc(id)}/risks/${enc(riskId)}`, input)
}

export function deleteMeetingRisk(id: string, riskId: string) {
  return del<{ success: boolean }>(`${base}/${enc(id)}/risks/${enc(riskId)}`)
}

export function confirmMeeting(id: string, confirmNote = '') {
  return post<{ success: boolean; data: ConfirmMeetingResult }>(
    `${base}/${enc(id)}/confirm`,
    confirmNote ? { confirm_note: confirmNote } : {},
  )
}

export function unconfirmMeeting(id: string) {
  return post<{ success: boolean; data: Meeting }>(`${base}/${enc(id)}/unconfirm`, {})
}

export function archiveMeeting(id: string, input: ArchiveMeetingInput) {
  return post<{ success: boolean; data: ArchiveMeetingResult }>(`${base}/${enc(id)}/archive`, input)
}
