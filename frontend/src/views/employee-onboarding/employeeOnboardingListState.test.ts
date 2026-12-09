import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  clampEmployeeOnboardingPage,
  emptyEmployeeOnboardingFilters,
  employeeOnboardingFiltersToQuery,
  hasActiveEmployeeOnboardingFilters,
  isOnboardingOverdue,
  needsMaterialReminder,
  onboardingRowTheme,
  validateCreateOnboardingChecklistForm,
  validateCreateOnboardingTaskForm,
} from './employeeOnboardingListState.ts'

test('empty filters are inactive and any single filter activates them', () => {
  assert.equal(hasActiveEmployeeOnboardingFilters(emptyEmployeeOnboardingFilters()), false)
  assert.equal(hasActiveEmployeeOnboardingFilters({ ...emptyEmployeeOnboardingFilters(), keyword: '  ' }), false)
  assert.equal(hasActiveEmployeeOnboardingFilters({ ...emptyEmployeeOnboardingFilters(), keyword: 'a' }), true)
  assert.equal(hasActiveEmployeeOnboardingFilters({ ...emptyEmployeeOnboardingFilters(), employeeName: '张三' }), true)
  assert.equal(hasActiveEmployeeOnboardingFilters({ ...emptyEmployeeOnboardingFilters(), done: 'done' }), true)
  assert.equal(hasActiveEmployeeOnboardingFilters({ ...emptyEmployeeOnboardingFilters(), overdueOnly: true }), true)
  assert.equal(
    hasActiveEmployeeOnboardingFilters({ ...emptyEmployeeOnboardingFilters(), joinDateRange: ['2026-12-15', ''] }),
    true,
  )
})

test('filters map onto the list query', () => {
  const query = employeeOnboardingFiltersToQuery(
    { keyword: '张三', employeeName: '', done: 'undone', overdueOnly: true, joinDateRange: ['2026-12-01', '2026-12-31'] },
    2,
    20,
  )
  assert.equal(query.page, 2)
  assert.equal(query.page_size, 20)
  assert.equal(query.keyword, '张三')
  assert.equal(query.done, 'false')
  assert.equal(query.overdue, 'true')
  assert.equal(query.join_date_from, '2026-12-01')
  assert.equal(query.join_date_to, '2026-12-31')

  const all = employeeOnboardingFiltersToQuery(emptyEmployeeOnboardingFilters(), 1, 10)
  assert.equal(all.done, '')
  assert.equal(all.overdue, '')
})

test('page clamping never goes below 1 or past the last page', () => {
  assert.equal(clampEmployeeOnboardingPage(1, 0, 20), 1)
  assert.equal(clampEmployeeOnboardingPage(5, 25, 10), 3)
  assert.equal(clampEmployeeOnboardingPage(2, 25, 10), 2)
  assert.equal(clampEmployeeOnboardingPage(0, 25, 10), 1)
})

test('overdue is undone with a due date before today; today is not overdue', () => {
  const today = '2026-12-10'
  assert.equal(isOnboardingOverdue({ done: false, due_date: '2026-12-10' }, today), false)
  assert.equal(isOnboardingOverdue({ done: false, due_date: '2026-12-09' }, today), true)
  assert.equal(isOnboardingOverdue({ done: true, due_date: '2026-12-09' }, today), false)
  assert.equal(isOnboardingOverdue({ done: false, due_date: null }, today), false)
})

test('material reminder covers joining within 3 days, not before or after', () => {
  const today = '2026-12-10'
  assert.equal(needsMaterialReminder({ done: false, join_date: '2026-12-13' }, today), true)
  assert.equal(needsMaterialReminder({ done: false, join_date: '2026-12-10' }, today), true)
  assert.equal(needsMaterialReminder({ done: false, join_date: '2026-12-14' }, today), false)
  assert.equal(needsMaterialReminder({ done: false, join_date: '2026-12-09' }, today), false)
  assert.equal(needsMaterialReminder({ done: true, join_date: '2026-12-13' }, today), false)
  assert.equal(needsMaterialReminder({ done: false, join_date: null }, today), false)
})

test('row theme: overdue beats due-soon beats done', () => {
  const today = '2026-12-10'
  assert.equal(
    onboardingRowTheme({ done: false, due_date: '2026-12-09', join_date: '2026-12-13' }, today),
    'danger',
  )
  assert.equal(
    onboardingRowTheme({ done: false, due_date: '2026-12-20', join_date: '2026-12-13' }, today),
    'warning',
  )
  assert.equal(
    onboardingRowTheme({ done: true, due_date: '2026-12-09', join_date: '2026-12-13' }, today),
    'success',
  )
  assert.equal(
    onboardingRowTheme({ done: false, due_date: '2026-12-20', join_date: '2026-12-20' }, today),
    'default',
  )
})

test('checklist form requires employee name and join date', () => {
  assert.deepEqual(validateCreateOnboardingChecklistForm({ employeeName: '', joinDate: '' }), [
    'employeeNameRequired',
    'joinDateRequired',
  ])
  assert.deepEqual(validateCreateOnboardingChecklistForm({ employeeName: '  ', joinDate: '2026-12-15' }), [
    'employeeNameRequired',
  ])
  assert.deepEqual(validateCreateOnboardingChecklistForm({ employeeName: '张三', joinDate: '2026-12-15' }), [])
})

test('single-item form requires employee name and item', () => {
  assert.deepEqual(validateCreateOnboardingTaskForm({ employeeName: '', item: '' }), [
    'employeeNameRequired',
    'itemRequired',
  ])
  assert.deepEqual(validateCreateOnboardingTaskForm({ employeeName: '张三', item: '提交身份证复印件' }), [])
})
