<template>
  <section class="minutes">
    <header class="minutes__bar">
      <span v-if="!hasContent && !editing" class="minutes__muted">{{ t('meeting.workbench.minutes.empty') }}</span>
      <span v-else class="minutes__spacer" />
      <t-button v-if="canEdit && !editing" variant="outline" size="small" @click="startEdit">
        <template #icon><t-icon name="edit" size="14px" /></template>
        {{ t('meeting.workbench.minutes.edit') }}
      </t-button>
    </header>

    <!-- Read-only view -->
    <template v-if="!editing">
      <div class="minutes__block">
        <h4>{{ t('meeting.workbench.minutes.summary') }}</h4>
        <p v-if="summary.trim()" class="minutes__text">{{ summary }}</p>
        <p v-else class="minutes__muted">{{ t('meeting.workbench.minutes.summaryEmpty') }}</p>
      </div>

      <div class="minutes__block">
        <h4>{{ t('meeting.workbench.minutes.discussions') }} <span class="minutes__count">{{ discussions.length }}</span></h4>
        <p v-if="discussions.length === 0" class="minutes__muted">{{ t('meeting.workbench.minutes.noDiscussions') }}</p>
        <article v-for="(d, i) in discussions" :key="`d-${i}`" class="minutes__card">
          <div class="minutes__card-head">
            <strong>{{ d.topic }}</strong>
            <EvidenceButton :source="d" :total-lines="totalLines" @view="emit('evidence', $event)" />
          </div>
          <ul v-if="d.points.length" class="minutes__points">
            <li v-for="(p, j) in d.points" :key="j">{{ p }}</li>
          </ul>
        </article>
      </div>

      <div class="minutes__block">
        <h4>{{ t('meeting.workbench.minutes.conclusions') }} <span class="minutes__count">{{ conclusions.length }}</span></h4>
        <p v-if="conclusions.length === 0" class="minutes__muted">{{ t('meeting.workbench.minutes.noConclusions') }}</p>
        <article
          v-for="c in conclusions"
          :key="c.id"
          class="minutes__card"
          :class="{ 'is-conflict': c.has_conflict }"
        >
          <div class="minutes__card-head">
            <t-tag v-if="c.has_conflict" size="small" theme="warning" variant="light">
              {{ t('meeting.workbench.minutes.conflictBadge') }}
            </t-tag>
            <span class="minutes__content">{{ c.content }}</span>
            <EvidenceButton :source="c" :total-lines="totalLines" @view="emit('evidence', $event)" />
          </div>
          <p v-if="c.has_conflict && c.conflict_note" class="minutes__conflict">{{ c.conflict_note }}</p>
        </article>
      </div>
    </template>

    <!-- Edit form -->
    <form v-else class="minutes__form" novalidate @submit.prevent="submit">
      <div class="minutes__field">
        <label class="minutes__label">{{ t('meeting.workbench.minutes.summary') }}</label>
        <t-textarea
          v-model="form.summary"
          :aria-label="t('meeting.workbench.minutes.summary')"
          :autosize="{ minRows: 3, maxRows: 10 }"
          :disabled="saving"
        />
      </div>

      <div class="minutes__field">
        <div class="minutes__label-row">
          <label class="minutes__label">{{ t('meeting.workbench.minutes.discussions') }}</label>
          <t-button variant="text" size="small" :disabled="saving" @click="form.discussions.push(emptyDiscussionDraft())">
            <template #icon><t-icon name="add" size="14px" /></template>
            {{ t('meeting.workbench.minutes.addDiscussion') }}
          </t-button>
        </div>
        <div v-for="(d, i) in form.discussions" :key="`fd-${i}`" class="minutes__edit-card">
          <div class="minutes__edit-row">
            <t-input
              v-model="d.topic"
              :aria-label="t('meeting.workbench.minutes.topic')"
              :placeholder="t('meeting.workbench.minutes.topicPlaceholder')"
              :disabled="saving"
            />
            <t-button
              variant="text"
              theme="danger"
              size="small"
              :disabled="saving"
              :aria-label="t('meeting.workbench.minutes.remove')"
              @click="form.discussions.splice(i, 1)"
            >
              <template #icon><t-icon name="delete" size="14px" /></template>
            </t-button>
          </div>
          <t-textarea
            v-model="d.pointsText"
            :aria-label="t('meeting.workbench.minutes.points')"
            :placeholder="t('meeting.workbench.minutes.pointsPlaceholder')"
            :autosize="{ minRows: 2, maxRows: 8 }"
            :disabled="saving"
          />
        </div>
      </div>

      <div class="minutes__field">
        <div class="minutes__label-row">
          <label class="minutes__label">{{ t('meeting.workbench.minutes.conclusions') }}</label>
          <t-button variant="text" size="small" :disabled="saving" @click="form.conclusions.push(emptyConclusionDraft())">
            <template #icon><t-icon name="add" size="14px" /></template>
            {{ t('meeting.workbench.minutes.addConclusion') }}
          </t-button>
        </div>
        <div v-for="(c, i) in form.conclusions" :key="`fc-${i}`" class="minutes__edit-card">
          <div class="minutes__edit-row">
            <t-textarea
              v-model="c.content"
              :aria-label="t('meeting.workbench.minutes.conclusion')"
              :placeholder="t('meeting.workbench.minutes.conclusionPlaceholder')"
              :autosize="{ minRows: 1, maxRows: 6 }"
              :disabled="saving"
            />
            <t-button
              variant="text"
              theme="danger"
              size="small"
              :disabled="saving"
              :aria-label="t('meeting.workbench.minutes.remove')"
              @click="form.conclusions.splice(i, 1)"
            >
              <template #icon><t-icon name="delete" size="14px" /></template>
            </t-button>
          </div>
          <t-checkbox v-model="c.hasConflict" :disabled="saving">{{ t('meeting.workbench.minutes.hasConflict') }}</t-checkbox>
          <t-textarea
            v-if="c.hasConflict"
            v-model="c.conflictNote"
            :aria-label="t('meeting.workbench.minutes.conflictNote')"
            :placeholder="t('meeting.workbench.minutes.conflictNote')"
            :autosize="{ minRows: 1, maxRows: 5 }"
            :disabled="saving"
          />
        </div>
      </div>

      <p v-for="code in errors" :key="code" class="minutes__error" role="alert">
        {{ t(`meeting.workbench.minutes.errors.${code}`, { max: MEETING_TEXT_LIMIT }) }}
      </p>

      <div class="minutes__actions">
        <t-button variant="outline" size="small" :disabled="saving" @click="cancel">{{ t('common.cancel') }}</t-button>
        <t-button theme="primary" size="small" :loading="saving" :disabled="!dirty" @click="submit">
          {{ t('common.save') }}
        </t-button>
      </div>
    </form>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MeetingConclusion, MeetingDiscussion } from '@/api/meeting'
