import type { CustomerListQuery, CustomerStage, CustomerValueLevel } from '@/api/customer'
import { CUSTOMER_LIMITS } from '@/api/customer'

/** Filters as the list page holds them; empty strings mean "no filter". */
export interface CustomerFilters {
  keyword: string
  stage: CustomerStage | ''
  valueLevel: CustomerValueLevel | ''
}

export function emptyCustomerFilters(): CustomerFilters {
  return { keyword: '', stage: '', valueLevel: '' }
}

export function hasActiveCustomerFilters(filters: CustomerFilters): boolean {
  return Boolean(filters.keyword.trim() || filters.stage || filters.valueLevel)
}

/** Maps the page's filters onto the list endpoint's query. */
export function customerFiltersToQuery(
  filters: CustomerFilters,
  page: number,
  pageSize: number,
): CustomerListQuery {
  return {
    page,
    page_size: pageSize,
    keyword: filters.keyword,
    stage: filters.stage,
    value_level: filters.valueLevel,
  }
}

/** The page may have emptied (e.g. the last row was deleted): step back. */
export function clampCustomerPage(page: number, total: number, pageSize: number): number {
  const size = pageSize > 0 ? pageSize : 10
  const last = Math.max(1, Math.ceil(total / size))
  return Math.min(Math.max(1, page), last)
}

/** Tag theme per pipeline stage. */
export function customerStageTheme(stage: CustomerStage): string {
  switch (stage) {
    case 'won':
      return 'success'
    case 'lost':
      return 'danger'
    case 'quoted':
      return 'warning'
    case 'following_up':
      return 'primary'
    default:
      return 'default'
  }
}

/** Tag theme per value level. */
export function customerValueTheme(value: CustomerValueLevel): string {
  switch (value) {
    case 'high':
      return 'danger'
    case 'medium':
      return 'warning'
    default:
      return 'default'
  }
}

export type CreateCustomerError =
  | 'nameRequired'
  | 'nameTooLong'
  | 'fieldTooLong'
  | 'amountNegative'

export interface CreateCustomerForm {
  name: string
  contactName: string
  contactWay: string
  stage: CustomerStage | ''
  valueLevel: CustomerValueLevel | ''
  amount: string
}

/** Client-side mirror of the server validation (internal/types/customers.go);
 * the server stays the authority. At most three inputs are required to
 * create a customer: name is the only mandatory one.
 */
export function validateCreateCustomerForm(form: CreateCustomerForm): CreateCustomerError[] {
  const errors: CreateCustomerError[] = []
  const name = form.name.trim()
  if (!name) errors.push('nameRequired')
  else if (name.length > CUSTOMER_LIMITS.name) errors.push('nameTooLong')
  if (
    form.contactName.trim().length > CUSTOMER_LIMITS.field ||
    form.contactWay.trim().length > CUSTOMER_LIMITS.field
  ) {
    errors.push('fieldTooLong')
  }
  if (form.amount.trim() !== '' && Number(form.amount) < 0) errors.push('amountNegative')
  return errors
}
