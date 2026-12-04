<template>
  <main class="contribution-page">
    <header class="contribution-page__header">
      <div class="contribution-page__title-row">
        <h2>
          <t-icon name="root-list" size="22px" />
          {{ t('contribution.review.title') }}
        </h2>
        <t-button
          variant="text"
          shape="square"
          :loading="loading"
          :title="t('common.refresh')"
          :aria-label="t('common.refresh')"
          @click="load()"
        >
          <template #icon><t-icon name="refresh" size="16px" /></template>
        </t-button>
      </div>
      <p class="contribution-page__subtitle">{{ t('contribution.review.subtitle') }}</p>
    </header>

    <section class="contribution-target" :class="{ 'is-missing': !config?.enabled }">
      <div class="contribution-target__text">
        <strong>{{ t('contribution.review.targetTitle') }}</strong>
        <span>
          {{ config?.enabled ? t('contribution.review.targetHint') : t('contribution.review.targetMissing') }}
        </span>
      </div>
      <div class="contribution-target__form">
        <t-select
          v-model="targetKbId"
          class="contribution-target__select"
          clearable
          filterable
          :loading="kbLoading"
          :options="kbOptions"
          :placeholder="t('contribution.review.targetPlaceholder')"
        />
        <t-button
          theme="primary"
          :loading="savingTarget"
          :disabled="targetKbId === (config?.target_kb_id || '')"
          @click="saveTarget"
        >
          {{ t('common.save') }}
        </t-button>
      </div>
    </section>

    <t-tabs v-model="status" class="contribution-tabs" @change="onStatusChange">
      <t-tab-panel v-for="tab in tabs" :key="tab.value" :value="tab.value" :label="tab.label" />
    </t-tabs>

    <t-loading :loading="loading" size="small">
      <div v-if="!loading && items.length === 0" class="contribution-empty">
        {{ t('contribution.review.empty') }}
      </div>
      <ul v-else class="contribution-list">
        <li v-for="item in items" :key="item.id" class="contribution-card">
          <div class="contribution-card__head">
            <span class="contribution-card__title" :title="item.title">{{ item.title }}</span>
            <t-tag size="small" variant="light" :theme="statusTheme(item.status)">
              {{ t(`contribution.status.${item.status}`) }}
            </t-tag>
          </div>
          <div class="contribution-card__meta">
            <span>{{ t('contribution.review.submitter') }}: {{ item.submitter_name || item.submitter_id }}</span>
            <span>{{ formatTime(item.created_at) }}</span>
          </div>
          <p class="contribution-card__content" :class="{ 'is-open': expanded[item.id] }">{{ item.content }}</p>
          <p v-if="item.status === 'rejected' && item.review_note" class="contribution-card__note">
            {{ t('contribution.mine.reviewNote') }}: {{ item.review_note }}
          </p>
          <div class="contribution-card__foot">
            <t-button size="small" variant="text" @click="expanded[item.id] = !expanded[item.id]">
              {{ expanded[item.id] ? t('contribution.review.collapse') : t('contribution.review.expand') }}
            </t-button>
            <div v-if="item.status === 'pending'" class="contribution-card__actions">
              <t-button size="small" variant="outline" theme="danger" @click="openReject(item)">
                {{ t('contribution.review.reject') }}
              </t-button>
              <t-button size="small" theme="primary" :disabled="!config?.enabled" @click="openApprove(item)">
                {{ t('contribution.review.approve') }}
              </t-button>
            </div>
          </div>
        </li>
      </ul>
    </t-loading>

    <div v-if="total > items.length" class="contribution-more">
      <t-button variant="text" size="small" :loading="loadingMore" @click="loadMore">
        {{ t('contribution.mine.loadMore') }}
      </t-button>
    </div>

    <t-dialog
      v-model:visible="approveVisible"
      :header="t('contribution.review.approveTitle')"
      width="640px"
      :confirm-btn="{ content: t('contribution.review.approve'), loading: acting, disabled: !approveDraft.content.trim() }"
      :cancel-btn="t('common.cancel')"
      destroy-on-close
      @confirm="confirmApprove"
    >
      <p class="contribution-dialog__hint">{{ t('contribution.review.approveHint') }}</p>
      <t-form label-align="top">
        <t-form-item :label="t('contribution.submit.titleLabel')">
          <t-input v-model="approveDraft.title" :maxlength="200" />
        </t-form-item>
        <t-form-item :label="t('contribution.submit.contentLabel')">
          <t-textarea v-model="approveDraft.content" :autosize="{ minRows: 8, maxRows: 16 }" />
        </t-form-item>
      </t-form>
    </t-dialog>

    <t-dialog
      v-model:visible="rejectVisible"
      :header="t('contribution.review.rejectTitle')"
      width="480px"
      :confirm-btn="{ content: t('contribution.review.reject'), theme: 'danger', loading: acting }"
      :cancel-btn="t('common.cancel')"
      destroy-on-close
      @confirm="confirmReject"
    >
      <t-textarea
        v-model="rejectNote"
        :maxlength="500"
        :autosize="{ minRows: 3, maxRows: 6 }"
        :placeholder="t('contribution.review.rejectPlaceholder')"
      />
    </t-dialog>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { listKnowledgeBases } from '@/api/knowledge-base'
