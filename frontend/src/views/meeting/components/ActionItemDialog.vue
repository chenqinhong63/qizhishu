<template>
  <t-dialog
    :visible="visible"
    :header="item ? t('meeting.workbench.actionItems.editTitle') : t('meeting.workbench.actionItems.addTitle')"
    width="620px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <form class="item-form" novalidate @submit.prevent="submit">
      <div class="item-form__field">
        <label class="item-form__label">
          {{ t('meeting.workbench.actionItems.fields.title') }}<span class="item-form__required" aria-hidden="true">*</span>
        </label>
        <t-input
          v-model="form.title"
          :aria-label="t('meeting.workbench.actionItems.fields.title')"
          :placeholder="t('meeting.workbench.actionItems.placeholders.title')"
          :status="has('titleRequired', 'titleTooLong') ? 'error' : 'default'"
          :disabled="submitting"
        />
        <p v-if="has('titleRequired')" class="item-form__error" role="alert">{{ t('meeting.workbench.form.titleRequired') }}</p>
        <p v-else-if="has('titleTooLong')" class="item-form__error" role="alert">
          {{ t('meeting.workbench.form.textTooLong', { max: MEETING_TEXT_LIMIT }) }}
        </p>
      </div>

      <div class="item-form__field">
        <label class="item-form__label">{{ t('meeting.workbench.actionItems.fields.detail') }}</label>
        <t-textarea
          v-model="form.detail"
          :aria-label="t('meeting.workbench.actionItems.fields.detail')"
          :autosize="{ minRows: 2, maxRows: 6 }"
          :status="has('detailTooLong') ? 'error' : 'default'"
          :disabled="submitting"
        />
        <p v-if="has('detailTooLong')" class="item-form__error" role="alert">
          {{ t('meeting.workbench.form.textTooLong', { max: MEETING_TEXT_LIMIT }) }}
        </p>
      </div>

      <div class="item-form__row">
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.actionItems.fields.assignee') }}</label>
          <t-input
            v-model="form.assigneeName"
            :aria-label="t('meeting.workbench.actionItems.fields.assignee')"
            :placeholder="t('meeting.workbench.actionItems.placeholders.assignee')"
            :status="has('assigneeTooLong') ? 'error' : 'default'"
            :disabled="submitting"
          />
        </div>
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.actionItems.fields.dueDate') }}</label>
          <t-date-picker
            v-model="form.dueDate"
            value-type="YYYY-MM-DD"
            format="YYYY-MM-DD"
            clearable
            class="item-form__full"
            :aria-label="t('meeting.workbench.actionItems.fields.dueDate')"
            :disabled="submitting"
          />
        </div>
      </div>

      <div class="item-form__field">
        <label class="item-form__label">{{ t('meeting.workbench.actionItems.fields.dueDateRaw') }}</label>
        <t-input
          v-model="form.dueDateRaw"
          :aria-label="t('meeting.workbench.actionItems.fields.dueDateRaw')"
          :placeholder="t('meeting.workbench.actionItems.placeholders.dueDateRaw')"
          :status="has('assigneeTooLong') ? 'error' : 'default'"
          :disabled="submitting"
        />
        <p v-if="has('assigneeTooLong')" class="item-form__error" role="alert">
          {{ t('meeting.workbench.form.nameTooLong', { max: MEETING_NAME_LIMIT }) }}
        </p>
      </div>

      <div class="item-form__row">
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.actionItems.fields.priority') }}</label>
          <t-select
            v-model="form.priority"
            :options="levelOptions"
            :aria-label="t('meeting.workbench.actionItems.fields.priority')"
            :disabled="submitting"
          />
        </div>
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.actionItems.fields.status') }}</label>
          <t-select
            v-model="form.status"
            :options="statusOptions"
            :aria-label="t('meeting.workbench.actionItems.fields.status')"
            :disabled="submitting"
          />
        </div>
      </div>

      <fieldset class="item-form__group">
        <legend>{{ t('meeting.workbench.form.evidence') }}</legend>
        <div class="item-form__row">
          <div class="item-form__field">
            <label class="item-form__label">{{ t('meeting.workbench.form.lineStart') }}</label>
            <t-input
              v-model="form.evidenceStart"
              inputmode="numeric"
              :aria-label="t('meeting.workbench.form.lineStart')"
              :status="has('lineInvalid', 'lineOrder') ? 'error' : 'default'"
              :disabled="submitting"
            />
          </div>
          <div class="item-form__field">
            <label class="item-form__label">{{ t('meeting.workbench.form.lineEnd') }}</label>
            <t-input
              v-model="form.evidenceEnd"
              inputmode="numeric"
              :aria-label="t('meeting.workbench.form.lineEnd')"
              :status="has('lineInvalid', 'lineOrder') ? 'error' : 'default'"
              :disabled="submitting"
            />
          </div>
        </div>
        <p v-if="has('lineInvalid')" class="item-form__error" role="alert">{{ t('meeting.workbench.form.lineInvalid') }}</p>
        <p v-else-if="has('lineOrder')" class="item-form__error" role="alert">{{ t('meeting.workbench.form.lineOrder') }}</p>
        <t-textarea
          v-model="form.evidenceQuote"
          :aria-label="t('meeting.workbench.form.quote')"
          :placeholder="t('meeting.workbench.form.quote')"
          :autosize="{ minRows: 1, maxRows: 4 }"
          :disabled="submitting"
        />
      </fieldset>
    </form>

    <template #footer>
      <t-button variant="outline" :disabled="submitting" @click="close">{{ t('common.cancel') }}</t-button>
      <t-button theme="primary" :loading="submitting" @click="submit">{{ t('common.save') }}</t-button>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MeetingActionItem, MeetingActionItemInput } from '@/api/meeting'
