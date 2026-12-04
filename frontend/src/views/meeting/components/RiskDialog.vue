<template>
  <t-dialog
    :visible="visible"
    :header="risk ? t('meeting.workbench.risks.editTitle') : t('meeting.workbench.risks.addTitle')"
    width="620px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <form class="item-form" novalidate @submit.prevent="submit">
      <div class="item-form__row">
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.risks.fields.kind') }}</label>
          <t-select
            v-model="form.kind"
            :options="kindOptions"
            :aria-label="t('meeting.workbench.risks.fields.kind')"
            :disabled="submitting"
          />
        </div>
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.risks.fields.severity') }}</label>
          <t-select
            v-model="form.severity"
            :options="levelOptions"
            :aria-label="t('meeting.workbench.risks.fields.severity')"
            :disabled="submitting"
          />
        </div>
      </div>

      <div class="item-form__field">
        <label class="item-form__label">
          {{ t('meeting.workbench.risks.fields.title') }}<span class="item-form__required" aria-hidden="true">*</span>
        </label>
        <t-input
          v-model="form.title"
          :aria-label="t('meeting.workbench.risks.fields.title')"
          :placeholder="t('meeting.workbench.risks.placeholders.title')"
          :status="has('titleRequired', 'titleTooLong') ? 'error' : 'default'"
          :disabled="submitting"
        />
        <p v-if="has('titleRequired')" class="item-form__error" role="alert">{{ t('meeting.workbench.form.titleRequired') }}</p>
        <p v-else-if="has('titleTooLong')" class="item-form__error" role="alert">
          {{ t('meeting.workbench.form.titleTooLong', { max: MEETING_TITLE_LIMIT }) }}
        </p>
      </div>

      <div class="item-form__field">
        <label class="item-form__label">{{ t('meeting.workbench.risks.fields.description') }}</label>
        <t-textarea
          v-model="form.description"
          :aria-label="t('meeting.workbench.risks.fields.description')"
          :autosize="{ minRows: 2, maxRows: 6 }"
          :disabled="submitting"
        />
      </div>
      <div class="item-form__field">
        <label class="item-form__label">{{ t('meeting.workbench.risks.fields.impact') }}</label>
        <t-textarea
          v-model="form.impact"
          :aria-label="t('meeting.workbench.risks.fields.impact')"
          :autosize="{ minRows: 1, maxRows: 5 }"
          :disabled="submitting"
        />
      </div>
      <div class="item-form__field">
        <label class="item-form__label">{{ t('meeting.workbench.risks.fields.mitigation') }}</label>
        <t-textarea
          v-model="form.mitigation"
          :aria-label="t('meeting.workbench.risks.fields.mitigation')"
          :autosize="{ minRows: 1, maxRows: 5 }"
          :disabled="submitting"
        />
        <p v-if="has('descriptionTooLong')" class="item-form__error" role="alert">
          {{ t('meeting.workbench.form.textTooLong', { max: MEETING_TEXT_LIMIT }) }}
        </p>
      </div>

      <div class="item-form__row">
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.risks.fields.owner') }}</label>
          <t-input
            v-model="form.ownerName"
            :aria-label="t('meeting.workbench.risks.fields.owner')"
            :status="has('assigneeTooLong') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('assigneeTooLong')" class="item-form__error" role="alert">
            {{ t('meeting.workbench.form.nameTooLong', { max: MEETING_NAME_LIMIT }) }}
          </p>
        </div>
        <div class="item-form__field">
          <label class="item-form__label">{{ t('meeting.workbench.risks.fields.status') }}</label>
          <t-select
            v-model="form.status"
            :options="statusOptions"
            :aria-label="t('meeting.workbench.risks.fields.status')"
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
import type { MeetingRisk, MeetingRiskInput, MeetingRiskKind } from '@/api/meeting'
import {
  emptyRiskForm,
  MEETING_LEVELS,
  MEETING_NAME_LIMIT,
  MEETING_TEXT_LIMIT,
  MEETING_TITLE_LIMIT,
  RISK_KINDS,
  RISK_STATUSES,
  riskFormFrom,
  riskInputFromForm,
  validateRiskForm,
  type ItemFormError,
  type RiskForm,
} from '../meetingWorkbenchState'

const props = defineProps<{
  visible: boolean
  risk: MeetingRisk | null
  /** The kind a new entry starts with (the section whose "add" was pressed). */
  defaultKind: MeetingRiskKind
  save: (id: string | null, input: MeetingRiskInput) => Promise<boolean>
}>()

const emit = defineEmits<{ 'update:visible': [value: boolean] }>()

const { t } = useI18n()

const form = reactive<RiskForm>(emptyRiskForm())
const errors = ref<ItemFormError[]>([])
const submitting = ref(false)

const kindOptions = computed(() =>
  RISK_KINDS.map((value) => ({ value, label: t(`meeting.workbench.risks.kinds.${value}`) })),
)
const levelOptions = computed(() =>
  MEETING_LEVELS.map((value) => ({ value, label: t(`meeting.workbench.level.${value}`) })),
)
const statusOptions = computed(() =>
  RISK_STATUSES.map((value) => ({ value, label: t(`meeting.workbench.risks.status.${value}`) })),
)

function has(...codes: ItemFormError[]): boolean {
  return codes.some((c) => errors.value.includes(c))
}

watch(
  () => props.visible,
  (open) => {
    if (!open) return
    Object.assign(form, props.risk ? riskFormFrom(props.risk) : emptyRiskForm(props.defaultKind))
    errors.value = []
    submitting.value = false
  },
)

watch(
  form,
  () => {
    if (errors.value.length) errors.value = validateRiskForm(form)
  },
  { deep: true },
)

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

async function submit() {
  if (submitting.value) return
  errors.value = validateRiskForm(form)
  if (errors.value.length) return
  submitting.value = true
  let ok = false
  try {
    ok = await props.save(props.risk?.id ?? null, riskInputFromForm(form))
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
