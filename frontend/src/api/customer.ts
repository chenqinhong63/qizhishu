import { get, post, put, del } from '@/utils/request'

// Shapes mirror internal/types/customers.go. Every endpoint is scoped to
// the caller's workspace by the server. These routes accept a signed-in
// session only (no API key).

export type CustomerStage = 'lead' | 'following_up' | 'quoted' | 'won' | 'lost'
export type CustomerValueLevel = 'high' | 'medium' | 'low'

export const CUSTOMER_STAGES: readonly CustomerStage[] = [
  'lead', 'following_up', 'quoted', 'won', 'lost',
]

export const CUSTOMER_VALUE_LEVELS: readonly CustomerValueLevel[] = [
  'high', 'medium', 'low',
]

/** Limits enforced by the server (internal/types/customers.go). */
export const CUSTOMER_LIMITS = {
  name: 255,
  field: 128,
  keyword: 200,
} as const

export interface Customer {
  id: string
  name: string
  contact_name: string
  contact_way: string
  owner_id: string
  stage: CustomerStage
  value_level: CustomerValueLevel
  amount: number | null
  last_followed_at: string | null
  next_follow_at: string | null
  created_at: string
  updated_at: string
}

export interface CustomerListItem {
  id: string
  name: string
  contact_name: string
  contact_way: string
  owner_id: string
  stage: CustomerStage
  value_level: CustomerValueLevel
  amount: number | null
  last_followed_at: string | null
  next_follow_at: string | null
  created_at: string
  updated_at: string
}

export interface CustomerListQuery {
  page?: number
  page_size?: number
  keyword?: string
  stage?: CustomerStage | ''
  value_level?: CustomerValueLevel | ''
  owner_id?: string
}

export interface CreateCustomerInput {
  name: string
  contact_name?: string
  contact_way?: string
  owner_id?: string
  stage?: CustomerStage
  value_level?: CustomerValueLevel
  amount?: number | null
}

export interface UpdateCustomerInput {
  name?: string
  contact_name?: string
  contact_way?: string
  owner_id?: string
  stage?: CustomerStage
  value_level?: CustomerValueLevel
  amount?: number | null
}

/** Drops empty filters so they never reach the query string. */
export function buildCustomerListParams(query: CustomerListQuery): Record<string, string | number> {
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

const base = '/api/v1/customers'
const enc = encodeURIComponent

export function listCustomers(query: CustomerListQuery = {}) {
  return get<{
    success: boolean
    data: CustomerListItem[]
    total: number
    page: number
    page_size: number
  }>(base, { params: buildCustomerListParams(query) })
}

export function createCustomer(input: CreateCustomerInput) {
  return post<{ success: boolean; data: Customer }>(base, input)
}

export function getCustomer(id: string) {
  return get<{ success: boolean; data: Customer }>(`${base}/${enc(id)}`)
}

export function updateCustomer(id: string, input: UpdateCustomerInput) {
  return put<{ success: boolean; data: Customer }>(`${base}/${enc(id)}`, input)
}

export function deleteCustomer(id: string) {
  return del<{ success: boolean }>(`${base}/${enc(id)}`)
}
