import { get } from '@/utils/request'

export interface OverviewDailyCount {
  date: string
  questions: number
}

export interface OverviewSourceShare {
  source: string
  sessions: number
}

export interface OverviewSnapshot {
  days: number
  knowledge_bases: number
  documents: number
  chunks: number
  questions: number
  sessions: number
  active_users: number
  fallback_answers: number
  fallback_rate: number | null
  cited_answers: number
  cited_rate: number | null
  overdue_actions: number
  daily_questions: OverviewDailyCount[]
  source_shares: OverviewSourceShare[]
  fallback_note: string
}

export interface ChannelOperatingStats {
  channel_id: string
  ever_used: boolean
  sessions_7d: number | null
  active_users_7d: number | null
  fallback_rate: number | null
  last_active_at: string | null
  health: 'normal' | 'idle' | 'disabled' | string
}

export function getOverview(days: 7 | 30 = 30) {
  return get<{ success: boolean; data: OverviewSnapshot }>(`/api/v1/overview?days=${days}`)
}

export function listIMChannelStats() {
  return get<{ success: boolean; data: ChannelOperatingStats[] }>('/api/v1/im-channels/stats')
}
