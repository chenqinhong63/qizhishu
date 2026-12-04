<template>
  <section class="transcript" :aria-label="t('meeting.workbench.transcript.title')">
    <header class="transcript__head">
      <h3>{{ t('meeting.workbench.transcript.title') }}</h3>
      <span class="transcript__stat">
        {{ t('meeting.workbench.transcript.lines', { count: lines.length }) }} ·
        {{ t('meeting.workbench.transcript.chars', { count: chars }) }}
      </span>
      <t-button v-if="canEdit && !editing" variant="text" size="small" class="transcript__edit" @click="startEdit">
        <template #icon><t-icon name="edit" size="14px" /></template>
        {{ t('common.edit') }}
      </t-button>
    </header>

    <div v-if="highlight && !editing" class="transcript__evidence" role="status">
      <div class="transcript__evidence-head">
        <t-icon name="location" size="14px" />
        <strong>{{ evidenceLabel }}</strong>
        <button type="button" class="transcript__clear" @click="emit('clear')">
          {{ t('meeting.workbench.transcript.clearHighlight') }}
        </button>
      </div>
      <p v-if="highlight.quote" class="transcript__quote">“{{ highlight.quote }}”</p>
    </div>

    <template v-if="editing">
      <t-textarea
        v-model="draft"
        class="transcript__textarea"
        :aria-label="t('meeting.workbench.transcript.title')"
        :placeholder="t('meeting.workbench.transcript.placeholder')"
        :autosize="{ minRows: 12, maxRows: 28 }"
        :status="tooLong ? 'error' : 'default'"
        :disabled="saving"
      />
      <div class="transcript__foot">
        <span class="transcript__hint">{{ t('meeting.workbench.transcript.staleHint') }}</span>
        <span class="transcript__count" :class="{ 'is-over': tooLong }">
          {{ t('meeting.create.transcriptCount', { count: draftChars, max: MEETING_LIMITS.transcript }) }}
        </span>
      </div>
      <p v-if="tooLong" class="transcript__error" role="alert">
        {{ t('meeting.create.transcriptTooLong', { max: MEETING_LIMITS.transcript }) }}
      </p>
      <div class="transcript__actions">
        <t-button variant="outline" size="small" :disabled="saving" @click="cancelEdit">{{ t('common.cancel') }}</t-button>
        <t-button theme="primary" size="small" :loading="saving" :disabled="tooLong || !changed" @click="submit">
          {{ t('common.save') }}
        </t-button>
      </div>
    </template>

    <div v-else-if="!transcript.trim()" class="transcript__empty">
      <t-empty :description="t('meeting.workbench.transcript.empty')" />
    </div>

    <div v-else ref="scroller" class="transcript__body" tabindex="0" :aria-label="t('meeting.workbench.transcript.title')">
      <div
        v-for="(line, index) in lines"
        :key="index"
        class="transcript__line"
        :class="{ 'is-hit': evidenceCovers(highlight, index + 1), 'is-blank': line === '' }"
        :data-line="index + 1"
      >
        <span class="transcript__no" aria-hidden="true">{{ index + 1 }}</span>
        <span class="transcript__text">{{ line }}</span>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MEETING_LIMITS } from '@/api/meeting'
import { countChars } from '../meetingListState'
import { evidenceCovers, splitTranscriptLines, type EvidenceRef } from '../meetingWorkbenchState'

const props = defineProps<{
  transcript: string
  highlight: EvidenceRef | null
  canEdit: boolean
  saving: boolean
}>()

const emit = defineEmits<{
  save: [text: string]
  clear: []
}>()

const { t } = useI18n()

const lines = computed(() => splitTranscriptLines(props.transcript))
const chars = computed(() => countChars(props.transcript))

const editing = ref(false)
const draft = ref('')
const draftChars = computed(() => countChars(draft.value))
const tooLong = computed(() => draftChars.value > MEETING_LIMITS.transcript)
const changed = computed(() => draft.value !== props.transcript)

const scroller = ref<HTMLElement | null>(null)

const evidenceLabel = computed(() => {
  const h = props.highlight
  if (!h) return ''
  return h.end > h.start
    ? t('meeting.workbench.evidence.lines', { start: h.start, end: h.end })
    : t('meeting.workbench.evidence.line', { line: h.start })
})

function startEdit() {
  draft.value = props.transcript
  editing.value = true
}

function cancelEdit() {
  if (props.saving) return
  editing.value = false
}

function submit() {
  if (tooLong.value || props.saving) return
  emit('save', draft.value)
}

// The parent closes the editor once the save went through.
function finishEdit() {
  editing.value = false
}

// Scroll the first cited line into the middle of the pane. Refires for the same
// range too (a new object each click), so clicking "view evidence" again re-centres.
watch(
  () => props.highlight,
  async (h) => {
    if (!h) return
    await nextTick()
    const el = scroller.value?.querySelector<HTMLElement>(`[data-line="${h.start}"]`)
    el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  },
)

// A save from outside (or a regenerate) replaced the transcript: leave edit mode.
watch(
  () => props.transcript,
  () => {
    if (editing.value && !props.saving) editing.value = false
  },
)

defineExpose({ finishEdit })
</script>

<style scoped lang="less">
.transcript {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 0;
  height: 100%;
  padding: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.transcript__head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;

  h3 {
    margin: 0;
    font-size: var(--app-text-lg, 16px);
    font-weight: 600;
  }
}

.transcript__stat {
  flex: 1;
  min-width: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm, 12px);
}

.transcript__evidence {
  flex-shrink: 0;
  padding: 8px 10px;
  border: 1px solid var(--td-warning-color-3, #f5d6a0);
  border-radius: var(--app-radius-sm);
  background: var(--td-warning-color-1, #fff8ec);
  font-size: var(--app-text-sm, 12px);
}

.transcript__evidence-head {
  display: flex;
  align-items: center;
  gap: 6px;
}

.transcript__clear {
  margin-left: auto;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--td-brand-color);
  font: inherit;
  cursor: pointer;
}

.transcript__quote {
  margin: 6px 0 0;
  color: var(--td-text-color-secondary);
  white-space: pre-wrap;
  word-break: break-word;
}

.transcript__body {
  flex: 1;
  min-height: 240px;
  max-height: calc(100vh - 280px);
  overflow: auto;
  padding: 6px 0;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-page, var(--td-bg-color-container));
  font-size: var(--app-text-base);
  line-height: 22px;

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: -2px;
  }
}

.transcript__line {
  display: flex;
  gap: 10px;
  padding: 0 10px 0 0;
  // Thousands of lines stay cheap: off-screen rows skip layout and paint.
  content-visibility: auto;
  contain-intrinsic-size: auto 22px;

  &.is-hit {
    background: var(--td-warning-color-2, #fdebc8);
  }
}

.transcript__no {
  flex: 0 0 44px;
  padding-right: 8px;
  color: var(--td-text-color-placeholder);
  font-variant-numeric: tabular-nums;
  text-align: right;
  user-select: none;
  border-right: 1px solid var(--td-component-stroke);
}

.transcript__text {
  flex: 1;
  min-width: 0;
  white-space: pre-wrap;
  word-break: break-word;
}

.transcript__empty {
  padding: 32px 0;
}

.transcript__foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm, 12px);
}

.transcript__count {
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;

  &.is-over {
    color: var(--td-error-color);
  }
}

.transcript__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
}

.transcript__actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
