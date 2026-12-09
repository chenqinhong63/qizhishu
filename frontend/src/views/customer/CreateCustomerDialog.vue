<template>
  <t-dialog
    :visible="visible"
    :header="t('customer.create.title')"
    width="640px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <form class="customer-create" novalidate @submit.prevent="submit">
      <div class="customer-create__field">
        <label class="customer-create__label">
          {{ t('customer.create.fields.name') }}<span class="customer-create__required" aria-hidden="true">*</span>
        </label>
        <t-input
          :aria-label="t('customer.create.fields.name')"
          v-model="form.name"
          :placeholder="t('customer.create.placeholders.name')"
          :status="has('nameRequired', 'nameTooLong') ? 'error' : 'default'"
          :disabled="submitting"
          autofocus
        />
        <p v-if="has('nameRequired')" class="customer-create__error" role="alert">{{ t('customer.create.nameRequired') }}</p>
        <p v-else-if="has('nameTooLong')" class="customer-create__error" role="alert">
          {{ t('customer.create.nameTooLong', { max: CUSTOMER_LIMITS.name }) }}
        </p>
      </div>

      <div class="customer-create__row">
        <div class="customer-create__field">
          <label class="customer-create__label">{{ t('customer.create.fields.contactName') }}</label>
          <t-input
            :aria-label="t('customer.create.fields.contactName')"
            v-model="form.contactName"
            :placeholder="t('customer.create.placeholders.contactName')"
            :status="has('fieldTooLong') ? 'error' : 'default'"
            :disabled="submitting"
          />
        </div>
        <div class="customer-create__field">
          <label class="customer-create__label">{{ t('customer.create.fields.contactWay') }}</label>
          <t-input
            :aria-label="t('customer.create.fields.contactWay')"
            v-model="form.contactWay"
            :placeholder="t('customer.create.placeholders.contactWay')"
            :status="has('fieldTooLong') ? 'error' : 'default'"
            :disabled="submitting"
          />
        </div>
      </div>

      <div class="customer-create__row customer-create__row--three">
        <div class="customer-create__field">
          <label class="customer-create__label">{{ t('customer.create.fields.stage') }}</label>
          <t-select
            v-model="form.stage"
            :options="stageOptions"
            clearable
            :disabled="submitting"
          />
        </div>
        <div class="customer-create__field">
          <label class="customer-create__label">{{ t('customer.create.fields.valueLevel') }}</label>
          <t-select
            v-model="form.valueLevel"
            :options="valueOptions"
            clearable
            :disabled="submitting"
          />
        </div>
        <div class="customer-create__field">
          <label class="customer-create__label">{{ t('customer.create.fields.amount') }}</label>
          <t-input
            :aria-label="t('customer.create.fields.amount')"
            v-model="form.amount"
            type="number"
            min="0"
            step="0.01"
            :placeholder="t('customer.create.placeholders.amount')"
            :status="has('amountNegative') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('amountNegative')" class="customer-create__error" role="alert">{{ t('customer.create.amountNegative') }}</p>
          <p v-else-if="has('fieldTooLong')" class="customer-create__error" role="alert">
            {{ t('customer.create.fieldTooLong', { max: CUSTOMER_LIMITS.field }) }}
          </p>
        </div>
      </div>

      <div class="customer-create__actions">
        <t-button variant="outline" :disabled="submitting" @click="close">{{ t('common.cancel') }}</t-button>
        <t-button theme="primary" type="submit" :loading="submitting">{{ t('customer.create.submit') }}</t-button>
      </div>
    </form>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createCustomer,
  CUSTOMER_LIMITS,
  CUSTOMER_STAGES,
  CUSTOMER_VALUE_LEVELS,
  type Customer,
} from '@/api/customer'
import {
  validateCreateCustomerForm,
  type CreateCustomerError,
  type CreateCustomerForm,
} from './customerListState'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'created', customer: Customer): void
}>()

const { t } = useI18n()

const form = reactive<CreateCustomerForm>({
  name: '',
  contactName: '',
  contactWay: '',
  stage: '',
  valueLevel: '',
  amount: '',
})
const errors = ref<CreateCustomerError[]>([])
const submitting = ref(false)

const stageOptions = computed(() =>
  CUSTOMER_STAGES.map((value) => ({ value, label: t(`customer.status.${value}`) })),
)
const valueOptions = computed(() =>
  CUSTOMER_VALUE_LEVELS.map((value) => ({ value, label: t(`customer.valueLevel.${value}`) })),
)

function has(...names: CreateCustomerError[]): boolean {
  return names.some((name) => errors.value.includes(name))
}

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

async function submit() {
  errors.value = validateCreateCustomerForm(form)
  if (errors.value.length > 0) return
  submitting.value = true
  try {
    const res = await createCustomer({
      name: form.name.trim(),
      contact_name: form.contactName.trim() || undefined,
      contact_way: form.contactWay.trim() || undefined,
      stage: form.stage || undefined,
      value_level: form.valueLevel || undefined,
      amount: form.amount.trim() === '' ? undefined : Number(form.amount),
    })
    emit('created', res.data)
    emit('update:visible', false)
    Object.assign(form, { name: '', contactName: '', contactWay: '', stage: '', valueLevel: '', amount: '' })
    errors.value = []
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('customer.messages.createFailed'))
  } finally {
    submitting.value = false
  }
}
</script>
