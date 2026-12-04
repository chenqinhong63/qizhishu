import type {
  MeetingArchiveStatus,
  MeetingListItem,
  MeetingListQuery,
  MeetingStatus,
} from '@/api/meeting'
// Relative on purpose: the node:test suite resolves value imports without the
// "@/" alias, and meetingShared.ts is the part of the API that needs no HTTP client.
import { MEETING_LIMITS } from '../../api/meetingShared.ts'

/** Filters as the list page holds them; empty strings mean "no filter". */
export interface MeetingFilters {
  keyword: string
  status: MeetingStatus | ''
  archiveStatus: MeetingArchiveStatus | ''
  project: string
  customer: string
  department: string
  /** [from, to] as YYYY-MM-DD, either may be empty. */
  dateRange: [string, string]
}

export function emptyMeetingFilters(): MeetingFilters {
  return {
    keyword: '',
    status: '',
    archiveStatus: '',
    project: '',
    customer: '',
    department: '',
    dateRange: ['', ''],
  }
}

export function hasActiveMeetingFilters(filters: MeetingFilters): boolean {
  return Boolean(
    filters.keyword.trim() ||
      filters.status ||
      filters.archiveStatus ||
      filters.project.trim() ||
      filters.customer.trim() ||
      filters.department.trim() ||
      filters.dateRange[0] ||
      filters.dateRange[1],
  )
}

/** Maps the page's filters onto the list endpoint's query. */
export function meetingFiltersToQuery(
  filters: MeetingFilters,
  page: number,
  pageSize: number,
): MeetingListQuery {
  return {
    page,
    page_size: pageSize,
    keyword: filters.keyword,
    status: filters.status,
    archive_status: filters.archiveStatus,
    project_name: filters.project,
    customer_name: filters.customer,
    department_name: filters.department,
    date_from: filters.dateRange[0],
    date_to: filters.dateRange[1],
  }
}

/**
 * The page to load after the list shrank, e.g. the last row of the last page
 * was deleted: never past the last page, never below the first.
 */
export function clampMeetingPage(page: number, total: number, pageSize: number): number {
  const pages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)))
  return Math.min(Math.max(1, page), pages)
}

type TagTheme = 'default' | 'primary' | 'success' | 'warning' | 'danger'

export function meetingStatusTheme(status: MeetingStatus): TagTheme {
  switch (status) {
    case 'generating':
      return 'primary'
    case 'generated':
      return 'warning'
    case 'confirmed':
    case 'archived':
      return 'success'
    case 'failed':
      return 'danger'
    default:
      return 'default'
  }
}

export function meetingArchiveTheme(status: MeetingArchiveStatus): TagTheme {
  switch (status) {
    case 'archiving':
      return 'primary'
    case 'archived':
      return 'success'
    case 'failed':
      return 'danger'
    default:
      return 'default'
  }
}

/** "Project / Customer / Department" with the empty parts left out. */
export function meetingDimensions(item: Pick<MeetingListItem, 'project_name' | 'customer_name' | 'department_name'>): string[] {
  return [item.project_name, item.customer_name, item.department_name]
    .map((part) => (part ?? '').trim())
    .filter(Boolean)
}

/** Local calendar date as YYYY-MM-DD (not UTC, so late evening still shows today). */
export function todayISODate(now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

export interface CreateMeetingFormValues {
  title: string
  meetingDate: string
  project: string
  customer: string
  department: string
  participants: string[]
  transcript: string
}

export type CreateMeetingFormErrorCode =
  | 'titleRequired'
  | 'titleTooLong'
  | 'projectTooLong'
  | 'customerTooLong'
  | 'departmentTooLong'
  | 'transcriptTooLong'

/** Characters as the server counts them (Unicode code points, not UTF-16 units). */
export function countChars(text: string): number {
  return Array.from(text).length
}

/** Client-side mirror of the server's limits; the server stays the authority. */
export function validateCreateMeetingForm(values: CreateMeetingFormValues): CreateMeetingFormErrorCode[] {
  const errors: CreateMeetingFormErrorCode[] = []
  const title = values.title.trim()
  if (!title) errors.push('titleRequired')
  else if (countChars(title) > MEETING_LIMITS.title) errors.push('titleTooLong')
  if (countChars(values.project.trim()) > MEETING_LIMITS.dimension) errors.push('projectTooLong')
  if (countChars(values.customer.trim()) > MEETING_LIMITS.dimension) errors.push('customerTooLong')
  if (countChars(values.department.trim()) > MEETING_LIMITS.dimension) errors.push('departmentTooLong')
  if (countChars(values.transcript) > MEETING_LIMITS.transcript) errors.push('transcriptTooLong')
  return errors
}

/** The request body for a valid form; empty optional fields are left out. */
export function createMeetingInputFromForm(values: CreateMeetingFormValues) {
  const input: {
    title: string
    meeting_date?: string
    project_name?: string
    customer_name?: string
    department_name?: string
    participants?: string[]
    raw_transcript?: string
  } = { title: values.title.trim() }
  if (values.meetingDate) input.meeting_date = values.meetingDate
  if (values.project.trim()) input.project_name = values.project.trim()
  if (values.customer.trim()) input.customer_name = values.customer.trim()
  if (values.department.trim()) input.department_name = values.department.trim()
  const participants = values.participants.map((p) => p.trim()).filter(Boolean)
  if (participants.length) input.participants = participants
  if (values.transcript.trim()) input.raw_transcript = values.transcript
  return input
}

/** Only plain text can be imported into the transcript. */
export function isImportableTextFile(name: string): boolean {
  return /\.(txt|md|markdown)$/i.test(name.trim())
}