import {
  ACTION_STATUSES,
  actionItemFormFrom,
  actionItemInputFromForm,
  emptyActionItemForm,
  MEETING_LEVELS,
  MEETING_NAME_LIMIT,
  MEETING_TEXT_LIMIT,
  validateActionItemForm,
  type ActionItemForm,
  type ItemFormError,
} from '../meetingWorkbenchState'

const props = defineProps<{
  visible: boolean
  item: MeetingActionItem | null
  /** Resolves true when the item was saved; false keeps the dialog open. */
  save: (id: string | null, input: MeetingActionItemInput) => Promise<boolean>
}>()

const emit = defineEmits<{ 'update:visible': [value: boolean] }>()

const { t } = useI18n()

const form = reactive<ActionItemForm>(emptyActionItemForm())
const errors = ref<ItemFormError[]>([])
const submitting = ref(false)

const levelOptions = computed(() =>
  MEETING_LEVELS.map((value) => ({ value, label: t(`meeting.workbench.level.${value}`) })),
)
const statusOptions = computed(() =>
  ACTION_STATUSES.map((value) => ({ value, label: t(`meeting.workbench.actionItems.status.${value}`) })),
)

function has(...codes: ItemFormError[]): boolean {
  return codes.some((c) => errors.value.includes(c))
}

watch(
  () => props.visible,
  (open) => {
    if (!open) return
    Object.assign(form, props.item ? actionItemFormFrom(props.item) : emptyActionItemForm())
    errors.value = []
    submitting.value = false
  },
)

watch(
  form,
  () => {
    if (errors.value.length) errors.value = validateActionItemForm(form)
  },
  { deep: true },
)

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

async function submit() {
  if (submitting.value) return
  errors.value = validateActionItemForm(form)
  if (errors.value.length) return
  submitting.value = true
  let ok = false
  try {
    ok = await props.save(props.item?.id ?? null, actionItemInputFromForm(form, props.item ?? undefined))
  } finally {
    submitting.value = false
  }
  if (ok) emit('update:visible', false)
}
</script>

<style scoped lang="less">
.item-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.item-form__row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.item-form__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.item-form__full {
  width: 100%;
}

.item-form__label {
  font-size: var(--app-text-base);
  font-weight: 500;
  line-height: 20px;
}

.item-form__required {
  margin-left: 2px;
  color: var(--td-error-color);
}

.item-form__group {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 8px 12px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);

  legend {
    padding: 0 6px;
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm, 12px);
  }
}

.item-form__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
}

@media (max-width: 640px) {
  .item-form__row {
    grid-template-columns: 1fr;
  }
}
</style>
