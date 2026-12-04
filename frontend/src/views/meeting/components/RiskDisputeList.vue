<template>
  <section class="risks">
    <div v-for="kind in RISK_KINDS" :key="kind" class="risks__section">
      <header class="risks__head">
        <h4>
          {{ t(`meeting.workbench.risks.kinds.${kind}`) }}
          <span class="risks__count">{{ grouped[kind].length }}</span>
        </h4>
        <t-button v-if="canEdit" variant="text" size="small" @click="openCreate(kind)">
          <template #icon><t-icon name="add" size="14px" /></template>
          {{ t('meeting.workbench.risks.add') }}
        </t-button>
      </header>

      <p v-if="grouped[kind].length === 0" class="risks__empty">{{ t(`meeting.workbench.risks.empty.${kind}`) }}</p>

      <ul v-else class="risks__list">
        <li v-for="r in grouped[kind]" :key="r.id" class="risk" :class="`is-${r.severity}`">
          <div class="risk__main">
            <div class="risk__title-row">
              <strong class="risk__title">{{ r.title }}</strong>
              <t-tag size="small" variant="light" :theme="levelTheme(r.severity)">
                {{ t(`meeting.workbench.level.${r.severity}`) }}
              </t-tag>
              <t-tag size="small" variant="light" :theme="riskStatusTheme(r.status)">
                {{ t(`meeting.workbench.risks.status.${r.status}`) }}
              </t-tag>
              <t-tag v-if="r.source === 'manual'" size="small" variant="outline">
                {{ t('meeting.workbench.source.manual') }}
              </t-tag>
              <t-tag v-else-if="r.is_edited" size="small" variant="outline">
                {{ t('meeting.workbench.source.edited') }}
              </t-tag>
            </div>
            <p v-if="r.description" class="risk__text">{{ r.description }}</p>
            <dl v-if="r.impact || r.mitigation || r.owner_name" class="risk__facts">
              <template v-if="r.impact">
                <dt>{{ t('meeting.workbench.risks.fields.impact') }}</dt>
                <dd>{{ r.impact }}</dd>
              </template>
              <template v-if="r.mitigation">
                <dt>{{ t('meeting.workbench.risks.fields.mitigation') }}</dt>
                <dd>{{ r.mitigation }}</dd>
              </template>
              <template v-if="r.owner_name">
                <dt>{{ t('meeting.workbench.risks.fields.owner') }}</dt>
                <dd>{{ r.owner_name }}</dd>
              </template>
            </dl>
            <div class="risk__meta">
              <EvidenceButton :source="r" :total-lines="totalLines" @view="emit('evidence', $event)" />
            </div>
          </div>
          <div v-if="canEdit" class="risk__buttons">
            <t-button
              variant="text"
              size="small"
              shape="square"
              :disabled="busyId === r.id"
              :title="t('common.edit')"
              :aria-label="`${r.title} · ${t('common.edit')}`"
              @click="openEdit(r)"
            >
              <template #icon><t-icon name="edit" size="14px" /></template>
            </t-button>
            <t-popconfirm
              :content="t('meeting.workbench.risks.deleteConfirm', { title: r.title })"
              :confirm-btn="{ content: t('common.delete'), theme: 'danger' }"
              :cancel-btn="t('common.cancel')"
              theme="danger"
              placement="left"
              @confirm="remove(r)"
            >
              <t-button
                variant="text"
                theme="danger"
                size="small"
                shape="square"
                :disabled="busyId === r.id"
                :title="t('common.delete')"
                :aria-label="`${r.title} · ${t('common.delete')}`"
              >
                <template #icon><t-icon name="delete" size="14px" /></template>
              </t-button>
            </t-popconfirm>
          </div>
        </li>
      </ul>
    </div>

    <RiskDialog v-model:visible="dialogVisible" :risk="editing" :default-kind="defaultKind" :save="save" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MeetingRisk, MeetingRiskInput, MeetingRiskKind } from '@/api/meeting'
import EvidenceButton from './EvidenceButton.vue'
import RiskDialog from './RiskDialog.vue'
import { groupRisksByKind, levelTheme, riskStatusTheme, RISK_KINDS, type EvidenceRef } from '../meetingWorkbenchState'

const props = defineProps<{
  risks: MeetingRisk[]
  totalLines: number
  canEdit: boolean
  busyId: string | null
  save: (id: string | null, input: MeetingRiskInput) => Promise<boolean>
  remove: (risk: MeetingRisk) => Promise<void>
}>()

const emit = defineEmits<{ evidence: [evidence: EvidenceRef] }>()

const { t } = useI18n()

const dialogVisible = ref(false)
const editing = ref<MeetingRisk | null>(null)
const defaultKind = ref<MeetingRiskKind>('risk')

const grouped = computed(() => groupRisksByKind(props.risks))

function openCreate(kind: MeetingRiskKind) {
  editing.value = null
  defaultKind.value = kind
  dialogVisible.value = true
}

function openEdit(risk: MeetingRisk) {
  editing.value = risk
  defaultKind.value = risk.kind
  dialogVisible.value = true
}

function remove(risk: MeetingRisk) {
  void props.remove(risk)
}
</script>

<style scoped lang="less">
.risks {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.risks__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;

  h4 {
    margin: 0;
    font-size: var(--app-text-base);
    font-weight: 600;
  }
}

.risks__count {
  margin-left: 4px;
  color: var(--td-text-color-placeholder);
  font-weight: 400;
}

.risks__empty {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-base);
}

.risks__list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.risk {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-left-width: 3px;
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);

  &.is-high {
    border-left-color: var(--td-error-color);
  }

  &.is-medium {
    border-left-color: var(--td-warning-color);
  }
}

.risk__main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.risk__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.risk__title {
  min-width: 0;
  word-break: break-word;
}

.risk__text {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
}

.risk__facts {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 2px 10px;
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm, 12px);

  dt {
    color: var(--td-text-color-placeholder);
  }

  dd {
    margin: 0;
    white-space: pre-wrap;
    word-break: break-word;
  }
}

.risk__buttons {
  display: flex;
  flex-shrink: 0;
}
</style>
