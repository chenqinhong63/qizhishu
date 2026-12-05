<template>
  <main class="meeting-page">
    <header class="meeting-page__header" style="--wails-draggable: drag">
      <div class="meeting-page__title-row" style="--wails-draggable: drag">
        <h2 style="--wails-draggable: drag">
          <t-icon name="file" size="22px" />
          {{ t('meeting.title') }}
        </h2>
        <div class="meeting-page__tools" style="--wails-draggable: no-drag">
          <t-input
            v-model="filters.keyword"
            class="meeting-page__search"
            clearable
            :placeholder="t('meeting.searchPlaceholder')"
            :aria-label="t('meeting.searchPlaceholder')"
          >
            <template #prefix-icon><t-icon name="search" size="16px" /></template>
          </t-input>
          <t-button
            variant="text"
            shape="square"
            :loading="loading"
            :title="t('common.refresh')"
            :aria-label="t('common.refresh')"
            @click="tab === 'actions' ? loadBoard() : load()"
          >
            <template #icon><t-icon name="refresh" size="16px" /></template>
          </t-button>
          <t-button
            v-if="canCreate"
            variant="text"
            theme="default"
            size="small"
            class="meeting-page__add"
            @click="createVisible = true"
          >
            <template #icon><t-icon name="add" size="16px" /></template>
            {{ t('meeting.add') }}
          </t-button>
        </div>
      </div>
      <p class="meeting-page__subtitle" style="--wails-draggable: drag">{{ t('meeting.description') }}</p>
    </header>

    <div class="meeting-page__tabs" role="tablist">
      <button type="button" role="tab" :aria-selected="tab === 'meetings'" :class="{ 'is-active': tab === 'meetings' }" @click="tab = 'meetings'">{{ t('meeting.board.meetings') }}</button>
      <button type="button" role="tab" :aria-selected="tab === 'actions'" :class="{ 'is-active': tab === 'actions' }" @click="tab = 'actions'">{{ t('meeting.board.actions') }}</button>
    </div>

    <section v-if="tab === 'actions'" class="meeting-board">
      <div class="meeting-page__filters">
        <t-input v-model="board.assignee" class="meeting-page__filter" clearable :placeholder="t('meeting.board.assignee')" :aria-label="t('meeting.board.assignee')" />
        <t-input v-model="board.department" class="meeting-page__filter" clearable :placeholder="t('meeting.filters.department')" :aria-label="t('meeting.filters.department')" />
        <t-select v-model="board.status" class="meeting-page__filter" clearable :placeholder="t('meeting.board.status')" :aria-label="t('meeting.board.status')" :options="actionStatusOptions" />
        <label class="meeting-board__overdue">
          <input v-model="board.overdue" type="checkbox" />
          {{ t('meeting.board.overdueOnly') }}
        </label>
      </div>
      <t-loading v-if="boardLoading" :text="t('common.loading')" />
      <p v-else-if="boardError" class="meeting-page__alert">{{ boardError }}</p>
      <t-empty v-else-if="!boardItems.length" :description="t('meeting.board.empty')" />
      <t-table v-else row-key="id" :data="boardItems" :columns="boardColumns" hover>
        <template #title="{ row }">
          <button type="button" class="meeting-table__title" @click="openMeeting(row.meeting_id)">{{ row.title }}</button>
        </template>
        <template #meeting="{ row }">
          <button type="button" class="meeting-table__title" @click="openMeeting(row.meeting_id)">{{ row.meeting_title }}</button>
        </template>
        <template #due="{ row }">
          <span :class="{ 'meeting-table__warn': row.overdue }">{{ row.due_date || '—' }}</span>
        </template>
        <template #status="{ row }">{{ t(`meeting.workbench.actions.status.${row.status}`) }}</template>
      </t-table>
    </section>

    <section v-if="tab === 'meetings'" class="meeting-page__filters" :aria-label="t('meeting.filters.reset')">
      <t-select
        v-model="filters.status"
        class="meeting-page__filter"
        clearable
        :placeholder="t('meeting.filters.status')"
        :aria-label="t('meeting.filters.status')"
        :options="statusOptions"
      />
      <t-select
        v-model="filters.archiveStatus"
        class="meeting-page__filter"
        clearable
        :placeholder="t('meeting.filters.archiveStatus')"
        :aria-label="t('meeting.filters.archiveStatus')"
        :options="archiveOptions"
      />
      <t-input
        v-model="filters.project"
        class="meeting-page__filter"
        clearable
        :placeholder="t('meeting.filters.project')"
        :aria-label="t('meeting.filters.project')"
      />
      <t-input
        v-model="filters.customer"
        class="meeting-page__filter"
        clearable
        :placeholder="t('meeting.filters.customer')"
        :aria-label="t('meeting.filters.customer')"
      />
      <t-input
        v-model="filters.department"
        class="meeting-page__filter"
        clearable
        :placeholder="t('meeting.filters.department')"
        :aria-label="t('meeting.filters.department')"
      />
      <t-date-range-picker
        :model-value="filters.dateRange"
        class="meeting-page__filter meeting-page__filter--dates"
        value-type="YYYY-MM-DD"
        format="YYYY-MM-DD"
        clearable
        :placeholder="[t('meeting.filters.dateFrom'), t('meeting.filters.dateTo')]"
        :aria-label="t('meeting.filters.dateRange')"
        @change="onDateRangeChange"
      />
      <t-button v-if="filtersActive" variant="text" size="small" @click="resetFilters">
        {{ t('meeting.filters.reset') }}
      </t-button>
    </section>

    <t-alert v-if="tab === 'meetings' && loadError" theme="error" class="meeting-page__alert" :message="loadError">
      <template #operation>
        <span class="meeting-page__retry" role="button" tabindex="0" @click="load()" @keydown.enter="load()">
          {{ t('common.retry') }}
        </span>
      </template>
    </t-alert>

    <section v-if="tab === 'meetings'" class="meeting-page__main">
      <div v-if="firstLoad" class="loading-container">
        <t-loading :text="t('common.loading')" />
      </div>

      <div v-else-if="!loadError && items.length === 0" class="empty-state">
        <t-empty :description="filtersActive ? t('meeting.list.noMatch') : t('meeting.list.empty')">
          <template v-if="!filtersActive" #extra>
            <p class="empty-state__hint">{{ t('meeting.list.emptyHint') }}</p>
          </template>
        </t-empty>
        <t-button v-if="filtersActive" variant="outline" @click="resetFilters">{{ t('meeting.filters.reset') }}</t-button>
        <t-button v-else-if="canCreate" theme="primary" @click="createVisible = true">{{ t('meeting.add') }}</t-button>
      </div>

      <template v-else-if="items.length > 0">
        <t-table
          class="meeting-table"
          row-key="id"
          :data="items"
          :columns="columns"
          :loading="loading"
          size="medium"
          hover
          :aria-label="t('meeting.title')"
        >
          <template #title="{ row }">
            <button type="button" class="meeting-table__title" :title="row.title" @click="openMeeting(row.id)">
              {{ row.title }}
            </button>
          </template>
          <template #date="{ row }">
            <span class="meeting-table__muted">{{ row.meeting_date || '—' }}</span>
          </template>
          <template #dimensions="{ row }">
            <div v-if="dimensionsOf(row).length" class="meeting-table__dims">
              <t-tag v-for="part in dimensionsOf(row)" :key="part" size="small" variant="light" class="meeting-table__dim">
                {{ part }}
              </t-tag>
            </div>
            <span v-else class="meeting-table__muted">—</span>
          </template>
          <template #status="{ row }">
            <t-tag size="small" variant="light" :theme="meetingStatusTheme(row.status)">
              {{ t(`meeting.status.${row.status}`) }}
            </t-tag>
          </template>
          <template #archive="{ row }">
            <t-tag size="small" variant="light" :theme="meetingArchiveTheme(row.archive_status)">
              {{ t(`meeting.archiveStatus.${row.archive_status}`) }}
            </t-tag>
          </template>
          <template #actionItems="{ row }">
            <span class="meeting-table__count">{{ row.action_item_count }}</span>
            <span v-if="row.unassigned_action_count > 0" class="meeting-table__warn">
              {{ t('meeting.unassigned', { count: row.unassigned_action_count }) }}
            </span>
          </template>
          <template #risks="{ row }">
            <span class="meeting-table__count">{{ row.risk_count }}</span>
          </template>
          <template #updatedAt="{ row }">
            <span class="meeting-table__muted">{{ formatTime(row.updated_at) }}</span>
          </template>
          <template #actions="{ row }">
            <div class="meeting-table__actions">
              <t-button variant="text" size="small" @click="openMeeting(row.id)">{{ t('meeting.actions.open') }}</t-button>
              <t-popconfirm
                v-if="canDelete(row)"
                :content="t('meeting.deleteConfirm', { title: row.title })"
                :confirm-btn="{ content: t('common.delete'), theme: 'danger', loading: deletingId === row.id }"
                :cancel-btn="t('common.cancel')"
                theme="danger"
                placement="left"
                @confirm="remove(row)"
              >
                <t-button
                  variant="text"
                  size="small"
                  theme="danger"
                  :disabled="deletingId !== null"
                  :aria-label="`${row.title} · ${t('meeting.actions.delete')}`"
                >
                  {{ t('meeting.actions.delete') }}
                </t-button>
              </t-popconfirm>
            </div>
          </template>
        </t-table>

        <div class="meeting-page__pager">
          <span class="meeting-page__total">{{ t('meeting.list.total', { total }) }}</span>
          <t-pagination
            :current="page"
            :page-size="pageSize"
            :total="total"
            :page-size-options="PAGE_SIZE_OPTIONS"
            size="small"
            show-page-size
            :total-content="false"
            @change="onPageChange"
          />
        </div>
      </template>
    </section>

    <CreateMeetingDialog v-model:visible="createVisible" @created="onCreated" />
  </main>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  deleteMeeting,
  listMeetings,
  MEETING_ARCHIVE_STATUSES,
  MEETING_STATUSES,
  type Meeting,
  type MeetingListItem,
} from '@/api/meeting'
import { useAuthStore } from '@/stores/auth'
import { listMeetingActionItems, type MeetingActionBoardItem } from '@/api/operating'
import CreateMeetingDialog from './CreateMeetingDialog.vue'
import {
  clampMeetingPage,
  emptyMeetingFilters,
  hasActiveMeetingFilters,
  meetingArchiveTheme,
  meetingDimensions,
  meetingFiltersToQuery,
  meetingStatusTheme,
} from './meetingListState'

