<template>
  <main class="contract-detail">
    <header class="contract-detail__header">
      <t-button variant="text" theme="default" size="small" class="contract-detail__back" @click="goBack">
        <template #icon><t-icon name="chevron-left" size="16px" /></template>
        {{ t('contract.detail.back') }}
      </t-button>
      <div v-if="contract" class="contract-detail__actions">
        <t-button v-if="canMutate" variant="outline" size="small" @click="editVisible = true">
          {{ t('contract.actions.edit') }}
        </t-button>
        <t-popconfirm
          v-if="canMutate"
          :content="t('contract.deleteConfirm', { name: contract.name })"
          :confirm-btn="{ content: t('common.delete'), theme: 'danger', loading: deleting }"
          :cancel-btn="t('common.cancel')"
          theme="danger"
          placement="left"
          @confirm="remove"
        >
          <t-button variant="text" size="small" theme="danger" :disabled="deleting">
            {{ t('contract.actions.delete') }}
          </t-button>
        </t-popconfirm>
      </div>
    </header>

    <div v-if="loading" class="loading-container">
      <t-loading :text="t('common.loading')" />
    </div>

    <t-alert
      v-else-if="loadError"
      theme="error"
      class="contract-detail__alert"
      :message="loadError"
    >
      <template #operation>
        <span class="contract-detail__retry" role="button" tabindex="0" @click="load()" @keydown.enter="load()">
          {{ t('common.retry') }}
        </span>
      </template>
    </t-alert>

    <div v-else-if="notFound" class="empty-state">
      <t-empty :description="t('contract.detail.notFound')" />
      <t-button variant="outline" @click="goBack">{{ t('contract.detail.back') }}</t-button>
    </div>

    <div v-else-if="contract" class="contract-detail__body">
      <h2 class="contract-detail__title">{{ contract.name }}</h2>
      <div class="contract-detail__tags">
        <t-tag size="medium" variant="light" :theme="contractStatusTheme(contract.status)">
          {{ t(`contract.status.${contract.status}`) }}
        </t-tag>
        <t-tag v-if="contract.reminder_stage" size="medium" variant="light" :theme="contractReminderTheme(contract.reminder_stage)">
          {{ t(`contract.reminder.${contract.reminder_stage}`) }}
        </t-tag>
        <span class="contract-detail__days">{{ daysUntilExpiryText(contract.days_until_expiry) }}</span>
      </div>

      <section class="contract-detail__card">
        <h3>{{ t('contract.detail.basic') }}</h3>
        <dl class="contract-detail__list">
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.counterparty') }}</dt>
            <dd>{{ contract.counterparty }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.customerId') }}</dt>
            <dd>{{ contract.customer_id || t('contract.detail.notSet') }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.amount') }}</dt>
            <dd>{{ contract.amount === null || contract.amount === undefined ? t('contract.detail.notSet') : contract.amount }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.startDate') }}</dt>
            <dd>{{ contract.start_date || t('contract.detail.notSet') }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.endDate') }}</dt>
            <dd>{{ contract.end_date }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.owner') }}</dt>
            <dd>{{ contract.owner_id }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.status') }}</dt>
            <dd>{{ t(`contract.status.${contract.status}`) }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.fileId') }}</dt>
            <dd>{{ contract.file_id || t('contract.detail.notSet') }}</dd>
          </div>
        </dl>
      </section>

      <section class="contract-detail__card">
        <h3>{{ t('contract.detail.expiry') }}</h3>
        <dl class="contract-detail__list">
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.daysLeft') }}</dt>
            <dd>{{ daysUntilExpiryText(contract.days_until_expiry) }}</dd>
          </div>
          <div class="contract-detail__row">
            <dt>{{ t('contract.detail.reminderDue') }}</dt>
            <dd>
              {{
                contract.reminder_stage
                  ? t(`contract.reminder.${contract.reminder_stage}`)
                  : t('contract.detail.noReminderDue')
              }}
            </dd>
          </div>
        </dl>
      </section>
    </div>

    <CreateContractDialog
      v-model:visible="editVisible"
      :contract="contract"
      @updated="onUpdated"
    />
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'
import { deleteContract, getContract, type Contract } from '@/api/contract'
import { useAuthStore } from '@/stores/auth'
import CreateContractDialog from './CreateContractDialog.vue'
import {
  contractReminderTheme,
  contractStatusTheme,
  daysUntilExpiryText,
} from './contractListState'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const contract = ref<Contract | null>(null)
const loading = ref(true)
const loadError = ref('')
const notFound = ref(false)
const editVisible = ref(false)
const deleting = ref(false)

const contractId = computed(() => String(route.params.contractId ?? ''))

// The server enforces the rule (owner or admin); this only hides the buttons.
const canMutate = computed(() => {
  if (!contract.value) return false
  return contract.value.owner_id === authStore.currentUserId || authStore.hasRole('admin')
})

function goBack() {
  router.push({ name: 'contracts' })
}

async function load() {
  loading.value = true
  loadError.value = ''
  notFound.value = false
  try {
    const res = await getContract(contractId.value)
    contract.value = res.data
  } catch (e: any) {
    // A missing or foreign-tenant contract arrives as 404 from the server.
    if (e?.status === 404 || e?.code === 404 || /not found/i.test(String(e?.message ?? ''))) {
      notFound.value = true
    } else {
      loadError.value = e?.message || t('contract.messages.loadDetailFailed')
    }
  } finally {
    loading.value = false
  }
}

async function remove() {
  if (!contract.value || deleting.value) return
  deleting.value = true
  try {
    await deleteContract(contract.value.id)
    MessagePlugin.success(t('common.deleteSuccess'))
    goBack()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('common.deleteFailed'))
  } finally {
    deleting.value = false
  }
}

function onUpdated(updated: Contract) {
  contract.value = updated
}

onMounted(() => {
  void load()
})
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.contract-detail {
  .resource-list-content();
  color: var(--td-text-color-primary);
}

.contract-detail__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.contract-detail__back.t-button {
  padding: 0 8px;
}

.contract-detail__actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.contract-detail__alert {
  margin-bottom: 12px;
  flex-shrink: 0;
}

.contract-detail__retry {
  cursor: pointer;
  color: var(--td-brand-color);
}

.contract-detail__body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding-bottom: var(--app-space-8);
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

.contract-detail__title {
  margin: 0 0 8px;
  font-family: var(--app-font-family);
  font-size: var(--app-text-4xl);
  font-weight: 600;
  line-height: 32px;
  overflow-wrap: anywhere;
}

.contract-detail__tags {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 16px;
}

.contract-detail__days {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}

.contract-detail__card {
  margin-bottom: 16px;
  padding: 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);

  h3 {
    margin: 0 0 12px;
    font-size: var(--app-text-lg);
    font-weight: 600;
  }
}

.contract-detail__list {
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.contract-detail__row {
  display: flex;
  gap: 12px;
  font-size: var(--app-text-base);
  line-height: 20px;

  dt {
    flex-shrink: 0;
    width: 96px;
    color: var(--td-text-color-secondary);
  }

  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
}
</style>
