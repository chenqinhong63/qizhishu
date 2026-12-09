<template>
  <t-dialog
    :visible="visible"
    :header="editing ? t('contract.create.editTitle') : t('contract.create.title')"
    width="640px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <form class="contract-create" novalidate @submit.prevent="submit">
      <div class="contract-create__field">
        <label class="contract-create__label">
          {{ t('contract.create.fields.name') }}<span class="contract-create__required" aria-hidden="true">*</span>
        </label>
        <t-input
          :aria-label="t('contract.create.fields.name')"
          v-model="form.name"
          :placeholder="t('contract.create.placeholders.name')"
          :status="has('nameRequired') ? 'error' : 'default'"
          :disabled="submitting"
          autofocus
        />
        <p v-if="has('nameRequired')" class="contract-create__error" role="alert">{{ t('contract.create.nameRequired') }}</p>
      </div>

      <div class="contract-create__row">
        <div class="contract-create__field">
          <label class="contract-create__label">
            {{ t('contract.create.fields.counterparty') }}<span class="contract-create__required" aria-hidden="true">*</span>
          </label>
          <t-input
            :aria-label="t('contract.create.fields.counterparty')"
            v-model="form.counterparty"
            :placeholder="t('contract.create.placeholders.counterparty')"
            :status="has('counterpartyRequired') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('counterpartyRequired')" class="contract-create__error" role="alert">{{ t('contract.create.counterpartyRequired') }}</p>
        </div>
        <div class="contract-create__field">
          <label class="contract-create__label">{{ t('contract.create.fields.amount') }}</label>
          <t-input
            :aria-label="t('contract.create.fields.amount')"
            v-model="form.amount"
            :placeholder="t('contract.create.placeholders.amount')"
            :status="has('amountInvalid') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('amountInvalid')" class="contract-create__error" role="alert">{{ t('contract.create.amountInvalid') }}</p>
        </div>
      </div>

      <div class="contract-create__row">
        <div class="contract-create__field">
          <label class="contract-create__label">{{ t('contract.create.fields.startDate') }}</label>
          <t-date-picker
            :aria-label="t('contract.create.fields.startDate')"
            v-model="form.startDate"
            value-type="YYYY-MM-DD"
            format="YYYY-MM-DD"
            clearable
            class="contract-create__full"
            :disabled="submitting"
          />
        </div>
        <div class="contract-create__field">
          <label class="contract-create__label">
            {{ t('contract.create.fields.endDate') }}<span class="contract-create__required" aria-hidden="true">*</span>
          </label>
          <t-date-picker
            :aria-label="t('contract.create.fields.endDate')"
            v-model="form.endDate"
            value-type="YYYY-MM-DD"
            format="YYYY-MM-DD"
            clearable
            class="contract-create__full"
            :status="has('endDateRequired', 'endDateInvalid') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('endDateRequired')" class="contract-create__error" role="alert">{{ t('contract.create.endDateRequired') }}</p>
          <p v-else-if="has('endDateInvalid')" class="contract-create__error" role="alert">{{ t('contract.create.endDateInvalid') }}</p>
        </div>
      </div>

      <div class="contract-create__row">
        <div class="contract-create__field">
          <label class="contract-create__label">{{ t('contract.create.fields.status') }}</label>
          <t-select
            :aria-label="t('contract.create.fields.status')"
            v-model="form.status"
            :options="statusOptions"
            :disabled="submitting"
          />
        </div>
        <div class="contract-create__field">
          <label class="contract-create__label">{{ t('contract.create.fields.ownerId') }}</label>
          <t-input
            :aria-label="t('contract.create.fields.ownerId')"
            v-model="form.ownerId"
            :placeholder="t('contract.create.placeholders.ownerId')"
            :disabled="submitting"
          />
        </div>
      </div>

      <div class="contract-create__row">
        <div class="contract-create__field">
          <label class="contract-create__label">{{ t('contract.create.fields.customerId') }}</label>
          <t-input
            :aria-label="t('contract.create.fields.customerId')"
            v-model="form.customerId"
            :placeholder="t('contract.create.placeholders.customerId')"
            :disabled="submitting"
          />
        </div>
        <div class="contract-create__field">
          <label class="contract-create__label">{{ t('contract.create.fields.fileId') }}</label>
          <t-input
            :aria-label="t('contract.create.fields.fileId')"
            v-model="form.fileId"
            :placeholder="t('contract.create.placeholders.fileId')"
            :disabled="submitting"
          />
        </div>
      </div>
    </form>

    <template #footer>
      <t-button variant="outline" :disabled="submitting" @click="close">{{ t('common.cancel') }}</t-button>
      <t-button theme="primary" :loading="submitting" @click="submit">{{ t('contract.create.submit') }}</t-button>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createContract,
  updateContract,
  CONTRACT_STATUSES,
  type Contract,
} from '@/api/contract'
import {
  createContractInputFromForm,
  todayISODate,
  validateCreateContractForm,
  type CreateContractFormErrorCode,
  type CreateContractFormValues,
} from './contractListState'