import {
  approveContribution,
  getContributionConfig,
  listContributions,
  rejectContribution,
  setContributionTarget,
  type Contribution,
  type ContributionConfig,
  type ContributionStatus,
} from '@/api/contribution'
import { useMenuStore } from '@/stores/menu'

// Review queue of employee submissions. Approving writes the text into the
// target knowledge base (the server publishes and indexes it); rejecting only
// records the note. Both are safe to repeat.

const { t, locale } = useI18n()
const menuStore = useMenuStore()

const PAGE_SIZE = 20
type Tab = ContributionStatus | ''

const status = ref<Tab>('pending')
const items = ref<Contribution[]>([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)
const loadingMore = ref(false)
const expanded = reactive<Record<string, boolean>>({})

const config = ref<ContributionConfig | null>(null)
const kbOptions = ref<Array<{ label: string; value: string }>>([])
const kbLoading = ref(false)
const targetKbId = ref('')
const savingTarget = ref(false)

const approveVisible = ref(false)
const rejectVisible = ref(false)
const acting = ref(false)
const activeItem = ref<Contribution | null>(null)
const approveDraft = reactive({ title: '', content: '' })
const rejectNote = ref('')

const tabs = computed(() => [
  { value: 'pending' as Tab, label: t('contribution.status.pending') },
  { value: 'approved' as Tab, label: t('contribution.status.approved') },
  { value: 'rejected' as Tab, label: t('contribution.status.rejected') },
  { value: 'withdrawn' as Tab, label: t('contribution.status.withdrawn') },
  { value: '' as Tab, label: t('contribution.review.all') },
])

function errorText(err: unknown, fallback: string) {
  return (err as { message?: string })?.message || fallback
}

function statusTheme(value: ContributionStatus) {
  if (value === 'approved') return 'success'
  if (value === 'rejected') return 'danger'
  if (value === 'pending') return 'warning'
  return 'default'
}

function formatTime(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(locale.value)
}

async function load(more = false) {
  if (more) loadingMore.value = true
  else loading.value = true
  try {
    const nextPage = more ? page.value + 1 : 1
    const res = await listContributions({ status: status.value, page: nextPage, page_size: PAGE_SIZE })
    items.value = more ? [...items.value, ...(res.data || [])] : res.data || []
    total.value = res.total || 0
    page.value = nextPage
  } catch (err) {
    MessagePlugin.error(errorText(err, t('contribution.mine.loadFailed')))
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

function loadMore() {
  void load(true)
}

function onStatusChange() {
  void load()
}

async function loadConfig() {
  try {
    config.value = await getContributionConfig()
    targetKbId.value = config.value.target_kb_id || ''
  } catch (err) {
    MessagePlugin.error(errorText(err, t('contribution.mine.loadFailed')))
  }
}

async function loadKnowledgeBases() {
  kbLoading.value = true
  try {
    const res: any = await listKnowledgeBases()
    const list: any[] = res?.data || []
    kbOptions.value = list
      .filter((kb) => !kb.type || kb.type === 'document')
      .map((kb) => ({ label: kb.name, value: kb.id }))
  } catch (err) {
    console.error('Failed to load knowledge bases:', err)
  } finally {
    kbLoading.value = false
  }
}

async function saveTarget() {
  savingTarget.value = true
  try {
    config.value = await setContributionTarget(targetKbId.value || '')
    targetKbId.value = config.value.target_kb_id || ''
    MessagePlugin.success(t('contribution.review.targetSaved'))
  } catch (err) {
    MessagePlugin.error(errorText(err, t('contribution.review.targetFailed')))
  } finally {
    savingTarget.value = false
  }
}

function openApprove(item: Contribution) {
  activeItem.value = item
  approveDraft.title = item.title
  approveDraft.content = item.content
  approveVisible.value = true
}

function openReject(item: Contribution) {
  activeItem.value = item
  rejectNote.value = ''
  rejectVisible.value = true
}

async function afterDecision() {
  await Promise.all([load(), menuStore.refreshPendingContributions()])
}

async function confirmApprove() {
  const item = activeItem.value
  if (!item || acting.value) return
  acting.value = true
  try {
    await approveContribution(item.id, {
      title: approveDraft.title.trim(),
      content: approveDraft.content,
    })
    approveVisible.value = false
    MessagePlugin.success(t('contribution.review.approveSuccess'))
    await afterDecision()
  } catch (err) {
    MessagePlugin.error(errorText(err, t('contribution.review.actionFailed')))
  } finally {
    acting.value = false
  }
}

async function confirmReject() {
  const item = activeItem.value
  if (!item || acting.value) return
  acting.value = true
  try {
    await rejectContribution(item.id, rejectNote.value.trim())
    rejectVisible.value = false
    MessagePlugin.success(t('contribution.review.rejectSuccess'))
    await afterDecision()
  } catch (err) {
    MessagePlugin.error(errorText(err, t('contribution.review.actionFailed')))
  } finally {
    acting.value = false
  }
}

onMounted(() => {
  void load()
  void loadConfig()
  void loadKnowledgeBases()
  void menuStore.refreshPendingContributions()
})
</script>

<style scoped lang="less">
.contribution-page {
  flex: 1;
  min-width: 0;
  height: 100%;
  overflow-y: auto;
  box-sizing: border-box;
  padding: 24px 32px;
}

.contribution-page__title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;

  h2 {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
    font-size: var(--app-text-2xl, 20px);
  }
}

.contribution-page__subtitle {
  margin: 4px 0 16px;
  color: var(--td-text-color-secondary);
}

.contribution-target {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px 16px;
  padding: 12px 16px;
  margin-bottom: 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg, 10px);
  background: var(--td-bg-color-container);

  &.is-missing {
    border-color: var(--td-warning-color-4);
    background: var(--td-warning-color-1);
  }
}

.contribution-target__text {
  display: flex;
  flex: 1 1 240px;
  flex-direction: column;
  gap: 2px;
  min-width: 0;

  span {
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-md);
  }
}

