<template>
  <main class="contract-page">
    <header class="contract-page__header" style="--wails-draggable: drag">
      <div class="contract-page__title-row" style="--wails-draggable: drag">
        <h2 style="--wails-draggable: drag">
          <t-icon name="file" size="22px" />
          {{ t('contract.title') }}
        </h2>
        <div class="contract-page__tools" style="--wails-draggable: no-drag">
          <t-input
            v-model="filters.keyword"
            class="contract-page__search"
            clearable
            :placeholder="t('contract.searchPlaceholder')"
            :aria-label="t('contract.searchPlaceholder')"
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
            class="contract-page__add"
            @click="createVisible = true"
          >
            <template #icon><t-icon name="add" size="16px" /></template>
            {{ t('contract.add') }}
          </t-button>
        </div>
      </div>
      <p class="contract-page__subtitle" style="--wails-draggable: drag">{{ t('contract.description') }}</p>
    </header>

    <section class="contract-page__filters" :aria-label="t('contract.filters.reset')">
      <t-select
        v-model="filters.status"
        class="contract-page__filter"
        clearable
        :placeholder="t('contract.filters.status')"
        :aria-label="t('contract.filters.status')"
        :options="statusOptions"
      />
      <t-select
        v-model="filters.sortOrder"
        class="contract-page__filter"
        :placeholder="t('contract.filters.sortOrder')"
        :aria-label="t('contract.filters.sortOrder')"
        :options="sortOptions"
      />
      <t-date-range-picker
        :model-value="filters.endDateRange"
        class="contract-page__filter contract-page__filter--dates"
        value-type="YYYY-MM-DD"
        format="YYYY-MM-DD"
        clearable
        :placeholder="[t('contract.filters.endDateFrom'), t('contract.filters.endDateTo')]"
        :aria-label="t('contract.filters.endDateRange')"
        @change="onDateRangeChange"
      />
      <t-button v-if="filtersActive" variant="text" size="small" @click="resetFilters">
        {{ t('contract.filters.reset') }}
      </t-button>
    </section>

    <t-alert v-if="loadError" theme="error" class="contract-page__alert" :message="loadError">
      <template #operation>
        <span class="contract-page__retry" role="button" tabindex="0" @click="load()" @keydown.enter="load()">
          {{ t('common.retry') }}
        </span>
      </template>
    </t-alert>

    <section class="contract-page__main">
      <div v-if="firstLoad" class="loading-container">
        <t-loading :text="t('common.loading')" />
      </div>

      <div v-else-if="!loadError && items.length === 0" class="empty-state">
        <t-empty :description="filtersActive ? t('contract.list.noMatch') : t('contract.list.empty')">
          <template v-if="!filtersActive" #extra>
            <p class="empty-state__hint">{{ t('contract.list.emptyHint') }}</p>
          </template>
        </t-empty>
        <t-button v-if="filtersActive" variant="outline" @click="resetFilters">{{ t('contract.filters.reset') }}</t-button>
        <t-button v-else-if="canCreate" theme="primary" @click="createVisible = true">{{ t('contract.add') }}</t-button>
      </div>

      <template v-else-if="items.length > 0">
        <t-table
          class="contract-table"
          row-key="id"
          :data="items"
          :columns="columns"
          :loading="loading"
          size="medium"
          hover
          :aria-label="t('contract.title')"
        >
          <template #name="{ row }">
            <button type="button" class="contract-table__title" :title="row.name" @click="openContract(row.id)">
              {{ row.name }}
            </button>
          </template>
          <template #counterparty="{ row }">
            <span>{{ row.counterparty }}</span>
          </template>
          <template #amount="{ row }">
            <span class="contract-table__count">{{ row.amount === null || row.amount === undefined ? '—' : row.amount }}</span>
          </template>
          <template #endDate="{ row }">
            <span class="contract-table__muted">{{ row.end_date || '—' }}</span>
          </template>
          <template #daysLeft="{ row }">
            <t-tag v-if="row.reminder_stage" size="small" variant="light" :theme="contractReminderTheme(row.reminder_stage)">
              {{ t(`contract.reminder.${row.reminder_stage}`) }}
            </t-tag>
            <span v-else class="contract-table__muted">{{ daysUntilExpiryText(row.days_until_expiry) }}</span>
          </template>
          <template #status="{ row }">
            <t-tag size="small" variant="light" :theme="contractStatusTheme(row.status)">
              {{ t(`contract.status.${row.status}`) }}
            </t-tag>
          </template>
          <template #owner="{ row }">
            <span class="contract-table__muted">{{ row.owner_id || '—' }}</span>
          </template>
          <template #updatedAt="{ row }">
            <span class="contract-table__muted">{{ formatTime(row.updated_at) }}</span>
          </template>
          <template #actions="{ row }">
            <div class="contract-table__actions">
              <t-button variant="text" size="small" @click="openContract(row.id)">{{ t('contract.actions.open') }}</t-button>
              <t-popconfirm
                v-if="canDelete(row)"
                :content="t('contract.deleteConfirm', { name: row.name })"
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
                  :aria-label="`${row.name} · ${t('contract.actions.delete')}`"
                >
                  {{ t('contract.actions.delete') }}
                </t-button>
              </t-popconfirm>
            </div>
          </template>
        </t-table>

        <div class="contract-page__pager">
          <span class="contract-page__total">{{ t('contract.list.total', { total }) }}</span>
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

    <CreateContractDialog v-model:visible="createVisible" @created="onCreated" />
  </main>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  deleteContract,
  listContracts,
  CONTRACT_STATUSES,
  type Contract,
} from '@/api/contract'
import { useAuthStore } from '@/stores/auth'
import CreateContractDialog from './CreateContractDialog.vue'
import {
  clampContractPage,
  contractFiltersToQuery,
  contractReminderTheme,
  contractStatusTheme,
  daysUntilExpiryText,
  emptyContractFilters,
  hasActiveContractFilters,
} from './contractListState'

