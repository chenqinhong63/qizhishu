import { get, post, put, del } from '@/utils/request'

// Shapes mirror internal/types/follow_ups.go. Every endpoint is scoped to
// the caller's workspace by the server. These routes accept a signed-in
// session only (no API key).

export interface FollowUp {
  id: string
  customer_id: string
  author_id: string
  result: string
  next_follow_at: string | null
  note: string
  created_at: string
  updated_at: string
}

export interface FollowUpListItem {
  id: string
  customer_id: string
  author_id: string
  result: string
  next_follow_at: string | null
  note: string
  created_at: string
  updated_at: string
}

export interface FollowUpListQuery {
  page?: number
  page_size?: number
  author_id?: string
}

export interface CreateFollowUpInput {
  result?: string
  next_follow_at?: string | null
  note?: string
}

export interface UpdateFollowUpInput {
  result?: string
  next_follow_at?: string | null
  clear_next_follow_at?: boolean
  note?: string
}

/** Drops empty filters so they never reach the query string. */
export function buildFollowUpListParams(query: FollowUpListQuery): Record<string, string | number> {
  const params: Record<string, string | number> = {}
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null) continue
    if (typeof value === 'string') {
      const trimmed = value.trim()
      if (trimmed) params[key] = trimmed
    } else {
      params[key] = value
    }
  }
  return params
}

const enc = encodeURIComponent

function followUpBase(customerId: string) {
  return `/api/v1/customers/${enc(customerId)}/follow-ups`
}

export function listFollowUps(customerId: string, query: FollowUpListQuery = {}) {
  return get<{
    success: boolean
    data: FollowUpListItem[]
    total: number
    page: number
    page_size: number
  }>(followUpBase(customerId), { params: buildFollowUpListParams(query) })
}

export function createFollowUp(customerId: string, input: CreateFollowUpInput) {
  return post<{ success: boolean; data: FollowUp }>(followUpBase(customerId), input)
}

export function getFollowUp(customerId: string, id: string) {
  return get<{ success: boolean; data: FollowUp }>(`${followUpBase(customerId)}/${enc(id)}`)
}

export function updateFollowUp(customerId: string, id: string, input: UpdateFollowUpInput) {
  return put<{ success: boolean; data: FollowUp }>(`${followUpBase(customerId)}/${enc(id)}`, input)
}

export function deleteFollowUp(customerId: string, id: string) {
  return del<{ success: boolean }>(`${followUpBase(customerId)}/${enc(id)}`)
}
