<template>
  <main class="onboarding-page">
    <header class="onboarding-page__header" style="--wails-draggable: drag">
      <div class="onboarding-page__title-row" style="--wails-draggable: drag">
        <h2 style="--wails-draggable: drag">
          <t-icon name="user" size="22px" />
          {{ t('employee-onboarding.title') }}
        </h2>
        <div class="onboarding-page__tools" style="--wails-draggable: no-drag">
          <t-input
            v-model="filters.keyword"
            class="onboarding-page__search"
            clearable
            :placeholder="t('employee-onboarding.searchPlaceholder')"
            :aria-label="t('employee-onboarding.searchPlaceholder')"
          >
            <template #prefix-icon><t-icon name="search" size="16px" /></template>
          </t-input>
          <t-button
            variant="text"
            shape="square"
            :loading="loading"
            :title="t('common.refresh')"
            :aria-label="t('common.refresh')"
            @click="load()"
          >
            <template #icon><t-icon name="refresh" size="16px" /></template>
          </t-button>
          <t-button
            v-if="canCreate"
            variant="text"
            theme="default"
            size="small"
            class="onboarding-page__add"
            @click="openCreate('item')"
          >
            <template #icon><t-icon name="add" size="16px" /></template>
            {{ t('employee-onboarding.addItem') }}
          </t-button>
          <t-button
            v-if="canCreate"
            variant="text"
            theme="default"
            size="small"
            class="onboarding-page__add"
            @click="openCreate('checklist')"
          >
            <template #icon><t-icon name="add" size="16px" /></template>
            {{ t('employee-onboarding.add') }}
          </t-button>
        </div>
      </div>
      <p class="onboarding-page__subtitle" style="--wails-draggable: drag">{{ t('employee-onboarding.description') }}</p>
    </header>

    <section class="onboarding-page__filters" :aria-label="t('employee-onboarding.filters.reset')">
      <t-select
        v-model="filters.done"
        class="onboarding-page__filter"
        clearable
        :placeholder="t('employee-onboarding.filters.done')"
        :aria-label="t('employee-onboarding.filters.done')"
        :options="doneOptions"
      />
      <t-checkbox v-model="filters.overdueOnly">{{ t('employee-onboarding.filters.overdueOnly') }}</t-checkbox>
      <t-input
        v-model="filters.employeeName"
        class="onboarding-page__filter"
        clearable
        :placeholder="t('employee-onboarding.filters.employeeName')"
        :aria-label="t('employee-onboarding.filters.employeeName')"
      />
      <t-date-range-picker
        :model-value="filters.joinDateRange"
        class="onboarding-page__filter onboarding-page__filter--dates"
        value-type="YYYY-MM-DD"
        format="YYYY-MM-DD"
        clearable
        :placeholder="[t('employee-onboarding.filters.dateFrom'), t('employee-onboarding.filters.dateTo')]"
        :aria-label="t('employee-onboarding.filters.joinDateRange')"
        @change="onDateRangeChange"
      />
      <t-button v-if="filtersActive" variant="text" size="small" @click="resetFilters">
        {{ t('employee-onboarding.filters.reset') }}
      </t-button>
    </section>

    <t-alert v-if="loadError" theme="error" class="onboarding-page__alert" :message="loadError">
      <template #operation>
        <span class="onboarding-page__retry" role="button" tabindex="0" @click="load()" @keydown.enter="load()">
          {{ t('common.retry') }}
        </span>
      </template>
    </t-alert>

    <section class="onboarding-page__main">
      <div v-if="firstLoad" class="loading-container">
        <t-loading :text="t('common.loading')" />
      </div>

      <div v-else-if="!loadError && items.length === 0" class="empty-state">
        <t-empty :description="filtersActive ? t('employee-onboarding.list.noMatch') : t('employee-onboarding.list.empty')">
          <template v-if="!filtersActive" #extra>
            <p class="empty-state__hint">{{ t('employee-onboarding.list.emptyHint') }}</p>
          </template>
        </t-empty>
        <t-button v-if="filtersActive" variant="outline" @click="resetFilters">{{ t('employee-onboarding.filters.reset') }}</t-button>
        <t-button v-else-if="canCreate" theme="primary" @click="openCreate('checklist')">{{ t('employee-onboarding.add') }}</t-button>
      </div>

      <template v-else-if="items.length > 0">
        <t-table
          class="onboarding-table"
          row-key="id"
          :data="items"
          :columns="columns"
          :loading="loading"
          size="medium"
          hover
          :aria-label="t('employee-onboarding.title')"
        >
          <template #employee="{ row }">
            <span class="onboarding-table__employee">{{ row.employee_name }}</span>
          </template>
          <template #item="{ row }">
            <button type="button" class="onboarding-table__title" :title="row.item" @click="openOnboarding(row.id)">
              {{ row.item }}
            </button>
          </template>
          <template #joinDate="{ row }">
            <span class="onboarding-table__muted">{{ row.join_date || '—' }}</span>
          </template>
          <template #dueDate="{ row }">
            <span :class="['onboarding-table__due', { 'is-overdue': isOnboardingOverdue(row), 'is-due-soon': !isOnboardingOverdue(row) && needsMaterialReminder(row) }]">
              {{ row.due_date || '—' }}
            </span>
          </template>
          <template #status="{ row }">
            <t-tag size="small" variant="light" :theme="onboardingRowTheme(row)">
              {{ statusLabel(row) }}
            </t-tag>
          </template>
          <template #owner="{ row }">
            <span class="onboarding-table__muted">{{ row.owner_id || '—' }}</span>
          </template>
          <template #updatedAt="{ row }">
            <span class="onboarding-table__muted">{{ formatTime(row.updated_at) }}</span>
          </template>
          <template #actions="{ row }">
            <div class="onboarding-table__actions">
              <t-button
                variant="text"
                size="small"
                :loading="togglingId === row.id"
                :disabled="togglingId !== null"
                @click="toggleDone(row)"
              >
                {{ row.done ? t('employee-onboarding.detail.reopen') : t('employee-onboarding.detail.markDone') }}
              </t-button>
              <t-button variant="text" size="small" @click="openOnboarding(row.id)">{{ t('employee-onboarding.actions.open') }}</t-button>
              <t-popconfirm
                v-if="canDelete(row)"
                :content="t('employee-onboarding.deleteConfirm', { employee: row.employee_name, item: row.item })"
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
                  :aria-label="`${row.employee_name} · ${row.item} · ${t('employee-onboarding.actions.delete')}`"
                >
                  {{ t('employee-onboarding.actions.delete') }}
                </t-button>
              </t-popconfirm>
            </div>
          </template>
        </t-table>

        <div class="onboarding-page__pager">
          <span class="onboarding-page__total">{{ t('employee-onboarding.list.total', { total }) }}</span>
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

    <CreateEmployeeOnboardingDialog
      v-model:visible="createVisible"
      :mode="createMode"
      @created="onCreated"
    />
  </main>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  deleteEmployeeOnboardingTask,
  listEmployeeOnboardingTasks,
  setEmployeeOnboardingTaskDone,
  type OnboardingTask,
} from '@/api/employee-onboarding'
import { useAuthStore } from '@/stores/auth'
import CreateEmployeeOnboardingDialog from './CreateEmployeeOnboardingDialog.vue'
import {
  clampEmployeeOnboardingPage,
  emptyEmployeeOnboardingFilters,
  employeeOnboardingFiltersToQuery,
  hasActiveEmployeeOnboardingFilters,
  isOnboardingOverdue,
  needsMaterialReminder,
  onboardingRowTheme,
} from './employeeOnboardingListState'

