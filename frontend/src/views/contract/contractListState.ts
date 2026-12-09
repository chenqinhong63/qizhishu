import type { ContractListQuery, ContractStatus } from '@/api/contract'

/** Filters as the list page holds them; empty strings mean "no filter". */
export interface ContractFilters {
  keyword: string
  status: ContractStatus | ''
  /** [from, to] as YYYY-MM-DD on the expiry date, either may be empty. */
  endDateRange: [string, string]
  /** "asc" = nearest expiry first; "desc" = latest expiry first. */
  sortOrder: 'asc' | 'desc'
}

export function emptyContractFilters(): ContractFilters {
  return {
    keyword: '',
    status: '',
    endDateRange: ['', ''],
    sortOrder: 'asc',
  }
}

export function hasActiveContractFilters(filters: ContractFilters): boolean {
  return Boolean(
    filters.keyword.trim() ||
      filters.status ||
      filters.endDateRange[0] ||
      filters.endDateRange[1] ||
      filters.sortOrder !== 'asc',
  )
}

/** Maps the page's filters onto the list endpoint's query. */
export function contractFiltersToQuery(
  filters: ContractFilters,
  page: number,
  pageSize: number,
): ContractListQuery {
  return {
    page,
    page_size: pageSize,
    keyword: filters.keyword,
    status: filters.status,
    sort: 'end_date',
    order: filters.sortOrder,
    end_date_from: filters.endDateRange[0],
    end_date_to: filters.endDateRange[1],
  }
}

/**
 * The page to load after the list shrank, e.g. the last row of the last page
 * was deleted: never past the last page, never below the first.
 */
export function clampContractPage(page: number, total: number, pageSize: number): number {
  const pages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)))
  return Math.min(Math.max(1, page), pages)
}

type TagTheme = 'default' | 'primary' | 'success' | 'warning' | 'danger'

export function contractStatusTheme(status: ContractStatus): TagTheme {
  switch (status) {
    case 'active':
      return 'success'
    case 'expired':
      return 'danger'
    case 'renewed':
      return 'primary'
    case 'terminated':
      return 'default'
    default:
      return 'default'
  }
}

export function contractReminderTheme(stage: string | null | undefined): TagTheme {
  switch (stage) {
    case 'T-1':
      return 'danger'
    case 'T-7':
      return 'warning'
    case 'T-30':
      return 'primary'
    default:
      return 'default'
  }
}

/** "还有 30 天" / "今天到期" / "已过期 3 天" — computed from the server's days_until_expiry. */
export function daysUntilExpiryText(days: number | null | undefined): string {
  if (days === null || days === undefined) return '—'
  if (days < 0) return `已过期 ${-days} 天`
  if (days === 0) return '今天到期'
  return `还有 ${days} 天`
}

/** Local calendar date as YYYY-MM-DD (not UTC, so late evening still shows today). */
export function todayISODate(now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

export interface CreateContractFormValues {
  name: string
  counterparty: string
  customerId: string
  amount: string
  startDate: string
  endDate: string
  ownerId: string
  status: ContractStatus
  fileId: string
}

export type CreateContractFormErrorCode =
  | 'nameRequired'
  | 'counterpartyRequired'
  | 'endDateRequired'
  | 'endDateInvalid'
  | 'amountInvalid'

/** Characters as the server counts them (Unicode code points, not UTF-16 units). */
export function countChars(text: string): number {
  return Array.from(text).length
}

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/

/** Client-side mirror of the server's limits; the server stays the authority. */
export function validateCreateContractForm(values: CreateContractFormValues): CreateContractFormErrorCode[] {
  const errors: CreateContractFormErrorCode[] = []
  if (!values.name.trim()) errors.push('nameRequired')
  if (!values.counterparty.trim()) errors.push('counterpartyRequired')
  if (!values.endDate.trim()) errors.push('endDateRequired')
  else if (!DATE_RE.test(values.endDate.trim()) || Number.isNaN(Date.parse(values.endDate.trim()))) {
    errors.push('endDateInvalid')
  }
  if (values.amount.trim()) {
    const n = Number(values.amount.trim())
    if (!Number.isFinite(n) || n < 0) errors.push('amountInvalid')
  }
  return errors
}

/** The request body for a valid form; empty optional fields are left out. */
export function createContractInputFromForm(values: CreateContractFormValues) {
  const input: {
    name: string
    counterparty: string
    customer_id?: string
    amount?: number
    start_date?: string
    end_date: string
    owner_id?: string
    status?: ContractStatus
    file_id?: string
  } = {
    name: values.name.trim(),
    counterparty: values.counterparty.trim(),
    end_date: values.endDate.trim(),
  }
  if (values.customerId.trim()) input.customer_id = values.customerId.trim()
  if (values.amount.trim()) input.amount = Number(values.amount.trim())
  if (values.startDate.trim()) input.start_date = values.startDate.trim()
  if (values.ownerId.trim()) input.owner_id = values.ownerId.trim()
  if (values.status) input.status = values.status
  if (values.fileId.trim()) input.file_id = values.fileId.trim()
  return input
}
