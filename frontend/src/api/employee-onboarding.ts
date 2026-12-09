import { del, get, post, put } from '@/utils/request'

// Shapes mirror internal/types/onboarding.go; the contract is
// migrations/versioned/000141_enterprise_mvp.up.sql (onboarding_tasks).
// Every endpoint is scoped to the caller's workspace by the server.
// These routes accept a signed-in session only (no API key).
// Frontend routes use employee-onboarding: /onboarding/workspace is
// already the new-user workspace onboarding page.

export interface OnboardingTask {
  id: string
  /** New employee's name. */
  employee_name: string
  /** YYYY-MM-DD, or null when not set. */
  join_date: string | null
  /** One checklist item, e.g. "提交身份证复印件". */
  item: string
  /** HR / admin responsible for the item. */
  owner_id: string
  done: boolean
  /** ISO timestamp, or null while undone. */
  done_at: string | null
  /** YYYY-MM-DD, or null when not set. */
  due_date: string | null
  created_at: string
  updated_at: string
}

export interface OnboardingTaskListQuery {
  page?: number
  page_size?: number
  keyword?: string
  employee_name?: string
  /** 'true' | 'false' | '' (no filter). */
  done?: string
  /** 'true' selects undone items whose due date has passed. */
  overdue?: string
  owner_id?: string
  join_date_from?: string
  join_date_to?: string
}

export interface CreateOnboardingTaskInput {
  employee_name: string
  join_date?: string
  item: string
  owner_id?: string
  due_date?: string
}

export interface CreateOnboardingChecklistInput {
  employee_name: string
  /** YYYY-MM-DD; the generic template's due dates are offsets from it. */
  join_date: string
  owner_id?: string
}

/** A field left out is kept; due_date "" clears the date. */
export interface UpdateOnboardingTaskInput {
  employee_name?: string
  join_date?: string
  item?: string
  owner_id?: string
  due_date?: string
}

const base = '/api/v1/employee-onboarding'
const enc = encodeURIComponent

export function listEmployeeOnboardingTasks(query: OnboardingTaskListQuery = {}) {
  return get<{
    success: boolean
    data: OnboardingTask[]
    total: number
    page: number
    page_size: number
  }>(base, { params: query })
}

export function listMyEmployeeOnboardingTasks(query: OnboardingTaskListQuery = {}) {
  return get<{
    success: boolean
    data: OnboardingTask[]
    total: number
    page: number
    page_size: number
  }>(`${base}/mine`, { params: query })
}

export function getEmployeeOnboardingTask(id: string) {
  return get<{ success: boolean; data: OnboardingTask }>(`${base}/${enc(id)}`)
}

export function createEmployeeOnboardingTask(input: CreateOnboardingTaskInput) {
  return post<{ success: boolean; data: OnboardingTask }>(base, input)
}

export function createEmployeeOnboardingChecklist(input: CreateOnboardingChecklistInput) {
  return post<{ success: boolean; data: OnboardingTask[] }>(`${base}/checklist`, input)
}

export function updateEmployeeOnboardingTask(id: string, input: UpdateOnboardingTaskInput) {
  return put<{ success: boolean; data: OnboardingTask }>(`${base}/${enc(id)}`, input)
}

export function setEmployeeOnboardingTaskDone(id: string, done: boolean) {
  return post<{ success: boolean; data: OnboardingTask }>(`${base}/${enc(id)}/done`, { done })
}

export function deleteEmployeeOnboardingTask(id: string) {
  return del<{ success: boolean }>(`${base}/${enc(id)}`)
}
