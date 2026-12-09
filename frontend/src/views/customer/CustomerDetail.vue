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
        <p class="customer-detail__hint">{{ t('customer.detail.followupsComing') }}</p>
      </section>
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
  } catch (e: any) {
    loadError.value = e?.message || t('customer.messages.loadDetailFailed')
  } finally {
    loading.value = false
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
