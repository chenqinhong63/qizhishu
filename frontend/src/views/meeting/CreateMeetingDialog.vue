<template>
  <t-dialog
    :visible="visible"
    :header="t('meeting.create.title')"
    width="640px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <form class="meeting-create" novalidate @submit.prevent="submit">
      <div class="meeting-create__field">
        <label class="meeting-create__label">
          {{ t('meeting.create.fields.title') }}<span class="meeting-create__required" aria-hidden="true">*</span>
        </label>
        <t-input
          :aria-label="t('meeting.create.fields.title')"
          v-model="form.title"
          :placeholder="t('meeting.create.placeholders.title')"
          :status="has('titleRequired', 'titleTooLong') ? 'error' : 'default'"
          :disabled="submitting"
          autofocus
        />
        <p v-if="has('titleRequired')" class="meeting-create__error" role="alert">{{ t('meeting.create.titleRequired') }}</p>
        <p v-else-if="has('titleTooLong')" class="meeting-create__error" role="alert">
          {{ t('meeting.create.titleTooLong', { max: MEETING_LIMITS.title }) }}
        </p>
      </div>

      <div class="meeting-create__row">
        <div class="meeting-create__field">
          <label class="meeting-create__label">{{ t('meeting.create.fields.date') }}</label>
          <t-date-picker
            :aria-label="t('meeting.create.fields.date')"
            v-model="form.meetingDate"
            value-type="YYYY-MM-DD"
            format="YYYY-MM-DD"
            clearable
            class="meeting-create__full"
            :disabled="submitting"
          />
        </div>
        <div class="meeting-create__field">
          <label class="meeting-create__label">
            {{ t('meeting.create.fields.participants') }}
          </label>
          <t-tag-input
            :aria-label="t('meeting.create.fields.participants')"
            v-model="form.participants"
            :placeholder="t('meeting.create.placeholders.participants')"
            :max="MEETING_LIMITS.participants"
            clearable
            :disabled="submitting"
          />
        </div>
      </div>

      <div class="meeting-create__row meeting-create__row--three">
        <div class="meeting-create__field">
          <label class="meeting-create__label">{{ t('meeting.create.fields.project') }}</label>
          <t-input
            :aria-label="t('meeting.create.fields.project')"
            v-model="form.project"
            :placeholder="t('meeting.create.placeholders.project')"
            :status="has('projectTooLong') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('projectTooLong')" class="meeting-create__error" role="alert">
            {{ t('meeting.create.dimensionTooLong', { max: MEETING_LIMITS.dimension }) }}
          </p>
        </div>
        <div class="meeting-create__field">
          <label class="meeting-create__label">{{ t('meeting.create.fields.customer') }}</label>
          <t-input
            :aria-label="t('meeting.create.fields.customer')"
            v-model="form.customer"
            :placeholder="t('meeting.create.placeholders.customer')"
            :status="has('customerTooLong') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('customerTooLong')" class="meeting-create__error" role="alert">
            {{ t('meeting.create.dimensionTooLong', { max: MEETING_LIMITS.dimension }) }}
          </p>
        </div>
        <div class="meeting-create__field">
          <label class="meeting-create__label">{{ t('meeting.create.fields.department') }}</label>
          <t-input
            :aria-label="t('meeting.create.fields.department')"
            v-model="form.department"
            :placeholder="t('meeting.create.placeholders.department')"
            :status="has('departmentTooLong') ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="has('departmentTooLong')" class="meeting-create__error" role="alert">
            {{ t('meeting.create.dimensionTooLong', { max: MEETING_LIMITS.dimension }) }}
          </p>
        </div>
      </div>

      <div class="meeting-create__field">
        <div class="meeting-create__label-row">
          <label class="meeting-create__label">
            {{ t('meeting.create.fields.transcript') }}
          </label>
          <t-button variant="text" size="small" :disabled="submitting" @click="fileInput?.click()">
            <template #icon><t-icon name="upload" size="14px" /></template>
            {{ t('meeting.create.importFile') }}
          </t-button>
          <input
            ref="fileInput"
            class="meeting-create__file"
            type="file"
            accept=".txt,.md,.markdown,text/plain,text/markdown"
            tabindex="-1"
            aria-hidden="true"
            @change="onFileChosen"
          />
        </div>
        <t-textarea
          :aria-label="t('meeting.create.fields.transcript')"
          v-model="form.transcript"
          :placeholder="t('meeting.create.placeholders.transcript')"
          :autosize="{ minRows: 8, maxRows: 14 }"
          :status="has('transcriptTooLong') ? 'error' : 'default'"
          :disabled="submitting"
        />
        <div class="meeting-create__transcript-foot">
          <span class="meeting-create__hint">{{ t('meeting.create.importHint', { max: MEETING_LIMITS.transcript }) }}</span>
          <span class="meeting-create__count" :class="{ 'is-over': has('transcriptTooLong') }">
            {{ t('meeting.create.transcriptCount', { count: transcriptChars, max: MEETING_LIMITS.transcript }) }}
          </span>
        </div>
        <p v-if="has('transcriptTooLong')" class="meeting-create__error" role="alert">
          {{ t('meeting.create.transcriptTooLong', { max: MEETING_LIMITS.transcript }) }}
        </p>
      </div>
    </form>

    <template #footer>
      <t-button variant="outline" :disabled="submitting" @click="close">{{ t('common.cancel') }}</t-button>
      <t-button theme="primary" :loading="submitting" @click="submit">{{ t('meeting.create.submit') }}</t-button>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { createMeeting, MEETING_LIMITS, type Meeting } from '@/api/meeting'
