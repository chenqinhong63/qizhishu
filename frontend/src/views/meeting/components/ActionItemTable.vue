<template>
  <section class="actions">
    <header class="actions__bar">
      <p v-if="unassigned > 0" class="actions__warn" role="status">
        <t-icon name="error-circle" size="14px" />
        {{ t('meeting.workbench.actionItems.unassignedWarn', { count: unassigned }) }}
      </p>
      <span v-else class="actions__spacer" />
      <t-button v-if="canEdit" variant="outline" size="small" @click="openCreate">
        <template #icon><t-icon name="add" size="14px" /></template>
        {{ t('meeting.workbench.actionItems.add') }}
      </t-button>
    </header>

    <t-empty v-if="items.length === 0" :description="t('meeting.workbench.actionItems.empty')" />

    <ul v-else class="actions__list">
      <li v-for="item in items" :key="item.id" class="action" :class="{ 'is-done': item.status === 'done' || item.status === 'cancelled' }">
        <div class="action__main">
          <div class="action__title-row">
            <strong class="action__title">{{ item.title }}</strong>
            <t-tag size="small" variant="light" :theme="levelTheme(item.priority)">
              {{ t(`meeting.workbench.level.${item.priority}`) }}
            </t-tag>
            <t-tag v-if="item.source === 'manual'" size="small" variant="outline">
              {{ t('meeting.workbench.source.manual') }}
            </t-tag>
            <t-tag v-else-if="item.is_edited" size="small" variant="outline">
              {{ t('meeting.workbench.source.edited') }}
            </t-tag>
          </div>
          <p v-if="item.detail" class="action__detail">{{ item.detail }}</p>
          <div class="action__meta">
            <span class="action__chip" :class="{ 'is-warn': item.assignee_status !== 'assigned' }">
              <t-icon name="user" size="12px" />
              {{ assigneeText(item) }}
            </span>
            <span class="action__chip" :class="{ 'is-muted': item.due_date_status !== 'specified' }">
              <t-icon name="time" size="12px" />
              {{ dueText(item) }}
            </span>
            <EvidenceButton :source="item" :total-lines="totalLines" @view="emit('evidence', $event)" />
          </div>
        </div>
        <div class="action__side">
          <t-select
            :model-value="item.status"
            size="small"
            class="action__status"
            :options="statusOptions"
            :disabled="!canProgress || busyId === item.id"
            :aria-label="`${item.title} · ${t('meeting.workbench.actionItems.fields.status')}`"
            @change="(v: unknown) => onProgress(item, v as MeetingActionStatus)"
          />
          <div v-if="canEdit" class="action__buttons">
            <t-button
              variant="text"
              size="small"
              shape="square"
              :disabled="busyId === item.id"
              :title="t('common.edit')"
              :aria-label="`${item.title} · ${t('common.edit')}`"
              @click="openEdit(item)"
            >
              <template #icon><t-icon name="edit" size="14px" /></template>
            </t-button>
            <t-popconfirm
              :content="t('meeting.workbench.actionItems.deleteConfirm', { title: item.title })"
              :confirm-btn="{ content: t('common.delete'), theme: 'danger' }"
              :cancel-btn="t('common.cancel')"
              theme="danger"
              placement="left"
              @confirm="remove(item)"
            >
              <t-button
                variant="text"
                theme="danger"
                size="small"
                shape="square"
                :disabled="busyId === item.id"
                :title="t('common.delete')"
                :aria-label="`${item.title} · ${t('common.delete')}`"
              >
                <template #icon><t-icon name="delete" size="14px" /></template>
              </t-button>
            </t-popconfirm>
          </div>
        </div>
      </li>
    </ul>

    <ActionItemDialog v-model:visible="dialogVisible" :item="editing" :save="save" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MeetingActionItem, MeetingActionItemInput, MeetingActionStatus } from '@/api/meeting'
import ActionItemDialog from './ActionItemDialog.vue'
import EvidenceButton from './EvidenceButton.vue'
import { ACTION_STATUSES, levelTheme, unassignedActionCount, type EvidenceRef } from '../meetingWorkbenchState'

const props = defineProps<{
  items: MeetingActionItem[]
  totalLines: number
  /** Create, edit and delete: only while the minutes are editable. */
  canEdit: boolean
  /** Execution status may change on a confirmed or archived meeting too. */
  canProgress: boolean
  busyId: string | null
  save: (id: string | null, input: MeetingActionItemInput) => Promise<boolean>
  remove: (item: MeetingActionItem) => Promise<void>
  progress: (item: MeetingActionItem, status: MeetingActionStatus) => Promise<void>
}>()

const emit = defineEmits<{ evidence: [evidence: EvidenceRef] }>()

const { t } = useI18n()

const dialogVisible = ref(false)
const editing = ref<MeetingActionItem | null>(null)

const unassigned = computed(() => unassignedActionCount(props.items))
const statusOptions = computed(() =>
  ACTION_STATUSES.map((value) => ({ value, label: t(`meeting.workbench.actionItems.status.${value}`) })),
)

function assigneeText(item: MeetingActionItem): string {
  if (item.assignee_status === 'assigned' && item.assignee_name) return item.assignee_name
  return item.assignee_status === 'ambiguous'
    ? t('meeting.workbench.actionItems.assigneeAmbiguous')
    : t('meeting.workbench.actionItems.assigneeNone')
}

function dueText(item: MeetingActionItem): string {
  if (item.due_date_status === 'specified' && item.due_date) {
    return item.due_date_raw && item.due_date_raw !== item.due_date
      ? `${item.due_date} (${item.due_date_raw})`
      : item.due_date
  }
  const base =
    item.due_date_status === 'ambiguous'
      ? t('meeting.workbench.actionItems.dueAmbiguous')
      : t('meeting.workbench.actionItems.dueNone')
  return item.due_date_raw ? `${base} · ${t('meeting.workbench.actionItems.dueRaw', { raw: item.due_date_raw })}` : base
}

function openCreate() {
  editing.value = null
  dialogVisible.value = true
}

function openEdit(item: MeetingActionItem) {
  editing.value = item
  dialogVisible.value = true
}

function onProgress(item: MeetingActionItem, status: MeetingActionStatus) {
  if (status === item.status) return
  void props.progress(item, status)
}

function remove(item: MeetingActionItem) {
  void props.remove(item)
}
</script>

<style scoped lang="less">
.actions {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.actions__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.actions__spacer {
  flex: 1;
}

.actions__warn {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  color: var(--td-warning-color);
  font-size: var(--app-text-sm, 12px);
}

.actions__list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.action {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);

  &.is-done .action__title {
    color: var(--td-text-color-placeholder);
    text-decoration: line-through;
  }
}

.action__main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.action__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.action__title {
  min-width: 0;
  word-break: break-word;
}

.action__detail {
  margin: 0;
  color: var(--td-text-color-secondary);
  white-space: pre-wrap;
  word-break: break-word;
}

.action__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
}

.action__chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm, 12px);

  &.is-warn {
    color: var(--td-warning-color);
    font-weight: 500;
  }

  &.is-muted {
    color: var(--td-text-color-placeholder);
  }
}

.action__side {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 4px;
  flex-shrink: 0;
}

.action__status {
  width: 112px;
}

.action__buttons {
  display: flex;
}
</style>
