import assert from 'node:assert/strict'
import { test } from 'node:test'

import { buildMeetingListParams, MEETING_LIMITS } from '../../api/meetingShared.ts'
import {
  clampMeetingPage,
  countChars,
  createMeetingInputFromForm,
  emptyMeetingFilters,
  hasActiveMeetingFilters,
  isImportableTextFile,
  meetingArchiveTheme,
  meetingDimensions,
  meetingFiltersToQuery,
  meetingStatusTheme,
  todayISODate,
  validateCreateMeetingForm,
  type CreateMeetingFormValues,
} from './meetingListState.ts'

const validForm = (): CreateMeetingFormValues => ({
  title: '企业版需求周会',
  meetingDate: '2026-12-04',
  project: '',
  customer: '',
  department: '',
  participants: [],
  transcript: '',
})

test('empty filters are inactive and any single filter activates them', () => {
  assert.equal(hasActiveMeetingFilters(emptyMeetingFilters()), false)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), keyword: '  ' }), false)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), keyword: 'a' }), true)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), status: 'failed' }), true)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), archiveStatus: 'archived' }), true)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), project: 'p' }), true)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), customer: 'c' }), true)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), department: 'd' }), true)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), dateRange: ['2026-01-01', ''] }), true)
  assert.equal(hasActiveMeetingFilters({ ...emptyMeetingFilters(), dateRange: ['', '2026-01-31'] }), true)
})

test('filters map onto the list query and empty ones never reach the URL', () => {
  const query = meetingFiltersToQuery(
    {
      ...emptyMeetingFilters(),
      keyword: ' 周会 ',
      status: 'generated',
      project: '企业版',
      dateRange: ['2026-12-01', '2026-12-31'],
    },
    2,
    20,
  )
  assert.deepEqual(buildMeetingListParams(query), {
    page: 2,
    page_size: 20,
    keyword: '周会',
    status: 'generated',
    project_name: '企业版',
    date_from: '2026-12-01',
    date_to: '2026-12-31',
  })
  assert.deepEqual(buildMeetingListParams(meetingFiltersToQuery(emptyMeetingFilters(), 1, 10)), {
    page: 1,
    page_size: 10,
  })
})

test('the page clamps into the valid range after the list shrinks', () => {
  assert.equal(clampMeetingPage(3, 41, 20), 3)
  assert.equal(clampMeetingPage(3, 40, 20), 2)
  assert.equal(clampMeetingPage(5, 0, 20), 1)
  assert.equal(clampMeetingPage(0, 100, 20), 1)
  assert.equal(clampMeetingPage(2, 5, 0), 2)
})

test('status themes cover every lifecycle state', () => {
  assert.equal(meetingStatusTheme('draft'), 'default')
  assert.equal(meetingStatusTheme('generating'), 'primary')
  assert.equal(meetingStatusTheme('generated'), 'warning')
  assert.equal(meetingStatusTheme('failed'), 'danger')
  assert.equal(meetingStatusTheme('confirmed'), 'success')
  assert.equal(meetingStatusTheme('archived'), 'success')
  assert.equal(meetingArchiveTheme('not_archived'), 'default')
  assert.equal(meetingArchiveTheme('archiving'), 'primary')
  assert.equal(meetingArchiveTheme('archived'), 'success')
  assert.equal(meetingArchiveTheme('failed'), 'danger')
})

test('dimensions drop blanks and keep order', () => {
  assert.deepEqual(
    meetingDimensions({ project_name: 'P', customer_name: '', department_name: ' D ' }),
    ['P', 'D'],
  )
  assert.deepEqual(meetingDimensions({ project_name: '', customer_name: '', department_name: '' }), [])
})

test('today is the local calendar date, zero padded', () => {
  assert.equal(todayISODate(new Date(2026, 0, 5, 23, 59)), '2026-01-05')
  assert.equal(todayISODate(new Date(2026, 11, 4, 0, 1)), '2026-12-04')
})

test('characters are counted as the server counts them', () => {
  assert.equal(countChars('会议abc'), 5)
  assert.equal(countChars('😀'), 1, 'an astral character is one rune, not two UTF-16 units')
  assert.equal(countChars(''), 0)
})

test('the create form needs a title and respects the server limits', () => {
  assert.deepEqual(validateCreateMeetingForm(validForm()), [])
  assert.deepEqual(validateCreateMeetingForm({ ...validForm(), title: '   ' }), ['titleRequired'])
  assert.deepEqual(
    validateCreateMeetingForm({ ...validForm(), title: 'a'.repeat(MEETING_LIMITS.title + 1) }),
    ['titleTooLong'],
  )
  assert.deepEqual(validateCreateMeetingForm({ ...validForm(), title: 'a'.repeat(MEETING_LIMITS.title) }), [])
  assert.deepEqual(
    validateCreateMeetingForm({
      ...validForm(),
      project: 'p'.repeat(MEETING_LIMITS.dimension + 1),
      customer: 'c'.repeat(MEETING_LIMITS.dimension + 1),
      department: 'd'.repeat(MEETING_LIMITS.dimension + 1),
    }),
    ['projectTooLong', 'customerTooLong', 'departmentTooLong'],
  )
  assert.deepEqual(
    validateCreateMeetingForm({ ...validForm(), transcript: 'x'.repeat(MEETING_LIMITS.transcript + 1) }),
    ['transcriptTooLong'],
  )
  assert.deepEqual(
    validateCreateMeetingForm({ ...validForm(), transcript: 'x'.repeat(MEETING_LIMITS.transcript) }),
    [],
    'the limit itself is allowed',
  )
  // 😀 is two UTF-16 units: counting units would reject a transcript the server accepts.
  assert.deepEqual(
    validateCreateMeetingForm({ ...validForm(), transcript: '😀'.repeat(MEETING_LIMITS.transcript) }),
    [],
  )
})

test('the create request omits empty optional fields and trims', () => {
  assert.deepEqual(createMeetingInputFromForm(validForm()), {
    title: '企业版需求周会',
    meeting_date: '2026-12-04',
  })
  assert.deepEqual(
    createMeetingInputFromForm({
      title: '  周会 ',
      meetingDate: '',
      project: ' P ',
      customer: 'C',
      department: '',
      participants: [' 张三 ', '', '李四'],
      transcript: '张三：开始\n李四：好的',
    }),
    {
      title: '周会',
      project_name: 'P',
      customer_name: 'C',
      participants: ['张三', '李四'],
      raw_transcript: '张三：开始\n李四：好的',
    },
  )
  // A blank transcript is a draft without text, not a transcript of spaces.
  assert.equal(createMeetingInputFromForm({ ...validForm(), transcript: '  \n ' }).raw_transcript, undefined)
})

test('only plain text files are importable', () => {
  assert.equal(isImportableTextFile('notes.txt'), true)
  assert.equal(isImportableTextFile('NOTES.MD'), true)
  assert.equal(isImportableTextFile('a.markdown'), true)
  assert.equal(isImportableTextFile('slides.pptx'), false)
  assert.equal(isImportableTextFile('audio.mp3'), false)
  assert.equal(isImportableTextFile('txt'), false)
})