import {
  countChars,
  createMeetingInputFromForm,
  isImportableTextFile,
  todayISODate,
  validateCreateMeetingForm,
  type CreateMeetingFormErrorCode,
  type CreateMeetingFormValues,
} from './meetingListState'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{
  'update:visible': [value: boolean]
  created: [meeting: Meeting]
}>()

const { t } = useI18n()

function emptyForm(): CreateMeetingFormValues {
  return {
    title: '',
    meetingDate: todayISODate(),
    project: '',
    customer: '',
    department: '',
    participants: [],
    transcript: '',
  }
}

const form = reactive<CreateMeetingFormValues>(emptyForm())
const errors = ref<CreateMeetingFormErrorCode[]>([])
const submitting = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)

const transcriptChars = computed(() => countChars(form.transcript))

function has(...codes: CreateMeetingFormErrorCode[]): boolean {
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
    if (errors.value.length) errors.value = validateCreateMeetingForm(form)
  },
  { deep: true },
)

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

async function submit() {
  if (submitting.value) return
  errors.value = validateCreateMeetingForm(form)
  if (errors.value.length) return
  submitting.value = true
  try {
    const res = await createMeeting(createMeetingInputFromForm(form))
    MessagePlugin.success(t('common.createSuccess'))
    submitting.value = false
    emit('update:visible', false)
    emit('created', res.data)
  } catch (e: any) {
    submitting.value = false
    MessagePlugin.error(e?.message || t('meeting.messages.createFailed'))
  }
}

async function onFileChosen(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  // Reset so choosing the same file twice still fires change.
  input.value = ''
  if (!file) return
  if (!isImportableTextFile(file.name)) {
    MessagePlugin.warning(t('meeting.create.fileNotText'))
    return
  }
  let text: string
  try {
    text = await file.text()
  } catch {
    MessagePlugin.error(t('meeting.create.fileReadFailed'))
    return
  }
  // Never discard what was already typed: append after it instead.
  const merged = form.transcript.trim() ? `${form.transcript.replace(/\s+$/, '')}\n${text}` : text
  if (countChars(merged) > MEETING_LIMITS.transcript) {
    MessagePlugin.warning(t('meeting.create.fileTooLong', { max: MEETING_LIMITS.transcript }))
    return
  }
  form.transcript = merged
}
</script>

<style scoped lang="less">
.meeting-create {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.meeting-create__row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

.meeting-create__row--three {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.meeting-create__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.meeting-create__full {
  width: 100%;
}

.meeting-create__label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.meeting-create__label {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-base);
  font-weight: 500;
  line-height: 20px;
}

.meeting-create__required {
  margin-left: 2px;
  color: var(--td-error-color);
}

.meeting-create__file {
  display: none;
}

.meeting-create__transcript-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm, 12px);
}

.meeting-create__count {
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;

  &.is-over {
    color: var(--td-error-color);
  }
}

.meeting-create__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
  line-height: 18px;
}

@media (max-width: 640px) {
  .meeting-create__row,
  .meeting-create__row--three {
    grid-template-columns: 1fr;
  }
}
</style>
