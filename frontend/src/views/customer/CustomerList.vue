<template>
  <main class="customer-page">
    <header class="customer-page__header">
      <div class="customer-page__title-row">
        <h2>
          <t-icon name="user" size="22px" />
          {{ t('customer.title') }}
        </h2>
        <div class="customer-page__tools">
          <t-input
            v-model="filters.keyword"
            class="customer-page__search"
            clearable
            :placeholder="t('customer.searchPlaceholder')"
            :aria-label="t('customer.searchPlaceholder')"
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
            class="customer-page__add"
            @click="createVisible = true"
          >
            <template #icon><t-icon name="add" size="16px" /></template>
            {{ t('customer.add') }}
          </t-button>
        </div>
      </div>
      <p class="customer-page__subtitle">{{ t('customer.description') }}</p>
    </header>

    <section class="customer-page__filters" :aria-label="t('customer.filters.reset')">
      <t-select
        v-model="filters.stage"
        class="customer-page__filter"
        clearable
        :placeholder="t('customer.filters.status')"
        :aria-label="t('customer.filters.status')"
        :options="stageOptions"
      />
      <t-select
        v-model="filters.valueLevel"
        class="customer-page__filter"
        clearable
        :placeholder="t('customer.filters.valueLevel')"
        :aria-label="t('customer.filters.valueLevel')"
        :options="valueOptions"
      />
      <t-button v-if="filtersActive" variant="text" size="small" @click="resetFilters">
        {{ t('customer.filters.reset') }}
      </t-button>
    </section>

    <t-alert v-if="loadError" theme="error" class="customer-page__alert" :message="loadError">
      <template #operation>
        <span class="customer-page__retry" role="button" tabindex="0" @click="load()" @keydown.enter="load()">
          {{ t('common.retry') }}
        </span>
      </template>
    </t-alert>

    <section class="customer-page__main">
      <div v-if="firstLoad" class="loading-container">
        <t-loading :text="t('common.loading')" />
      </div>

      <div v-else-if="!loadError && items.length === 0" class="empty-state">
        <t-empty :description="filtersActive ? t('customer.list.noMatch') : t('customer.list.empty')">
          <template v-if="!filtersActive" #extra>
            <p class="empty-state__hint">{{ t('customer.list.emptyHint') }}</p>
          </template>
        </t-empty>
        <t-button v-if="filtersActive" variant="outline" @click="resetFilters">{{ t('customer.filters.reset') }}</t-button>
        <t-button v-else-if="canCreate" theme="primary" @click="createVisible = true">{{ t('customer.add') }}</t-button>
      </div>

      <template v-else-if="items.length > 0">
        <t-table
          class="customer-table"
          row-key="id"
          :data="items"
          :columns="columns"
          :loading="loading"
          size="medium"
          hover
          :aria-label="t('customer.title')"
        >
          <template #name="{ row }">
            <button type="button" class="customer-table__title" :title="row.name" @click="openCustomer(row.id)">
              {{ row.name }}
            </button>
          </template>
          <template #contact="{ row }">
            <span class="customer-table__muted">{{ row.contact_name || '—' }}</span>
            <span v-if="row.contact_way" class="customer-table__muted"> · {{ row.contact_way }}</span>
          </template>
          <template #stage="{ row }">
            <t-tag size="small" variant="light" :theme="customerStageTheme(row.stage)">
              {{ t(`customer.status.${row.stage}`) }}
            </t-tag>
          </template>
          <template #valueLevel="{ row }">
            <t-tag size="small" variant="light" :theme="customerValueTheme(row.value_level)">
              {{ t(`customer.valueLevel.${row.value_level}`) }}
            </t-tag>
          </template>
          <template #amount="{ row }">
            <span class="customer-table__muted">{{ formatAmount(row.amount) }}</span>
          </template>
          <template #lastFollowed="{ row }">
            <span class="customer-table__muted">{{ formatTime(row.last_followed_at) }}</span>
          </template>
          <template #nextFollow="{ row }">
            <span class="customer-table__muted">{{ formatTime(row.next_follow_at) }}</span>
          </template>
          <template #updatedAt="{ row }">
            <span class="customer-table__muted">{{ formatTime(row.updated_at) }}</span>
          </template>
          <template #actions="{ row }">
            <div class="customer-table__actions">
              <t-button variant="text" size="small" @click="openCustomer(row.id)">{{ t('customer.actions.open') }}</t-button>
              <t-popconfirm
                v-if="canDelete(row)"
                :content="t('customer.deleteConfirm', { name: row.name })"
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
                  :aria-label="`${row.name} · ${t('customer.actions.delete')}`"
                >
                  {{ t('customer.actions.delete') }}
                </t-button>
              </t-popconfirm>
            </div>
          </template>
        </t-table>

        <div class="customer-page__pager">
          <span class="customer-page__total">{{ t('customer.list.total', { total }) }}</span>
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

    <CreateCustomerDialog v-model:visible="createVisible" @created="onCreated" />
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  deleteCustomer,
  listCustomers,
  CUSTOMER_STAGES,
  CUSTOMER_VALUE_LEVELS,
  type Customer,
  type CustomerListItem,
} from '@/api/customer'
import { useAuthStore } from '@/stores/auth'
import CreateCustomerDialog from './CreateCustomerDialog.vue'
import {
  clampCustomerPage,
  customerFiltersToQuery,
  customerStageTheme,
  customerValueTheme,
  emptyCustomerFilters,
  hasActiveCustomerFilters,
} from './customerListState'

