<template>
  <section class="info" :aria-label="t('meeting.workbench.info.title')">
    <header class="info__head">
      <h3>{{ t('meeting.workbench.info.title') }}</h3>
      <t-button v-if="canEdit && !editing" variant="text" size="small" @click="startEdit">
        <template #icon><t-icon name="edit" size="14px" /></template>
        {{ t('common.edit') }}
      </t-button>
    </header>

    <dl v-if="!editing" class="info__list">
      <dt>{{ t('meeting.create.fields.date') }}</dt>
      <dd>{{ meeting.meeting_date || emptyText }}</dd>
      <dt>{{ t('meeting.create.fields.participants') }}</dt>
      <dd>
        <span v-if="meeting.participants.length" class="info__tags">
          <t-tag v-for="p in meeting.participants" :key="p" size="small" variant="light">{{ p }}</t-tag>
        </span>
        <template v-else>{{ emptyText }}</template>
      </dd>
      <dt>{{ t('meeting.create.fields.project') }}</dt>
      <dd>{{ meeting.project_name || emptyText }}</dd>
      <dt>{{ t('meeting.create.fields.customer') }}</dt>
      <dd>{{ meeting.customer_name || emptyText }}</dd>
      <dt>{{ t('meeting.create.fields.department') }}</dt>
      <dd>{{ meeting.department_name || emptyText }}</dd>
    </dl>

    <form v-else class="info__form" novalidate @submit.prevent="submit">
      <div class="info__field">
        <label class="info__label">{{ t('meeting.create.fields.title') }}<span class="info__required" aria-hidden="true">*</span></label>
        <t-input
          v-model="form.title"
          :aria-label="t('meeting.create.fields.title')"
          :status="has('titleRequired', 'titleTooLong') ? 'error' : 'default'"
          :disabled="saving"
        />
        <p v-if="has('titleRequired')" class="info__error" role="alert">{{ t('meeting.create.titleRequired') }}</p>
        <p v-else-if="has('titleTooLong')" class="info__error" role="alert">
          {{ t('meeting.create.titleTooLong', { max: MEETING_LIMITS.title }) }}
        </p>
      </div>
      <div class="info__field">
        <label class="info__label">{{ t('meeting.create.fields.date') }}</label>
        <t-date-picker
          v-model="form.meetingDate"
          value-type="YYYY-MM-DD"
          format="YYYY-MM-DD"
          clearable
          class="info__full"
          :aria-label="t('meeting.create.fields.date')"
          :disabled="saving"
        />
      </div>
      <div class="info__field">
        <label class="info__label">{{ t('meeting.create.fields.participants') }}</label>
        <t-tag-input
          v-model="form.participants"
          clearable
          :max="MEETING_LIMITS.participants"
          :placeholder="t('meeting.create.placeholders.participants')"
          :aria-label="t('meeting.create.fields.participants')"
          :disabled="saving"
        />
      </div>
      <div class="info__field">
        <label class="info__label">{{ t('meeting.create.fields.project') }}</label>
        <t-input v-model="form.project" :aria-label="t('meeting.create.fields.project')" :status="has('projectTooLong') ? 'error' : 'default'" :disabled="saving" />
      </div>
      <div class="info__field">
        <label class="info__label">{{ t('meeting.create.fields.customer') }}</label>
        <t-input v-model="form.customer" :aria-label="t('meeting.create.fields.customer')" :status="has('customerTooLong') ? 'error' : 'default'" :disabled="saving" />
      </div>
      <div class="info__field">
        <label class="info__label">{{ t('meeting.create.fields.department') }}</label>
        <t-input v-model="form.department" :aria-label="t('meeting.create.fields.department')" :status="has('departmentTooLong') ? 'error' : 'default'" :disabled="saving" />
      </div>
      <p v-if="has('projectTooLong', 'customerTooLong', 'departmentTooLong')" class="info__error" role="alert">
        {{ t('meeting.create.dimensionTooLong', { max: MEETING_LIMITS.dimension }) }}
      </p>
      <div class="info__actions">
        <t-button variant="outline" size="small" :disabled="saving" @click="cancel">{{ t('common.cancel') }}</t-button>
        <t-button theme="primary" size="small" :loading="saving" @click="submit">{{ t('common.save') }}</t-button>
      </div>
    </form>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MEETING_LIMITS, type Meeting, type UpdateMeetingInput } from '@/api/meeting'
import { countChars } from '../meetingListState'

type InfoError = 'titleRequired' | 'titleTooLong' | 'projectTooLong' | 'customerTooLong' | 'departmentTooLong'

const props = defineProps<{
  meeting: Pick<
    Meeting,
    'title' | 'meeting_date' | 'participants' | 'project_name' | 'customer_name' | 'department_name'
  >
  canEdit: boolean
  saving: boolean
}>()

const emit = defineEmits<{ save: [input: UpdateMeetingInput] }>()

const { t } = useI18n()

const editing = ref(false)
const errors = ref<InfoError[]>([])
const form = reactive({
  title: '',
  meetingDate: '',
  participants: [] as string[],
  project: '',
  customer: '',
  department: '',
})

const emptyText = computed(() => '—')

function has(...codes: InfoError[]): boolean {
  return codes.some((c) => errors.value.includes(c))
}

function validate(): InfoError[] {
  const out: InfoError[] = []
  const title = form.title.trim()
  if (!title) out.push('titleRequired')
  else if (countChars(title) > MEETING_LIMITS.title) out.push('titleTooLong')
  if (countChars(form.project.trim()) > MEETING_LIMITS.dimension) out.push('projectTooLong')
  if (countChars(form.customer.trim()) > MEETING_LIMITS.dimension) out.push('customerTooLong')
  if (countChars(form.department.trim()) > MEETING_LIMITS.dimension) out.push('departmentTooLong')
  return out
}

function startEdit() {
  const m = props.meeting
  form.title = m.title
  form.meetingDate = m.meeting_date ?? ''
  form.participants = [...m.participants]
  form.project = m.project_name
  form.customer = m.customer_name
  form.department = m.department_name
  errors.value = []
  editing.value = true
}

function cancel() {
  if (props.saving) return
  editing.value = false
}

function submit() {
  if (props.saving) return
  errors.value = validate()
  if (errors.value.length) return
  const input: UpdateMeetingInput = {
    title: form.title.trim(),
    project_name: form.project.trim(),
    customer_name: form.customer.trim(),
    department_name: form.department.trim(),
    participants: form.participants.map((p) => p.trim()).filter(Boolean),
  }
  // The date cannot be cleared through the API (a missing key means "keep"), so only send a real one.
  if (form.meetingDate) input.meeting_date = form.meetingDate
  emit('save', input)
}

function finishEdit() {
  editing.value = false
}

defineExpose({ finishEdit })
</script>

<style scoped lang="less">
.info {
  padding: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.info__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;

  h3 {
    margin: 0;
    font-size: var(--app-text-lg, 16px);
    font-weight: 600;
  }
}

.info__list {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 6px 14px;
  margin: 0;

  dt {
    color: var(--td-text-color-placeholder);
  }

  dd {
    margin: 0;
    min-width: 0;
    word-break: break-word;
  }
}

.info__tags {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 4px;
}

.info__form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.info__field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.info__full {
  width: 100%;
}

.info__label {
  font-size: var(--app-text-base);
  font-weight: 500;
}

.info__required {
  margin-left: 2px;
  color: var(--td-error-color);
}

.info__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
}

.info__actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
