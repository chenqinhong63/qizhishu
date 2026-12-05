import { get, put } from '@/utils/request'

export interface UsageModelRow {
  model: string
  kind: string
  calls: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  estimated_calls: number
  cost: number | null
}

export interface UsageDailyRow {
  date: string
  calls: number
  total_tokens: number
}

export interface UsagePrice {
  model: string
  input_per_million: number
  output_per_million: number
}

export interface UsageSnapshot {
  days: number
  questions: number
  calls: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  estimated_calls: number
  priced_cost: number | null
  unpriced_tokens: number
  answer_prompt_tokens: number
  answer_completion_tokens: number
  answer_total_tokens: number
  models: UsageModelRow[]
  daily: UsageDailyRow[]
  prices: UsagePrice[]
}

export function getUsage(days: 7 | 30 = 30) {
  return get<{ success: boolean; data: UsageSnapshot }>(`/api/v1/usage?days=${days}`)
}

export function saveUsagePrice(body: UsagePrice) {
  return put<{ success: boolean; data: UsagePrice }>('/api/v1/usage/prices', body)
}