const PAGE_SIZE_OPTIONS = [10, 20, 50]
const KEYWORD_DEBOUNCE_MS = 300

const { t, locale } = useI18n()
const router = useRouter()
const authStore = useAuthStore()

const filters = reactive(emptyEmployeeOnboardingFilters())
const items = ref<OnboardingTask[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(PAGE_SIZE_OPTIONS[0])
const loading = ref(false)
const firstLoad = ref(true)
const loadError = ref('')
const createVisible = ref(false)
const createMode = ref<'checklist' | 'item'>('checklist')
const deletingId = ref<string | null>(null)
const togglingId = ref<string | null>(null)

const filtersActive = computed(() => hasActiveEmployeeOnboardingFilters(filters))
const canCreate = computed(() => authStore.hasRole('contributor'))

const doneOptions = computed(() => [
  { value: '', label: t('employee-onboarding.filters.all') },
  { value: 'done', label: t('employee-onboarding.done') },
  { value: 'undone', label: t('employee-onboarding.undone') },
])

const columns = computed(() => [
  { colKey: 'employee', title: t('employee-onboarding.columns.employee'), cell: 'employee', minWidth: 110, ellipsis: true },
  { colKey: 'item', title: t('employee-onboarding.columns.item'), cell: 'item', minWidth: 180, ellipsis: true },
  { colKey: 'joinDate', title: t('employee-onboarding.columns.joinDate'), cell: 'joinDate', width: 110 },
  { colKey: 'dueDate', title: t('employee-onboarding.columns.dueDate'), cell: 'dueDate', width: 110 },
  { colKey: 'status', title: t('employee-onboarding.columns.status'), cell: 'status', width: 110 },
  { colKey: 'owner', title: t('employee-onboarding.columns.owner'), cell: 'owner', width: 120, ellipsis: true },
  { colKey: 'updatedAt', title: t('employee-onboarding.columns.updatedAt'), cell: 'updatedAt', width: 160 },
  { colKey: 'actions', title: t('employee-onboarding.columns.actions'), cell: 'actions', width: 190, fixed: 'right' as const },
])

// The server is the authority (owner or admin); this only decides whether to show the button.
function canDelete(row: OnboardingTask): boolean {
  return row.owner_id === authStore.currentUserId || authStore.hasRole('admin')
}

function statusLabel(row: OnboardingTask): string {
  if (row.done) return t('employee-onboarding.done')
  if (isOnboardingOverdue(row)) return t('employee-onboarding.overdue')
  if (needsMaterialReminder(row)) return t('employee-onboarding.dueSoon')
  return t('employee-onboarding.undone')
}

function formatTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value, { hour12: false })
}

