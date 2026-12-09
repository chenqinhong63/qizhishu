<template>
  <main class="customer-detail">
    <div class="customer-detail__top">
      <t-button variant="text" size="small" @click="goBack">← {{ t('customer.actions.back') }}</t-button>
    </div>

    <div v-if="loading" class="loading-container">
      <t-loading :text="t('common.loading')" />
    </div>

    <t-alert v-else-if="loadError" theme="error" :message="loadError">
      <template #operation>
        <span role="button" tabindex="0" @click="load()" @keydown.enter="load()">{{ t('common.retry') }}</span>
      </template>
    </t-alert>

    <template v-else-if="customer">
      <header class="customer-detail__header">
        <h2>{{ customer.name }}</h2>
        <t-tag size="small" variant="light" :theme="customerStageTheme(customer.stage)">
          {{ t(`customer.status.${customer.stage}`) }}
        </t-tag>
        <t-tag size="small" variant="light" :theme="customerValueTheme(customer.value_level)">
          {{ t(`customer.valueLevel.${customer.value_level}`) }}
        </t-tag>
      </header>

      <section class="customer-detail__section">
        <div class="customer-detail__field">
          <label class="customer-detail__label">{{ t('customer.create.fields.contactName') }}</label>
          <t-input v-model="form.contactName" :disabled="!canEdit || saving" />
        </div>
        <div class="customer-detail__field">
          <label class="customer-detail__label">{{ t('customer.create.fields.contactWay') }}</label>
          <t-input v-model="form.contactWay" :disabled="!canEdit || saving" />
        </div>
        <div class="customer-detail__field">
          <label class="customer-detail__label">{{ t('customer.create.fields.stage') }}</label>
          <t-select v-model="form.stage" :options="stageOptions" :disabled="!canEdit || saving" />
        </div>
        <div class="customer-detail__field">
          <label class="customer-detail__label">{{ t('customer.create.fields.valueLevel') }}</label>
          <t-select v-model="form.valueLevel" :options="valueOptions" :disabled="!canEdit || saving" />
        </div>
        <div class="customer-detail__field">
          <label class="customer-detail__label">{{ t('customer.create.fields.amount') }}</label>
          <t-input v-model="form.amount" type="number" min="0" step="0.01" :disabled="!canEdit || saving" />
        </div>
        <div class="customer-detail__field">
          <label class="customer-detail__label">{{ t('customer.columns.lastFollowed') }}</label>
          <span>{{ formatTime(customer.last_followed_at) }}</span>
        </div>
        <div class="customer-detail__field">
          <label class="customer-detail__label">{{ t('customer.columns.nextFollow') }}</label>
          <span>{{ formatTime(customer.next_follow_at) }}</span>
        </div>
      </section>

      <div v-if="canEdit" class="customer-detail__actions">
        <t-button theme="primary" :loading="saving" :disabled="!dirty" @click="save">
          {{ t('customer.actions.save') }}
        </t-button>
      </div>

      <section class="customer-detail__section">
        <div class="customer-detail__section-header">
          <h3>{{ t('followUp.title') }}</h3>
          <t-button
            v-if="canCreateFollowUp"
            theme="primary"
            size="small"
            variant="outline"
            @click="openCreateFollowUp"
          >
            {{ t('followUp.add') }}
          </t-button>
        </div>

        <div v-if="followUpsLoading" class="loading-container">
          <t-loading :text="t('common.loading')" />
        </div>

        <t-alert v-else-if="followUpsError" theme="error" :message="followUpsError">
          <template #operation>
            <span role="button" tabindex="0" @click="loadFollowUps()" @keydown.enter="loadFollowUps()">{{
              t('common.retry')
            }}</span>
          </template>
        </t-alert>

        <t-empty v-else-if="followUps.length === 0" :title="t('followUp.empty')" :description="t('followUp.emptyHint')" />

        <ul v-else class="customer-detail__follow-ups">
          <li v-for="fu in followUps" :key="fu.id" class="customer-detail__follow-up">
            <p class="customer-detail__follow-up-result">{{ fu.result || '—' }}</p>
            <p v-if="fu.note" class="customer-detail__follow-up-note">{{ fu.note }}</p>
            <p class="customer-detail__follow-up-meta">
              <span>{{ t('followUp.columns.nextFollow') }}：{{ formatTime(fu.next_follow_at) }}</span>
              <span>{{ t('followUp.columns.createdAt') }}：{{ formatTime(fu.created_at) }}</span>
            </p>
            <div v-if="canModifyFollowUp(fu)" class="customer-detail__follow-up-actions">
              <t-button variant="text" size="small" @click="openEditFollowUp(fu)">{{
                t('common.edit')
              }}</t-button>
              <t-popconfirm
                :content="t('followUp.deleteConfirm')"
                @confirm="removeFollowUp(fu)"
              >
                <t-button variant="text" size="small" theme="danger">{{ t('common.delete') }}</t-button>
              </t-popconfirm>
            </div>
          </li>
        </ul>
      </section>

      <CreateFollowUpDialog
        v-model:visible="followUpDialogVisible"
        :customer-id="customer.id"
        :follow-up="editingFollowUp"
        @created="onFollowUpChanged"
        @updated="onFollowUpChanged"
      />
    </template>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  getCustomer,
  updateCustomer,
  CUSTOMER_STAGES,
  CUSTOMER_VALUE_LEVELS,
  type Customer,
  type CustomerStage,
  type CustomerValueLevel,
} from '@/api/customer'
import {
  listFollowUps,
  deleteFollowUp,
  type FollowUp,
  type FollowUpListItem,
} from '@/api/followUp'
import CreateFollowUpDialog from './CreateFollowUpDialog.vue'
import { useAuthStore } from '@/stores/auth'
import { customerStageTheme, customerValueTheme } from './customerListState'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const customer = ref<Customer | null>(null)
const loading = ref(false)
const loadError = ref('')
const saving = ref(false)