const PAGE_SIZE_OPTIONS = [10, 20, 50]
const KEYWORD_DEBOUNCE_MS = 300
// Rows still generating or archiving change on their own; keep the list fresh.
const POLL_INTERVAL_MS = 4000

const { t, locale } = useI18n()
const router = useRouter()
const route = useRoute()
const authStore = useAuthStore()
const tab = ref(route.query.tab === 'actions' ? 'actions' : 'meetings')
const board = reactive({
  assignee: '',
  department: '',
  status: '',
  overdue: route.query.overdue === '1',
})
const boardItems = ref<MeetingActionBoardItem[]>([])
const boardLoading = ref(false)
const boardError = ref('')
const actionStatusOptions = computed(() =>
  (['open', 'in_progress', 'done', 'cancelled'] as const).map((value) => ({
    value,
    label: t(`meeting.workbench.actions.status.${value}`),
  })),
)
const boardColumns = computed(() => [
  { colKey: 'title', title: t('meeting.board.item'), cell: 'title', minWidth: 180 },
  { colKey: 'meeting', title: t('meeting.board.meeting'), cell: 'meeting', minWidth: 160 },
  { colKey: 'department_name', title: t('meeting.filters.department'), width: 120 },
  { colKey: 'assignee_name', title: t('meeting.board.assignee'), width: 120 },
  { colKey: 'due', title: t('meeting.board.due'), cell: 'due', width: 120 },
  { colKey: 'status', title: t('meeting.board.status'), cell: 'status', width: 100 },
])