.contribution-target__form {
  display: flex;
  flex: 1 1 320px;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.contribution-target__select {
  flex: 1 1 200px;
  max-width: 320px;
}

.contribution-tabs {
  margin-bottom: 8px;
}

.contribution-empty {
  padding: 48px 0;
  text-align: center;
  color: var(--td-text-color-placeholder);
}

.contribution-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin: 12px 0 0;
  padding: 0;
  list-style: none;
}

.contribution-card {
  padding: 14px 16px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg, 10px);
  background: var(--td-bg-color-container);
}

.contribution-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.contribution-card__title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 600;
}

.contribution-card__meta {
  display: flex;
  gap: 16px;
  margin-top: 4px;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm, 12px);
}

.contribution-card__content {
  margin: 10px 0 0;
  white-space: pre-wrap;
  word-break: break-word;
  line-height: 1.6;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;

  &.is-open {
    display: block;
    -webkit-line-clamp: unset;
    line-clamp: unset;
  }
}

.contribution-card__note {
  margin: 8px 0 0;
  color: var(--td-error-color);
  font-size: var(--app-text-md);
}

.contribution-card__foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 8px;
}

.contribution-card__actions {
  display: flex;
  gap: 8px;
}

.contribution-more {
  display: flex;
  justify-content: center;
  padding: 12px 0;
}

.contribution-dialog__hint {
  margin: 0 0 12px;
  color: var(--td-text-color-secondary);
}
</style>