const props = defineProps<{ visible: boolean; contract?: Contract | null }>()
const emit = defineEmits<{
  'update:visible': [value: boolean]
  created: [contract: Contract]
  updated: [contract: Contract]
}>()

const { t } = useI18n()

const editing = computed(() => Boolean(props.contract))

function emptyForm(): CreateContractFormValues {
  return {
    name: '',
    counterparty: '',
    customerId: '',
    amount: '',
    startDate: todayISODate(),
    endDate: '',
    ownerId: '',
    status: 'active',
    fileId: '',
  }
}

function formFromContract(c: Contract): CreateContractFormValues {
  return {
    name: c.name,
    counterparty: c.counterparty,
    customerId: c.customer_id ?? '',
    amount: c.amount === null || c.amount === undefined ? '' : String(c.amount),
    startDate: c.start_date ?? '',
    endDate: c.end_date ?? '',
    ownerId: c.owner_id,
    status: c.status,
    fileId: c.file_id ?? '',
  }
}

const form = reactive<CreateContractFormValues>(emptyForm())
const errors = ref<CreateContractFormErrorCode[]>([])
const submitting = ref(false)

const statusOptions = computed(() =>
  CONTRACT_STATUSES.map((value) => ({ value, label: t(`contract.status.${value}`) })),
)

function has(...codes: CreateContractFormErrorCode[]): boolean {
  return codes.some((code) => errors.value.includes(code))
}

// Every time the dialog opens it starts from a clean form, or from the
// contract being edited.
watch(
  () => props.visible,
  (open) => {
    if (!open) return
    Object.assign(form, props.contract ? formFromContract(props.contract) : emptyForm())
    errors.value = []
  },
)

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

async function submit() {
  if (submitting.value) return
  errors.value = validateCreateContractForm(form)
  if (errors.value.length > 0) return
  submitting.value = true
  try {
    const input = createContractInputFromForm(form)
    if (props.contract) {
      const res = await updateContract(props.contract.id, input)
      MessagePlugin.success(t('contract.messages.updateSuccess'))
      emit('updated', res.data)
    } else {
      const res = await createContract(input)
      MessagePlugin.success(t('contract.messages.createSuccess'))
      emit('created', res.data)
    }
    emit('update:visible', false)
  } catch (e: any) {
    MessagePlugin.error(e?.message || t(props.contract ? 'contract.messages.updateFailed' : 'contract.messages.createFailed'))
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped lang="less">
.contract-create {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.contract-create__row {
  display: flex;
  gap: 12px;
}

.contract-create__row .contract-create__field {
  flex: 1;
  min-width: 0;
}

.contract-create__field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.contract-create__label {
  font-size: var(--app-text-base);
  color: var(--td-text-color-primary);
}

.contract-create__required {
  color: var(--td-error-color);
  margin-left: 2px;
}

.contract-create__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
}

.contract-create__full {
  width: 100%;
}
</style>