// Follow-up timeline (TASK-B2): newest first, server-paged.
const followUps = ref<FollowUpListItem[]>([])
const followUpsLoading = ref(false)
const followUpsError = ref('')
const followUpDialogVisible = ref(false)
const editingFollowUp = ref<FollowUp | null>(null)

const form = reactive({
  contactName: '',
  contactWay: '',
  stage: '' as CustomerStage | '',
  valueLevel: '' as CustomerValueLevel | '',
  amount: '',
})

const stageOptions = computed(() =>
  CUSTOMER_STAGES.map((value) => ({ value, label: t(`customer.status.${value}`) })),
)
const valueOptions = computed(() =>
  CUSTOMER_VALUE_LEVELS.map((value) => ({ value, label: t(`customer.valueLevel.${value}`) })),
)

// The server is the authority (owner or admin); this only decides whether to show the editor.
const canEdit = computed(
  () =>
    !!customer.value &&
    (customer.value.owner_id === authStore.currentUserId || authStore.hasRole('admin')),
)

// Any contributor may write a follow-up on a customer they can see;
// the server gates creation by role, not by ownership.
const canCreateFollowUp = computed(() => authStore.hasRole('contributor'))

// The server is the authority (author or admin); this only decides
// whether to show the buttons.
function canModifyFollowUp(fu: FollowUpListItem): boolean {
  return fu.author_id === authStore.currentUserId || authStore.hasRole('admin')
}

const dirty = computed(() => {
  if (!customer.value) return false
  return (
    form.contactName !== (customer.value.contact_name || '') ||
    form.contactWay !== (customer.value.contact_way || '') ||
    form.stage !== customer.value.stage ||
    form.valueLevel !== customer.value.value_level ||
    (form.amount.trim() === '' ? null : Number(form.amount)) !== customer.value.amount
  )
})

function fillForm(c: Customer) {
  form.contactName = c.contact_name || ''
  form.contactWay = c.contact_way || ''
  form.stage = c.stage
  form.valueLevel = c.value_level
  form.amount = c.amount === null || c.amount === undefined ? '' : String(c.amount)
}

function formatTime(value: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value, { hour12: false })
}

function goBack() {
  router.push({ name: 'customerList' })
}

async function load() {
  const id = String(route.params.customerId || '')
  if (!id) return
  loading.value = true
  try {
    const res = await getCustomer(id)
    customer.value = res.data
    fillForm(res.data)
    loadError.value = ''
    void loadFollowUps()
  } catch (e: any) {
    loadError.value = e?.message || t('customer.messages.loadDetailFailed')
  } finally {
    loading.value = false
  }
}

async function loadFollowUps() {
  const id = String(route.params.customerId || '')
  if (!id) return
  followUpsLoading.value = true
  try {
    const res = await listFollowUps(id, { page: 1, page_size: 20 })
    followUps.value = res.data
    followUpsError.value = ''
  } catch (e: any) {
    followUpsError.value = e?.message || t('followUp.messages.loadFailed')
  } finally {
    followUpsLoading.value = false
  }
}

function openCreateFollowUp() {
  editingFollowUp.value = null
  followUpDialogVisible.value = true
}

function openEditFollowUp(fu: FollowUpListItem) {
  editingFollowUp.value = {
    id: fu.id,
    customer_id: fu.customer_id,
    author_id: fu.author_id,
    result: fu.result,
    next_follow_at: fu.next_follow_at,
    note: fu.note,
    created_at: fu.created_at,
    updated_at: fu.updated_at,
  }
  followUpDialogVisible.value = true
}

// After a create or an update, reload the customer (its stamped
// follow-up dates) and the timeline.
function onFollowUpChanged() {
  void load()
}

async function removeFollowUp(fu: FollowUpListItem) {
  if (!customer.value) return
  try {
    await deleteFollowUp(customer.value.id, fu.id)
    MessagePlugin.success(t('followUp.messages.deleteSuccess'))
    void loadFollowUps()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('followUp.messages.deleteFailed'))
  }
}

async function save() {
  if (!customer.value || saving.value) return
  saving.value = true
  try {
    const res = await updateCustomer(customer.value.id, {
      contact_name: form.contactName.trim(),
      contact_way: form.contactWay.trim(),
      stage: form.stage || undefined,
      value_level: form.valueLevel || undefined,
      amount: form.amount.trim() === '' ? null : Number(form.amount),
    })
    customer.value = res.data
    fillForm(res.data)
    MessagePlugin.success(t('customer.messages.updateSuccess'))
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('customer.messages.updateFailed'))
  } finally {
    saving.value = false
  }
}

watch(
  () => route.params.customerId,
  () => void load(),
)

onMounted(() => {
  void load()
})
</script>
