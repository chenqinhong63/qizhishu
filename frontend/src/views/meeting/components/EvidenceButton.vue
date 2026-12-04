<template>
  <button v-if="resolved" type="button" class="evidence-btn" :title="resolved.quote" @click="emit('view', resolved)">
    <t-icon name="location" size="12px" />
    {{ label }}
  </button>
  <t-tooltip v-else-if="quote" :content="quote">
    <span class="evidence-btn is-muted" tabindex="0">
      <t-icon name="chat-quote" size="12px" />
      {{ t('meeting.workbench.evidence.unlocated') }}
    </span>
  </t-tooltip>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { resolveEvidence, type EvidenceRef, type EvidenceSource } from '../meetingWorkbenchState'

const props = defineProps<{
  source: EvidenceSource
  totalLines: number
}>()

const emit = defineEmits<{
  view: [evidence: EvidenceRef]
}>()

const { t } = useI18n()

const resolved = computed(() => resolveEvidence(props.source, props.totalLines))
const quote = computed(() => (props.source.evidence_quote ?? '').trim())
const label = computed(() => {
  const r = resolved.value
  if (!r) return ''
  return r.end > r.start
    ? t('meeting.workbench.evidence.viewLines', { start: r.start, end: r.end })
    : t('meeting.workbench.evidence.viewLine', { line: r.start })
})
</script>

<style scoped lang="less">
.evidence-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 1px 8px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font: inherit;
  font-size: var(--app-text-sm, 12px);
  line-height: 20px;
  cursor: pointer;

  &:hover {
    border-color: var(--td-brand-color);
    color: var(--td-brand-color);
  }

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 1px;
  }

  &.is-muted {
    cursor: default;
    color: var(--td-text-color-placeholder);

    &:hover {
      border-color: var(--td-component-stroke);
      color: var(--td-text-color-placeholder);
    }
  }
}
</style>