async function loadBoard() {
  boardLoading.value = true
  boardError.value = ''
  try {
    const res = await listMeetingActionItems({
      assignee: board.assignee,
      department: board.department,
      status: board.status,
      overdue: board.overdue ? '1' : '',
      page: 1,
      page_size: 50,
    })
    boardItems.value = res.data ?? []
  } catch (e: any) {
    boardError.value = e?.message || t('meeting.messages.loadFailed')
  } finally {
    boardLoading.value = false
  }
}

const filters = reactive(emptyMeetingFilters())
const items = ref<MeetingListItem[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(PAGE_SIZE_OPTIONS[0])
const loading = ref(false)
const firstLoad = ref(true)
const loadError = ref('')
const createVisible = ref(false)
const deletingId = ref<string | null>(null)

const filtersActive = computed(() => hasActiveMeetingFilters(filters))
const canCreate = computed(() => authStore.hasRole('contributor'))

const statusOptions = computed(() =>
  MEETING_STATUSES.map((value) => ({ value, label: t(`meeting.status.${value}`) })),
)
const archiveOptions = computed(() =>
  MEETING_ARCHIVE_STATUSES.map((value) => ({ value, label: t(`meeting.archiveStatus.${value}`) })),
)

const columns = computed(() => [
  { colKey: 'title', title: t('meeting.columns.title'), cell: 'title', minWidth: 180, ellipsis: true },
  { colKey: 'date', title: t('meeting.columns.date'), cell: 'date', width: 110 },
  { colKey: 'dimensions', title: t('meeting.columns.dimensions'), cell: 'dimensions', minWidth: 160 },
  { colKey: 'status', title: t('meeting.columns.status'), cell: 'status', width: 100 },
  { colKey: 'archive', title: t('meeting.columns.archive'), cell: 'archive', width: 100 },
  { colKey: 'actionItems', title: t('meeting.columns.actionItems'), cell: 'actionItems', width: 120 },
  { colKey: 'risks', title: t('meeting.columns.risks'), cell: 'risks', width: 80 },
  { colKey: 'updatedAt', title: t('meeting.columns.updatedAt'), cell: 'updatedAt', width: 160 },
  { colKey: 'actions', title: t('meeting.columns.actions'), cell: 'actions', width: 120, fixed: 'right' as const },
])

// The server is the authority (creator or admin); this only decides whether to show the button.
function canDelete(row: MeetingListItem): boolean {
  return row.created_by === authStore.currentUserId || authStore.hasRole('admin')
}

function dimensionsOf(row: MeetingListItem): string[] {
  return meetingDimensions(row)
}

function formatTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value, { hour12: false })
}

