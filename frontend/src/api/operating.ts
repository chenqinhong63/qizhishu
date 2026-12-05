import { get, post, put } from '@/utils/request'

export interface KnowledgeGap {
  question_key: string
  question: string
  count: number
  last_asked_at: string
  session_id: string
  message_id: string
  status: string
  contribution_id: string
  assignee: string
}

export interface DailyReportSettings {
  enabled: boolean
  channel_id: string
  recipient_user_id: string
  chat_id: string
  chat_type: 'direct' | 'group' | string
  last_sent_date: string
  last_error: string
}

export interface DailyReportPreview {
  date: string
  questions: number
  fallback_count: number
  top_questions: string[]
  overdue_actions: number
  failed_runs: number
  text: string
}

export interface MeetingActionBoardItem {
  id: string
  meeting_id: string
  meeting_title: string
  department_name: string
  title: string
  assignee_name: string
  assignee_user_id: string
  due_date: string | null
  status: string
  overdue: boolean
}

export function listGaps(status = 'open') {
  return get<{ success: boolean; data: KnowledgeGap[] }>(`/api/v1/gaps?status=${encodeURIComponent(status)}`)
}

export async function getPendingGapCount(): Promise<number> {
  const res: any = await get('/api/v1/gaps/pending-count')
  return Number(res?.data?.count ?? 0)
}

export function draftGap(key: string) {
  return post<{ success: boolean; data: KnowledgeGap }>(`/api/v1/gaps/${encodeURIComponent(key)}/draft`, {})
}

export function assignGap(key: string, assignee: string) {
  return post<{ success: boolean; data: KnowledgeGap }>(`/api/v1/gaps/${encodeURIComponent(key)}/assign`, { assignee })
}

export function ignoreGap(key: string) {
  return post<{ success: boolean; data: KnowledgeGap }>(`/api/v1/gaps/${encodeURIComponent(key)}/ignore`, {})
}

export function getDailyReport() {
  return get<{ success: boolean; data: DailyReportSettings }>('/api/v1/daily-report')
}

export function saveDailyReport(body: DailyReportSettings) {
  return put<{ success: boolean; data: DailyReportSettings }>('/api/v1/daily-report', body)
}

export function previewDailyReport() {
  return get<{ success: boolean; data: DailyReportPreview }>('/api/v1/daily-report/preview')
}

export function sendDailyReport() {
  return post<{ success: boolean; data: DailyReportPreview }>('/api/v1/daily-report/send', {})
}

export function listMeetingActionItems(params: Record<string, string | number | boolean>) {
  return get<{ success: boolean; data: MeetingActionBoardItem[]; total: number }>('/api/v1/meetings/action-items', { params })
}