import EvidenceButton from './EvidenceButton.vue'
import {
  emptyConclusionDraft,
  emptyDiscussionDraft,
  MEETING_TEXT_LIMIT,
  minutesFormChanged,
  minutesFormFrom,
  minutesInputFromForm,
  validateMinutesForm,
  type EvidenceRef,
  type MinutesForm,
  type MinutesFormError,
} from '../meetingWorkbenchState'

const props = defineProps<{
  summary: string
  discussions: MeetingDiscussion[]
  conclusions: MeetingConclusion[]
  totalLines: number
  canEdit: boolean
  saving: boolean
}>()

const emit = defineEmits<{
  evidence: [evidence: EvidenceRef]
  save: [input: ReturnType<typeof minutesInputFromForm>]
}>()

const { t } = useI18n()

const editing = ref(false)
const errors = ref<MinutesFormError[]>([])
const form = reactive<MinutesForm>({ summary: '', discussions: [], conclusions: [] })

const source = computed(() => ({
  summary: props.summary,
  discussions: props.discussions,
  conclusions: props.conclusions,
}))

const hasContent = computed(
  () => props.summary.trim() !== '' || props.discussions.length > 0 || props.conclusions.length > 0,
)
const dirty = computed(() => minutesFormChanged(form, source.value))

function startEdit() {
  Object.assign(form, minutesFormFrom(source.value))
  errors.value = []
  editing.value = true
}

function cancel() {
  if (props.saving) return
  editing.value = false
}

function submit() {
  if (props.saving) return
  errors.value = validateMinutesForm(form)
  if (errors.value.length) return
  emit('save', minutesInputFromForm(form))
}

function finishEdit() {
  editing.value = false
}

// The meeting was locked or regenerated underneath the editor: drop the draft.
watch(
  () => props.canEdit,
  (can) => {
    if (!can) editing.value = false
  },
)

defineExpose({ finishEdit })
</script>

<style scoped lang="less">
.minutes {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.minutes__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.minutes__spacer {
  flex: 1;
}

.minutes__block h4,
.minutes__label {
  margin: 0 0 8px;
  font-size: var(--app-text-base);
  font-weight: 600;
}

.minutes__count {
  margin-left: 4px;
  color: var(--td-text-color-placeholder);
  font-weight: 400;
}

.minutes__text {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  line-height: 22px;
}

.minutes__muted {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-base);
}

.minutes__card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-bottom: 8px;
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);

  &.is-conflict {
    border-color: var(--td-warning-color-4, #f0b86b);
    background: var(--td-warning-color-1, #fff8ec);
  }
}

.minutes__card-head {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 8px;

  strong,
  .minutes__content {
    flex: 1;
    min-width: 0;
    word-break: break-word;
    white-space: pre-wrap;
  }
}

.minutes__points {
  margin: 0;
  padding-left: 20px;
  color: var(--td-text-color-secondary);
  line-height: 22px;
  word-break: break-word;
}

.minutes__conflict {
  margin: 0;
  color: var(--td-warning-color);
  font-size: var(--app-text-sm, 12px);
  white-space: pre-wrap;
}

.minutes__form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.minutes__field {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.minutes__label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;

  .minutes__label {
    margin: 0;
  }
}

.minutes__edit-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
}

.minutes__edit-row {
  display: flex;
  align-items: flex-start;
  gap: 6px;
}

.minutes__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
}

.minutes__actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
