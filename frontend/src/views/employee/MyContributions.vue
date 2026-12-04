<template>
  <t-drawer
    :visible="visible"
    :header="$t('contribution.mine.title')"
    :footer="false"
    size="480px"
    destroy-on-close
    @close="close"
  >
    <div class="my-contributions">
      <t-loading :loading="loading" size="small">
        <div v-if="!loading && items.length === 0" class="my-contributions__empty">
          {{ $t('contribution.mine.empty') }}
        </div>
        <ul v-else class="my-contributions__list">
          <li v-for="item in items" :key="item.id" class="my-contribution">
            <div class="my-contribution__head">
              <span class="my-contribution__title" :title="item.title">{{ item.title }}</span>
              <t-tag size="small" variant="light" :theme="statusTheme(item.status)">
                {{ $t(`contribution.status.${item.status}`) }}
              </t-tag>
            </div>
            <p class="my-contribution__preview">{{ preview(item.content) }}</p>
            <p v-if="item.status === 'rejected' && item.review_note" class="my-contribution__note">
              {{ $t('contribution.mine.reviewNote') }}: {{ item.review_note }}
            </p>
            <div class="my-contribution__foot">
              <span class="my-contribution__time">{{ formatTime(item.created_at) }}</span>
              <t-popconfirm
                v-if="item.status === 'pending'"
                :content="$t('contribution.mine.withdrawConfirm')"
                @confirm="withdraw(item)"
              >
                <t-button size="small" variant="text" theme="danger">{{ $t('contribution.mine.withdraw') }}</t-button>
              </t-popconfirm>
            </div>
          </li>
        </ul>
      </t-loading>
      <div v-if="total > items.length" class="my-contributions__more">
        <t-button variant="text" size="small" :loading="loadingMore" @click="loadMore">
          {{ $t('contribution.mine.loadMore') }}
        </t-button>
      </div>
    </div>
  </t-drawer>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  listMyContributions,
  withdrawContribution,
  type Contribution,
  type ContributionStatus,
} from '@/api/contribution'

const props = defineProps<{ visible: boolean }>()
const emit = defineEmits<{ (e: 'update:visible', value: boolean): void }>()

const { t, locale } = useI18n()
const PAGE_SIZE = 20
const items = ref<Contribution[]>([])
const total = ref(0)
const page = ref(1)
const loading = ref(false)
const loadingMore = ref(false)

function close() {
  emit('update:visible', false)
}

function statusTheme(status: ContributionStatus) {
  switch (status) {
    case 'approved':
      return 'success'
    case 'rejected':
      return 'danger'
    case 'pending':
      return 'warning'
    default:
      return 'default'
  }
}

function preview(text: string) {
  const flat = (text || '').replace(/\s+/g, ' ').trim()
  return flat.length > 140 ? `${flat.slice(0, 140)}…` : flat
}

function formatTime(value: string) {
  if (!value) return ''
  try {
    return new Intl.DateTimeFormat(locale.value || 'zh-CN', {
      year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    }).format(new Date(value))
  } catch {
    return value
  }
}

async function load(reset: boolean) {
  if (reset) {
    page.value = 1
    loading.value = true
  } else {
    loadingMore.value = true
  }
  try {
    const res = await listMyContributions({ page: page.value, page_size: PAGE_SIZE })
    items.value = reset ? res.data : [...items.value, ...res.data]
    total.value = res.total
  } catch (err) {
    MessagePlugin.error((err as { message?: string })?.message || t('contribution.mine.loadFailed'))
  } finally {
    loading.value = false
    loadingMore.value = false
  }
}

async function loadMore() {
  page.value += 1
  await load(false)
}

async function withdraw(item: Contribution) {
  try {
    const updated = await withdrawContribution(item.id)
    const index = items.value.findIndex((i) => i.id === item.id)
    if (index >= 0) items.value[index] = updated
    MessagePlugin.success(t('contribution.mine.withdrawn'))
  } catch (err) {
    MessagePlugin.error((err as { message?: string })?.message || t('contribution.mine.withdrawFailed'))
    await load(true)
  }
}

watch(
  () => props.visible,
  (open) => {
    if (open) load(true)
  },
  { immediate: true },
)
</script>

<style scoped lang="less">
.my-contributions__empty {
  padding: 48px 0;
  text-align: center;
  color: var(--td-text-color-placeholder);
}

.my-contributions__list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.my-contribution {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm, 8px);
  padding: 12px 14px;
}

.my-contribution__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.my-contribution__title {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.my-contribution__preview {
  margin: 6px 0 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
  line-height: 1.5;
  word-break: break-word;
}

.my-contribution__note {
  margin: 6px 0 0;
  color: var(--td-error-color);
  font-size: var(--app-text-md);
}

.my-contribution__foot {
  margin-top: 8px;
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.my-contribution__time {
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm, 12px);
}

.my-contributions__more {
  margin-top: 12px;
  text-align: center;
}
</style>
