import { get, post, put, del } from '@/utils/request'

// Shapes mirror internal/types/contracts.go; the contract is the
// enterprise MVP ledger (TASK-B3). Every endpoint is scoped to the
// caller's workspace by the server. These routes accept a signed-in
// session only (no API key).

export type ContractStatus = 'active' | 'expired' | 'renewed' | 'terminated'

export const CONTRACT_STATUSES: ContractStatus[] = ['active', 'expired', 'renewed', 'terminated']

export interface Contract {
  id: string
  name: string
  counterparty: string
  /** Customer id (logical reference), or null when not linked. */
  customer_id: string | null
  /** Amount in the contract currency, or null when not set. Display only. */
  amount: number | null
  /** YYYY-MM-DD, or null when not set. */
  start_date: string | null
  /** YYYY-MM-DD. */
  end_date: string
  owner_id: string
  status: ContractStatus
  /** Linked knowledge document id, or null when not linked. */
  file_id: string | null
  created_at: string
  updated_at: string
  /** Whole calendar days from today to end_date; negative once expired. */
  days_until_expiry?: number | null
  /** "T-30" | "T-7" | "T-1" only on the exact reminder day. */
  reminder_stage?: string | null
}

export interface ContractListQuery {
  page?: number
  page_size?: number
  keyword?: string
  status?: ContractStatus | ''
  /** "end_date" (default) or "created_at". */
  sort?: string
  /** "asc" (default) or "desc". */
  order?: string
  end_date_from?: string
  end_date_to?: string
}

export interface CreateContractInput {
  name: string
  counterparty: string
  customer_id?: string
  amount?: number
  start_date?: string
  end_date: string
  owner_id?: string
  status?: ContractStatus
  file_id?: string
}

export type UpdateContractInput = Partial<CreateContractInput>

const base = '/api/v1/contracts'
const enc = encodeURIComponent

function cleanParams(query: ContractListQuery = {}) {
  const params: Record<string, string | number> = {}
  if (query.page) params.page = query.page
  if (query.page_size) params.page_size = query.page_size
  if (query.keyword?.trim()) params.keyword = query.keyword.trim()
  if (query.status) params.status = query.status
  if (query.sort) params.sort = query.sort
  if (query.order) params.order = query.order
  if (query.end_date_from) params.end_date_from = query.end_date_from
  if (query.end_date_to) params.end_date_to = query.end_date_to
  return params
}

export function listContracts(query: ContractListQuery = {}) {
  return get<{
    success: boolean
    data: Contract[]
    total: number
    page: number
    page_size: number
  }>(base, { params: cleanParams(query) })
}

export function createContract(input: CreateContractInput) {
  return post<{ success: boolean; data: Contract }>(base, input)
}

export function getContract(id: string) {
  return get<{ success: boolean; data: Contract }>(`${base}/${enc(id)}`)
}

export function updateContract(id: string, input: UpdateContractInput) {
  return put<{ success: boolean; data: Contract }>(`${base}/${enc(id)}`, input)
}

export function deleteContract(id: string) {
  return del<{ success: boolean }>(`${base}/${enc(id)}`)
}