function openOnboarding(id: string) {
  router.push({ name: 'employeeOnboardingDetail', params: { onboardingId: id } })
}

function openCreate(mode: 'checklist' | 'item') {
  createMode.value = mode
  createVisible.value = true
}

// Only the newest request may write to the page, so a slow response never
// overwrites a faster, later one (typing in the keyword box, paging quickly).
let requestSeq = 0
let keywordTimer: ReturnType<typeof setTimeout> | null = null

async function load(options: { silent?: boolean } = {}) {
  const seq = ++requestSeq
  if (!options.silent) loading.value = true
  try {
    const res = await listEmployeeOnboardingTasks(
      employeeOnboardingFiltersToQuery(filters, page.value, pageSize.value),
    )
    if (seq !== requestSeq) return
    const nextTotal = res.total ?? 0
    // The page may have emptied (e.g. the last row was deleted): step back instead of showing nothing.
    const clamped = clampEmployeeOnboardingPage(page.value, nextTotal, pageSize.value)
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
    loadError.value = e?.message || t('employee-onboarding.messages.loadFailed')
  } finally {
    if (seq === requestSeq) {
      loading.value = false
      firstLoad.value = false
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
  filters.joinDateRange = [range[0] ?? '', range[1] ?? '']
}

function resetFilters() {
  Object.assign(filters, emptyEmployeeOnboardingFilters())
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
    filters.done,
    filters.overdueOnly,
    filters.employeeName,
    filters.joinDateRange[0],
    filters.joinDateRange[1],
  ],
  () => {
    // A pending keyword debounce would fire a second request; this one already includes it.
    if (keywordTimer) clearTimeout(keywordTimer)
    keywordTimer = null
    reloadFromFirstPage()
  },
)

async function toggleDone(row: OnboardingTask) {
  if (togglingId.value) return
  togglingId.value = row.id
  try {
    const res = await setEmployeeOnboardingTaskDone(row.id, !row.done)
    const next = res.data
    const idx = items.value.findIndex((item) => item.id === row.id)
    if (idx >= 0 && next) items.value[idx] = next
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('employee-onboarding.messages.updateFailed'))
  } finally {
    togglingId.value = null
  }
}

async function remove(row: OnboardingTask) {
  if (deletingId.value) return
  deletingId.value = row.id
  try {
    await deleteEmployeeOnboardingTask(row.id)
    MessagePlugin.success(t('common.deleteSuccess'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('common.deleteFailed'))
  } finally {
    deletingId.value = null
  }
}

function onCreated() {
  reloadFromFirstPage()
}

onMounted(() => {
  void load()
})

onBeforeUnmount(() => {
  requestSeq++
  if (keywordTimer) clearTimeout(keywordTimer)
})
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.onboarding-page {
  .resource-list-content();
  color: var(--td-text-color-primary);
}

.onboarding-page__header {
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

.onboarding-page__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-4);

  h2 {
    white-space: nowrap;
  }
}

.onboarding-page__tools {
  display: flex;
  align-items: center;
  gap: 8px;
}

.onboarding-page__search {
  width: 260px;
  max-width: 100%;

  :deep(.t-input) {
    border-radius: var(--app-radius-sm);
  }
}

.onboarding-page__add.t-button {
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

.onboarding-page__subtitle {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
  line-height: 20px;
}

.onboarding-page__filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.onboarding-page__filter {
  width: 140px;
}

.onboarding-page__filter--dates {
  width: 270px;
}

.onboarding-page__alert {
  margin-bottom: 12px;
  flex-shrink: 0;
}

.onboarding-page__retry {
  cursor: pointer;
  color: var(--td-brand-color);
}

.onboarding-page__main {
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

.onboarding-table {
  :deep(.t-table__content) {
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-md);
  }
}

.onboarding-table__title {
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

.onboarding-table__muted {
  color: var(--td-text-color-secondary);
}

.onboarding-table__employee {
  font-weight: 500;
}

.onboarding-table__due {
  font-variant-numeric: tabular-nums;

  &.is-overdue {
    color: var(--td-error-color);
    font-weight: 600;
  }

  &.is-due-soon {
    color: var(--td-warning-color);
    font-weight: 600;
  }
}

.onboarding-table__actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.onboarding-page__pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 12px;
}

.onboarding-page__total {
  flex-shrink: 0;
  white-space: nowrap;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}
</style>