const PAGE_SIZE_OPTIONS = [10, 20, 50]
const KEYWORD_DEBOUNCE_MS = 300

const { t, locale } = useI18n()
const router = useRouter()
const authStore = useAuthStore()

const filters = reactive(emptyCustomerFilters())
const items = ref<CustomerListItem[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(PAGE_SIZE_OPTIONS[0])
const loading = ref(false)
const firstLoad = ref(true)
const loadError = ref('')
const createVisible = ref(false)
const deletingId = ref<string | null>(null)

const filtersActive = computed(() => hasActiveCustomerFilters(filters))
const canCreate = computed(() => authStore.hasRole('contributor'))

const stageOptions = computed(() =>
  CUSTOMER_STAGES.map((value) => ({ value, label: t(`customer.status.${value}`) })),
)
const valueOptions = computed(() =>
  CUSTOMER_VALUE_LEVELS.map((value) => ({ value, label: t(`customer.valueLevel.${value}`) })),
)

const columns = computed(() => [
  { colKey: 'name', title: t('customer.columns.name'), cell: 'name', minWidth: 180, ellipsis: true },
  { colKey: 'contact', title: t('customer.columns.contact'), cell: 'contact', minWidth: 160 },
  { colKey: 'stage', title: t('customer.columns.stage'), cell: 'stage', width: 100 },
  { colKey: 'valueLevel', title: t('customer.columns.valueLevel'), cell: 'valueLevel', width: 100 },
  { colKey: 'amount', title: t('customer.columns.amount'), cell: 'amount', width: 120 },
  { colKey: 'lastFollowed', title: t('customer.columns.lastFollowed'), cell: 'lastFollowed', width: 160 },
  { colKey: 'nextFollow', title: t('customer.columns.nextFollow'), cell: 'nextFollow', width: 160 },
  { colKey: 'updatedAt', title: t('customer.columns.updatedAt'), cell: 'updatedAt', width: 160 },
  { colKey: 'actions', title: t('customer.columns.actions'), cell: 'actions', width: 120, fixed: 'right' as const },
])

// The server is the authority (owner or admin); this only decides whether to show the button.
function canDelete(row: CustomerListItem): boolean {
  return row.owner_id === authStore.currentUserId || authStore.hasRole('admin')
}

function formatAmount(value: number | null): string {
  if (value === null || value === undefined) return '—'
  return value.toLocaleString(locale.value)
}

function formatTime(value: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value, { hour12: false })
}

function openCustomer(id: string) {
  router.push({ name: 'customerDetail', params: { customerId: id } })
}

// Only the newest request may write to the page, so a slow response never
// overwrites a faster, later one (typing in the keyword box, paging quickly).
let requestSeq = 0
let keywordTimer: ReturnType<typeof setTimeout> | null = null

async function load(options: { silent?: boolean } = {}) {
  const seq = ++requestSeq
  if (!options.silent) loading.value = true
  try {
    const res = await listCustomers(customerFiltersToQuery(filters, page.value, pageSize.value))
    if (seq !== requestSeq) return
    const nextTotal = res.total ?? 0
    const clamped = clampCustomerPage(page.value, nextTotal, pageSize.value)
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
    if (!options.silent) loadError.value = e?.message || t('customer.messages.loadFailed')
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

function resetFilters() {
  Object.assign(filters, emptyCustomerFilters())
}

watch(
  () => filters.keyword,
  () => {
    if (keywordTimer) clearTimeout(keywordTimer)
    keywordTimer = setTimeout(reloadFromFirstPage, KEYWORD_DEBOUNCE_MS)
  },
)
watch(
  () => [filters.stage, filters.valueLevel],
  () => {
    if (keywordTimer) clearTimeout(keywordTimer)
    keywordTimer = null
    reloadFromFirstPage()
  },
)

async function remove(row: CustomerListItem) {
  if (deletingId.value) return
  deletingId.value = row.id
  try {
    await deleteCustomer(row.id)
    MessagePlugin.success(t('common.deleteSuccess'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('common.deleteFailed'))
  } finally {
    deletingId.value = null
  }
}

function onCreated(customer: Customer) {
  openCustomer(customer.id)
}

onMounted(() => {
  void load()
})
</script>

<style scoped>
@import (reference) '@/components/css/resource-card.less';
</style>