function openMeeting(id: string) {
  router.push({ name: 'meetingDetail', params: { meetingId: id } })
}

// Only the newest request may write to the page, so a slow response never
// overwrites a faster, later one (typing in the keyword box, paging quickly).
let requestSeq = 0
let pollTimer: ReturnType<typeof setTimeout> | null = null
let keywordTimer: ReturnType<typeof setTimeout> | null = null

function stopPolling() {
  if (pollTimer) clearTimeout(pollTimer)
  pollTimer = null
}

function schedulePoll() {
  stopPolling()
  const busy = items.value.some((m) => m.status === 'generating' || m.archive_status === 'archiving')
  if (!busy) return
  pollTimer = setTimeout(() => load({ silent: true }), POLL_INTERVAL_MS)
}

async function load(options: { silent?: boolean } = {}) {
  const seq = ++requestSeq
  stopPolling()
  if (!options.silent) loading.value = true
  try {
    const res = await listMeetings(meetingFiltersToQuery(filters, page.value, pageSize.value))
    if (seq !== requestSeq) return
    const nextTotal = res.total ?? 0
    // The page may have emptied (e.g. the last row was deleted): step back instead of showing nothing.
    const clamped = clampMeetingPage(page.value, nextTotal, pageSize.value)
    if (clamped !== page.value) {
      page.value = clamped
      void load(options)
      return
    }
    items.value = res.data ?? []
    total.value = nextTotal
    loadError.value = ''
  } catch (e: any) {
    if (seq !== requestSeq) return
    // A silent refresh failing must not wipe a list the user is reading.
    if (!options.silent) loadError.value = e?.message || t('meeting.messages.loadFailed')
  } finally {
    if (seq === requestSeq) {
      loading.value = false
      firstLoad.value = false
      schedulePoll()
    }
  }
}

function reloadFromFirstPage() {
  page.value = 1
  void load()
}

function onPageChange(info: { current: number; pageSize: number }) {
  const sizeChanged = info.pageSize !== pageSize.value
  pageSize.value = info.pageSize
  page.value = sizeChanged ? 1 : info.current
  void load()
}

function onDateRangeChange(value: unknown) {
  const range = Array.isArray(value) ? (value as string[]) : []
  filters.dateRange = [range[0] ?? '', range[1] ?? '']
}

function resetFilters() {
  Object.assign(filters, emptyMeetingFilters())
}

