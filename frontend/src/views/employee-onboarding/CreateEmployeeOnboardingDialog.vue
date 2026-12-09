<template>
  <t-dialog
    :visible="visible"
    :header="mode === 'checklist' ? t('employee-onboarding.create.title') : t('employee-onboarding.create.itemTitle')"
    width="560px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <form class="onboarding-create" novalidate @submit.prevent="submit">
      <div class="onboarding-create__field">
        <label class="onboarding-create__label">
          {{ t('employee-onboarding.create.fields.employeeName') }}<span class="onboarding-create__required" aria-hidden="true">*</span>
        </label>
        <t-input
          :aria-label="t('employee-onboarding.create.fields.employeeName')"
          v-model="form.employeeName"
          :placeholder="t('employee-onboarding.create.placeholders.employeeName')"
          :status="has('employeeNameRequired') ? 'error' : 'default'"
          :disabled="submitting"
          autofocus
        />
        <p v-if="has('employeeNameRequired')" class="onboarding-create__error" role="alert">
          {{ t('employee-onboarding.create.employeeNameRequired') }}
        </p>
      </div>

      <div class="onboarding-create__row">
        <div class="onboarding-create__field">
          <label class="onboarding-create__label">
            {{ t('employee-onboarding.create.fields.joinDate') }}<span v-if="mode === 'checklist'" class="onboarding-create__required" aria-hidden="true">*</span>
          </label>
          <t-date-picker
            :aria-label="t('employee-onboarding.create.fields.joinDate')"
            v-model="form.joinDate"
            value-type="YYYY-MM-DD"
            format="YYYY-MM-DD"
            clearable
            class="onboarding-create__full"
            :disabled="submitting"
          />
          <p v-if="has('joinDateRequired')" class="onboarding-create__error" role="alert">
            {{ t('employee-onboarding.create.joinDateRequired') }}
          </p>
        </div>
        <div class="onboarding-create__field">
          <label class="onboarding-create__label">{{ t('employee-onboarding.create.fields.owner') }}</label>
          <t-input
            :aria-label="t('employee-onboarding.create.fields.owner')"
            v-model="form.owner"
            :placeholder="t('employee-onboarding.create.placeholders.owner')"
            :disabled="submitting"
          />
        </div>
      </div>

      <div v-if="mode === 'item'" class="onboarding-create__field">
        <label class="onboarding-create__label">
          {{ t('employee-onboarding.create.fields.item') }}<span class="onboarding-create__required" aria-hidden="true">*</span>
        </label>
        <t-input
          :aria-label="t('employee-onboarding.create.fields.item')"
          v-model="form.item"
          :placeholder="t('employee-onboarding.create.placeholders.item')"
          :status="has('itemRequired') ? 'error' : 'default'"
          :disabled="submitting"
        />
        <p v-if="has('itemRequired')" class="onboarding-create__error" role="alert">
          {{ t('employee-onboarding.create.itemRequired') }}
        </p>
      </div>

      <div v-if="mode === 'item'" class="onboarding-create__field">
        <label class="onboarding-create__label">{{ t('employee-onboarding.create.fields.dueDate') }}</label>
        <t-date-picker
          :aria-label="t('employee-onboarding.create.fields.dueDate')"
          v-model="form.dueDate"
          value-type="YYYY-MM-DD"
          format="YYYY-MM-DD"
          clearable
          class="onboarding-create__full"
          :disabled="submitting"
        />
      </div>

      <p v-if="mode === 'checklist'" class="onboarding-create__hint">
        {{ t('employee-onboarding.create.templateHint') }}
      </p>
    </form>

    <template #footer>
      <t-button variant="outline" :disabled="submitting" @click="close">{{ t('employee-onboarding.create.cancel') }}</t-button>
      <t-button theme="primary" :loading="submitting" @click="submit">
        {{ mode === 'checklist' ? t('employee-onboarding.create.submit') : t('employee-onboarding.create.submitItem') }}
      </t-button>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createEmployeeOnboardingChecklist,
  createEmployeeOnboardingTask,
  type OnboardingTask,
} from '@/api/employee-onboarding'
import {
  todayISODate,
  validateCreateOnboardingChecklistForm,
  validateCreateOnboardingTaskForm,
} from './employeeOnboardingListState'

const props = defineProps<{
  visible: boolean
  mode: 'checklist' | 'item'
}>()
const emit = defineEmits<{
  'update:visible': [value: boolean]
  created: [tasks: OnboardingTask[]]
}>()

const { t } = useI18n()

type FormErrorCode = 'employeeNameRequired' | 'joinDateRequired' | 'itemRequired'

function emptyForm() {
  return {
    employeeName: '',
    joinDate: todayISODate(),
    item: '',
    dueDate: '',
    owner: '',
  }
}

const form = reactive(emptyForm())
const errors = ref<FormErrorCode[]>([])
const submitting = ref(false)

function has(...codes: FormErrorCode[]): boolean {
  return codes.some((code) => errors.value.includes(code))
}

// Every time the dialog opens it starts from a clean form.
watch(
  () => props.visible,
  (open) => {
    if (!open) return
    Object.assign(form, emptyForm())
    errors.value = []
    submitting.value = false
  },
)

// Once an error was shown, keep it in sync as the user fixes the field.
watch(
  form,
  () => {
    if (!errors.value.length) return
    errors.value =
      props.mode === 'checklist'
        ? (validateCreateOnboardingChecklistForm(form) as FormErrorCode[])
        : (validateCreateOnboardingTaskForm(form) as FormErrorCode[])
  },
  { deep: true },
)

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

async function submit() {
  if (submitting.value) return
  errors.value =
    props.mode === 'checklist'
      ? (validateCreateOnboardingChecklistForm(form) as FormErrorCode[])
      : (validateCreateOnboardingTaskForm(form) as FormErrorCode[])
  if (errors.value.length) return
  submitting.value = true
  try {
    const owner = form.owner.trim() || undefined
    if (props.mode === 'checklist') {
      const res = await createEmployeeOnboardingChecklist({
        employee_name: form.employeeName.trim(),
        join_date: form.joinDate,
        owner_id: owner,
      })
      MessagePlugin.success(t('common.createSuccess'))
      submitting.value = false
      emit('update:visible', false)
      emit('created', res.data ?? [])
    } else {
      const res = await createEmployeeOnboardingTask({
        employee_name: form.employeeName.trim(),
        join_date: form.joinDate || undefined,
        item: form.item.trim(),
        owner_id: owner,
        due_date: form.dueDate || undefined,
      })
      MessagePlugin.success(t('common.createSuccess'))
      submitting.value = false
      emit('update:visible', false)
      emit('created', res.data ? [res.data] : [])
    }
  } catch (e: any) {
    submitting.value = false
    MessagePlugin.error(e?.message || t('employee-onboarding.messages.createFailed'))
  }
}
</script>

<style scoped lang="less">
.onboarding-create {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.onboarding-create__row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.onboarding-create__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.onboarding-create__full {
  width: 100%;
}

.onboarding-create__label {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-base);
  font-weight: 500;
  line-height: 20px;
}

.onboarding-create__required {
  margin-left: 2px;
  color: var(--td-error-color);
}

.onboarding-create__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
  line-height: 18px;
}

.onboarding-create__hint {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm, 12px);
  line-height: 18px;
}

@media (max-width: 640px) {
  .onboarding-create__row {
    grid-template-columns: 1fr;
  }
}
</style>