const PAGE_SIZE_OPTIONS = [10, 20, 50]
const KEYWORD_DEBOUNCE_MS = 300

const { t, locale } = useI18n()
const router = useRouter()
const authStore = useAuthStore()

const filters = reactive(emptyContractFilters())
const items = ref<Contract[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(PAGE_SIZE_OPTIONS[0])
const loading = ref(false)
const firstLoad = ref(true)
const loadError = ref('')
const createVisible = ref(false)
const deletingId = ref<string | null>(null)

const filtersActive = computed(() => hasActiveContractFilters(filters))
const canCreate = computed(() => authStore.hasRole('contributor'))

const statusOptions = computed(() =>
  CONTRACT_STATUSES.map((value) => ({ value, label: t(`contract.status.${value}`) })),
)
const sortOptions = computed(() => [
  { value: 'asc', label: t('contract.filters.sortAsc') },
  { value: 'desc', label: t('contract.filters.sortDesc') },
])

const columns = computed(() => [
  { colKey: 'name', title: t('contract.columns.name'), cell: 'name', minWidth: 180, ellipsis: true },
  { colKey: 'counterparty', title: t('contract.columns.counterparty'), cell: 'counterparty', minWidth: 140, ellipsis: true },
  { colKey: 'amount', title: t('contract.columns.amount'), cell: 'amount', width: 120 },
  { colKey: 'endDate', title: t('contract.columns.endDate'), cell: 'endDate', width: 120 },
  { colKey: 'daysLeft', title: t('contract.columns.daysLeft'), cell: 'daysLeft', width: 130 },
  { colKey: 'status', title: t('contract.columns.status'), cell: 'status', width: 100 },
  { colKey: 'owner', title: t('contract.columns.owner'), cell: 'owner', width: 120, ellipsis: true },
  { colKey: 'updatedAt', title: t('contract.columns.updatedAt'), cell: 'updatedAt', width: 160 },
  { colKey: 'actions', title: t('contract.columns.actions'), cell: 'actions', width: 120, fixed: 'right' as const },
])

// The server is the authority (owner or admin); this only decides whether to show the button.
function canDelete(row: Contract): boolean {
  return row.owner_id === authStore.currentUserId || authStore.hasRole('admin')
}

function formatTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value, { hour12: false })
}

function openContract(id: string) {
  router.push({ name: 'contractDetail', params: { contractId: id } })
}

// Only the newest request may write to the page, so a slow response never
// overwrites a faster, later one (typing in the keyword box, paging quickly).
let requestSeq = 0
let keywordTimer: ReturnType<typeof setTimeout> | null = null

async function load(options: { silent?: boolean } = {}) {
  const seq = ++requestSeq
  if (!options.silent) loading.value = true
  try {
    const res = await listContracts(contractFiltersToQuery(filters, page.value, pageSize.value))
    if (seq !== requestSeq) return
    const nextTotal = res.total ?? 0
    // The page may have emptied (e.g. the last row was deleted): step back instead of showing nothing.
    const clamped = clampContractPage(page.value, nextTotal, pageSize.value)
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
    if (!options.silent) loadError.value = e?.message || t('contract.messages.loadFailed')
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
  filters.endDateRange = [range[0] ?? '', range[1] ?? '']
}

function resetFilters() {
  Object.assign(filters, emptyContractFilters())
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
  () => [filters.status, filters.sortOrder, filters.endDateRange[0], filters.endDateRange[1]],
  () => {
    // A pending keyword debounce would fire a second request; this one already includes it.
    if (keywordTimer) clearTimeout(keywordTimer)
    keywordTimer = null
    reloadFromFirstPage()
  },
)

async function remove(row: Contract) {
  if (deletingId.value) return
  deletingId.value = row.id
  try {
    await deleteContract(row.id)
    MessagePlugin.success(t('common.deleteSuccess'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('common.deleteFailed'))
  } finally {
    deletingId.value = null
  }
}

function onCreated(contract: Contract) {
  openContract(contract.id)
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

.contract-page {
  .resource-list-content();
  color: var(--td-text-color-primary);
}

.contract-page__header {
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

.contract-page__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-4);

  h2 {
    white-space: nowrap;
  }
}

.contract-page__tools {
  display: flex;
  align-items: center;
  gap: 8px;
}

.contract-page__search {
  width: 260px;
  max-width: 100%;

  :deep(.t-input) {
    border-radius: var(--app-radius-sm);
  }
}

.contract-page__add.t-button {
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

.contract-page__subtitle {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
  line-height: 20px;
}

.contract-page__filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.contract-page__filter {
  width: 140px;
}

.contract-page__filter--dates {
  width: 270px;
}

.contract-page__alert {
  margin-bottom: 12px;
  flex-shrink: 0;
}

.contract-page__retry {
  cursor: pointer;
  color: var(--td-brand-color);
}

.contract-page__main {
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

.contract-table {
  :deep(.t-table__content) {
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-md);
  }
}

.contract-table__title {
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

.contract-table__muted {
  color: var(--td-text-color-secondary);
}

.contract-table__count {
  font-variant-numeric: tabular-nums;
}

.contract-table__actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.contract-page__pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 12px;
}

.contract-page__total {
  flex-shrink: 0;
  white-space: nowrap;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}
</style>
