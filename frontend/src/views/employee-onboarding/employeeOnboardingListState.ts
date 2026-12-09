import type { OnboardingTask, OnboardingTaskListQuery } from '@/api/employee-onboarding'

/** Filters as the list page holds them; empty strings mean "no filter". */
export interface EmployeeOnboardingFilters {
  keyword: string
  employeeName: string
  /** 'done' | 'undone' | '' (all). */
  done: 'done' | 'undone' | ''
  /** Only undone items whose due date has passed. */
  overdueOnly: boolean
  /** [from, to] as YYYY-MM-DD, either may be empty. */
  joinDateRange: [string, string]
}

export function emptyEmployeeOnboardingFilters(): EmployeeOnboardingFilters {
  return {
    keyword: '',
    employeeName: '',
    done: '',
    overdueOnly: false,
    joinDateRange: ['', ''],
  }
}

export function hasActiveEmployeeOnboardingFilters(filters: EmployeeOnboardingFilters): boolean {
  return Boolean(
    filters.keyword.trim() ||
      filters.employeeName.trim() ||
      filters.done ||
      filters.overdueOnly ||
      filters.joinDateRange[0] ||
      filters.joinDateRange[1],
  )
}

/** Maps the page's filters onto the list endpoint's query. */
export function employeeOnboardingFiltersToQuery(
  filters: EmployeeOnboardingFilters,
  page: number,
  pageSize: number,
): OnboardingTaskListQuery {
  return {
    page,
    page_size: pageSize,
    keyword: filters.keyword,
    employee_name: filters.employeeName,
    done: filters.done === 'done' ? 'true' : filters.done === 'undone' ? 'false' : '',
    overdue: filters.overdueOnly ? 'true' : '',
    join_date_from: filters.joinDateRange[0],
    join_date_to: filters.joinDateRange[1],
  }
}

/**
 * The page to load after the list shrank, e.g. the last row of the last page
 * was deleted: never past the last page, never below the first.
 */
export function clampEmployeeOnboardingPage(page: number, total: number, pageSize: number): number {
  const pages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)))
  return Math.min(Math.max(1, page), pages)
}

type TagTheme = 'default' | 'primary' | 'success' | 'warning' | 'danger'

export function onboardingDoneTheme(done: boolean): TagTheme {
  return done ? 'success' : 'default'
}

/** Local calendar date as YYYY-MM-DD (not UTC, so late evening still shows today). */
export function todayISODate(now: Date = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

/** Undone and its due date has passed; a due date of today is not overdue. */
export function isOnboardingOverdue(task: Pick<OnboardingTask, 'done' | 'due_date'>, today: string = todayISODate()): boolean {
  if (task.done || !task.due_date) return false
  return task.due_date < today
}

/** Undone and the employee joins within 3 days (today included): the
 * "materials missing 3 days before joining" reminder window. */
export function needsMaterialReminder(
  task: Pick<OnboardingTask, 'done' | 'join_date'>,
  today: string = todayISODate(),
): boolean {
  if (task.done || !task.join_date) return false
  if (task.join_date < today) return false
  const join = new Date(`${task.join_date}T00:00:00`)
  const now = new Date(`${today}T00:00:00`)
  return join.getTime() - now.getTime() <= 3 * 24 * 60 * 60 * 1000
}

/** The row's warning state for the list: overdue beats due-soon. */
export function onboardingRowTheme(
  task: Pick<OnboardingTask, 'done' | 'due_date' | 'join_date'>,
  today: string = todayISODate(),
): TagTheme {
  if (isOnboardingOverdue(task, today)) return 'danger'
  if (needsMaterialReminder(task, today)) return 'warning'
  return task.done ? 'success' : 'default'
}

/** Client-side mirror of the server's create validation (server stays the
 * authority): employee name and at least one item are required. */
export function validateCreateOnboardingChecklistForm(form: {
  employeeName: string
  joinDate: string
}): string[] {
  const errors: string[] = []
  if (!form.employeeName.trim()) errors.push('employeeNameRequired')
  if (!form.joinDate.trim()) errors.push('joinDateRequired')
  return errors
}

export function validateCreateOnboardingTaskForm(form: {
  employeeName: string
  item: string
}): string[] {
  const errors: string[] = []
  if (!form.employeeName.trim()) errors.push('employeeNameRequired')
  if (!form.item.trim()) errors.push('itemRequired')
  return errors
}