// Keyword is debounced; the other filters apply immediately.
watch(
  () => filters.keyword,
  () => {
    if (keywordTimer) clearTimeout(keywordTimer)
    keywordTimer = setTimeout(reloadFromFirstPage, KEYWORD_DEBOUNCE_MS)
  },
)
watch(
  () => [
    filters.status,
    filters.archiveStatus,
    filters.project,
    filters.customer,
    filters.department,
    filters.dateRange[0],
    filters.dateRange[1],
  ],
  () => {
    // A pending keyword debounce would fire a second request; this one already includes it.
    if (keywordTimer) clearTimeout(keywordTimer)
    keywordTimer = null
    reloadFromFirstPage()
  },
)

async function remove(row: MeetingListItem) {
  if (deletingId.value) return
  deletingId.value = row.id
  try {
    await deleteMeeting(row.id)
    MessagePlugin.success(t('common.deleteSuccess'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('common.deleteFailed'))
  } finally {
    deletingId.value = null
  }
}

function onCreated(meeting: Meeting) {
  openMeeting(meeting.id)
}

onMounted(() => {
  void load()
  if (tab.value === 'actions') void loadBoard()
})

watch(tab, (value) => {
  if (value === 'actions') void loadBoard()
})
watch(board, () => {
  if (tab.value === 'actions') void loadBoard()
}, { deep: true })

onBeforeUnmount(() => {
  requestSeq++
  stopPolling()
  if (keywordTimer) clearTimeout(keywordTimer)
})
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.meeting-page {
  .resource-list-content();
  color: var(--td-text-color-primary);
}

.meeting-page__header {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-bottom: 12px;
  flex-shrink: 0;

  h2 {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
    font-family: var(--app-font-family);
    font-size: var(--app-text-4xl);
    font-weight: 600;
    line-height: 32px;
  }
}

.meeting-page__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-4);

  h2 {
    white-space: nowrap;
  }
}

.meeting-page__tools {
  display: flex;
  align-items: center;
  gap: 8px;
}

.meeting-page__search {
  width: 260px;
  max-width: 100%;

  :deep(.t-input) {
    border-radius: var(--app-radius-sm);
  }
}

.meeting-page__add.t-button {
  flex-shrink: 0;
  min-height: 32px;
  padding: 0 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-primary);

  :deep(.t-icon) {
    color: var(--td-text-color-secondary);
  }

  &:hover {
    background: var(--td-bg-color-container-hover);
    border-color: var(--td-component-stroke);
  }
}

.meeting-page__subtitle {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
  line-height: 20px;
}

.meeting-page__tabs { display: flex; gap: 8px; margin-bottom: 12px; }
.meeting-page__tabs button { border: 1px solid var(--td-component-stroke); background: var(--td-bg-color-container); border-radius: 8px; padding: 6px 12px; cursor: pointer; }
.meeting-page__tabs button.is-active { border-color: var(--td-brand-color); color: var(--td-brand-color); }
.meeting-board__overdue { display: flex; align-items: center; gap: 6px; }
.meeting-page__filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.meeting-page__filter {
  width: 140px;
}

.meeting-page__filter--dates {
  width: 270px;
}

.meeting-page__alert {
  margin-bottom: 12px;
  flex-shrink: 0;
}

.meeting-page__retry {
  cursor: pointer;
  color: var(--td-brand-color);
}

.meeting-page__main {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding-bottom: var(--app-space-8);
}

.loading-container {
  padding: 40px 0;
  text-align: center;
}

.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 80px 0;
  text-align: center;
}

.empty-state__hint {
  margin: 4px 0 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-base);
}

.meeting-table {
  :deep(.t-table__content) {
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-md);
  }
}

.meeting-table__title {
  max-width: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--td-text-color-primary);
  font: inherit;
  font-weight: 500;
  text-align: left;
  cursor: pointer;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;

  &:hover {
    color: var(--td-brand-color);
  }

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 2px;
    border-radius: var(--app-radius-xs);
  }
}

.meeting-table__muted {
  color: var(--td-text-color-secondary);
}

.meeting-table__dims {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.meeting-table__dim {
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.meeting-table__count {
  font-variant-numeric: tabular-nums;
}

.meeting-table__warn {
  margin-left: 6px;
  color: var(--td-warning-color);
  font-size: var(--app-text-sm, 12px);
}

.meeting-table__actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.meeting-page__pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 12px;
}

.meeting-page__total {
  flex-shrink: 0;
  white-space: nowrap;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}
</style>
