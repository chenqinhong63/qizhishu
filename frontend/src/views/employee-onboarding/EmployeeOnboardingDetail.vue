<template>
  <main class="onboarding-detail">
    <div class="onboarding-detail__back">
      <t-button variant="text" size="small" @click="goBack">
        <template #icon><t-icon name="chevron-left" size="16px" /></template>
        {{ t('employee-onboarding.detail.back') }}
      </t-button>
    </div>

    <div v-if="loading" class="loading-container">
      <t-loading :text="t('common.loading')" />
    </div>

    <div v-else-if="loadError" class="empty-state">
      <t-empty :description="loadError" />
      <t-button variant="outline" @click="load()">{{ t('common.retry') }}</t-button>
    </div>

    <div v-else-if="!task" class="empty-state">
      <t-empty :description="t('employee-onboarding.detail.notFound')" />
      <t-button variant="outline" @click="goBack">{{ t('employee-onboarding.detail.back') }}</t-button>
    </div>

    <template v-else>
      <header class="onboarding-detail__header">
        <h2>{{ task.item }}</h2>
        <t-tag size="medium" variant="light" :theme="onboardingRowTheme(task)">
          {{ statusLabel(task) }}
        </t-tag>
      </header>

      <dl class="onboarding-detail__fields">
        <div class="onboarding-detail__field">
          <dt>{{ t('employee-onboarding.columns.employee') }}</dt>
          <dd>{{ task.employee_name }}</dd>
        </div>
        <div class="onboarding-detail__field">
          <dt>{{ t('employee-onboarding.columns.joinDate') }}</dt>
          <dd>{{ task.join_date || '—' }}</dd>
        </div>
        <div class="onboarding-detail__field">
          <dt>{{ t('employee-onboarding.columns.dueDate') }}</dt>
          <dd :class="{ 'is-overdue': isOnboardingOverdue(task) }">{{ task.due_date || '—' }}</dd>
        </div>
        <div class="onboarding-detail__field">
          <dt>{{ t('employee-onboarding.columns.owner') }}</dt>
          <dd>{{ task.owner_id || '—' }}</dd>
        </div>
        <div v-if="task.done_at" class="onboarding-detail__field">
          <dt>{{ t('employee-onboarding.detail.doneAt') }}</dt>
          <dd>{{ formatTime(task.done_at) }}</dd>
        </div>
        <div class="onboarding-detail__field">
          <dt>{{ t('employee-onboarding.columns.updatedAt') }}</dt>
          <dd>{{ formatTime(task.updated_at) }}</dd>
        </div>
      </dl>

      <div class="onboarding-detail__actions">
        <t-button
          theme="primary"
          :loading="toggling"
          @click="toggleDone"
        >
          {{ task.done ? t('employee-onboarding.detail.reopen') : t('employee-onboarding.detail.markDone') }}
        </t-button>
        <t-popconfirm
          v-if="canDelete"
          :content="t('employee-onboarding.deleteConfirm', { employee: task.employee_name, item: task.item })"
          :confirm-btn="{ content: t('common.delete'), theme: 'danger', loading: deleting }"
          :cancel-btn="t('common.cancel')"
          theme="danger"
          placement="top"
          @confirm="remove"
        >
          <t-button variant="outline" theme="danger" :disabled="deleting">
            {{ t('employee-onboarding.actions.delete') }}
          </t-button>
        </t-popconfirm>
      </div>
    </template>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  deleteEmployeeOnboardingTask,
  getEmployeeOnboardingTask,
  setEmployeeOnboardingTaskDone,
  type OnboardingTask,
} from '@/api/employee-onboarding'
import { useAuthStore } from '@/stores/auth'
import {
  isOnboardingOverdue,
  needsMaterialReminder,
  onboardingRowTheme,
} from './employeeOnboardingListState'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const onboardingId = computed(() => String(route.params.onboardingId ?? ''))

const task = ref<OnboardingTask | null>(null)
const loading = ref(false)
const loadError = ref('')
const toggling = ref(false)
const deleting = ref(false)

// The server is the authority (owner or admin); this only decides whether to show the button.
const canDelete = computed(
  () => !!task.value && (task.value.owner_id === authStore.currentUserId || authStore.hasRole('admin')),
)

function statusLabel(row: OnboardingTask): string {
  if (row.done) return t('employee-onboarding.done')
  if (isOnboardingOverdue(row)) return t('employee-onboarding.overdue')
  if (needsMaterialReminder(row)) return t('employee-onboarding.dueSoon')
  return t('employee-onboarding.undone')
}

function formatTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value, { hour12: false })
}

function goBack() {
  router.push({ name: 'employeeOnboardingList' })
}

async function load() {
  if (!onboardingId.value) {
    loadError.value = t('employee-onboarding.detail.notFound')
    return
  }
  loading.value = true
  loadError.value = ''
  try {
    const res = await getEmployeeOnboardingTask(onboardingId.value)
    task.value = res.data ?? null
    if (!task.value) loadError.value = t('employee-onboarding.detail.notFound')
  } catch (e: any) {
    loadError.value = e?.message || t('employee-onboarding.messages.loadFailed')
  } finally {
    loading.value = false
  }
}

async function toggleDone() {
  if (!task.value || toggling.value) return
  toggling.value = true
  try {
    const res = await setEmployeeOnboardingTaskDone(task.value.id, !task.value.done)
    if (res.data) task.value = res.data
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('employee-onboarding.messages.updateFailed'))
  } finally {
    toggling.value = false
  }
}

async function remove() {
  if (!task.value || deleting.value) return
  deleting.value = true
  try {
    await deleteEmployeeOnboardingTask(task.value.id)
    MessagePlugin.success(t('common.deleteSuccess'))
    goBack()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('common.deleteFailed'))
  } finally {
    deleting.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.onboarding-detail {
  .resource-list-content();
  color: var(--td-text-color-primary);
}

.onboarding-detail__back {
  margin-bottom: 12px;
  flex-shrink: 0;
}

.onboarding-detail__header {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
  flex-shrink: 0;

  h2 {
    margin: 0;
    font-family: var(--app-font-family);
    font-size: var(--app-text-4xl);
    font-weight: 600;
    line-height: 32px;
  }
}

.onboarding-detail__fields {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 12px 24px;
  margin: 0 0 20px;
}

.onboarding-detail__field {
  dt {
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-sm, 12px);
    line-height: 18px;
  }

  dd {
    margin: 2px 0 0;
    font-size: var(--app-text-base);
    line-height: 22px;

    &.is-overdue {
      color: var(--td-error-color);
      font-weight: 600;
    }
  }
}

.onboarding-detail__actions {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}

.loading-container {
  padding: 40px 0;
  text-align: center;
}

.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 80px 0;
  text-align: center;
}
</style>
