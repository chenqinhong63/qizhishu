// Runtime pieces of the meeting API that need no HTTP client. They live apart
// from meeting.ts so view helpers and their node:test suites can import them
// without loading axios or the browser-only request module.
import type { MeetingArchiveStatus, MeetingListQuery, MeetingStatus } from './meeting'

export const MEETING_STATUSES: readonly MeetingStatus[] = [
  'draft', 'generating', 'generated', 'failed', 'confirmed', 'archived',
]

export const MEETING_ARCHIVE_STATUSES: readonly MeetingArchiveStatus[] = [
  'not_archived', 'archiving', 'archived', 'failed',
]

/** Limits enforced by the server (internal/types/meeting.go). */
export const MEETING_LIMITS = {
  transcript: 100000,
  title: 255,
  dimension: 128,
  participants: 100,
  keyword: 100,
} as const

/** Drops empty filters so they never reach the query string. */
export function buildMeetingListParams(query: MeetingListQuery): Record<string, string | number> {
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
