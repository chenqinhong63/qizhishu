<template>
  <main class="gap-page">
    <header class="gap-page__header">
      <div>
        <h2>{{ t('gaps.title') }}</h2>
        <p>{{ t('gaps.subtitle') }}</p>
      </div>
      <div class="gap-page__tools">
        <select v-model="status" :aria-label="t('gaps.status')">
          <option value="open">{{ t('gaps.statuses.open') }}</option>
          <option value="drafted">{{ t('gaps.statuses.drafted') }}</option>
          <option value="assigned">{{ t('gaps.statuses.assigned') }}</option>
          <option value="ignored">{{ t('gaps.statuses.ignored') }}</option>
          <option value="all">{{ t('gaps.statuses.all') }}</option>
        </select>
        <button type="button" @click="load">{{ t('common.refresh') }}</button>
      </div>
    </header>

    <t-loading v-if="loading" :text="t('common.loading')" />
    <p v-else-if="error" class="gap-page__error">{{ error }}</p>
    <t-empty v-else-if="!rows.length" :description="t('gaps.empty')" />
    <ul v-else class="gap-list">
      <li v-for="row in rows" :key="row.question_key">
        <div>
          <strong>{{ row.question }}</strong>
          <small>{{ t('gaps.meta', { count: row.count, time: row.last_asked_at }) }}</small>
          <small v-if="row.assignee">{{ t('gaps.assignee') }}：{{ row.assignee }}</small>
          <small>{{ t(`gaps.statuses.${row.status}`) }}</small>
        </div>
        <div class="gap-list__actions">
          <button type="button" @click="openSession(row.session_id)">{{ t('gaps.openSession') }}</button>
          <button type="button" :disabled="busy === row.question_key" @click="draft(row)">{{ t('gaps.draft') }}</button>
          <button type="button" :disabled="busy === row.question_key" @click="assign(row)">{{ t('gaps.assign') }}</button>
          <button type="button" :disabled="busy === row.question_key" @click="ignore(row)">{{ t('gaps.ignore') }}</button>
        </div>
      </li>
    </ul>
  </main>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { assignGap, draftGap, ignoreGap, listGaps, type KnowledgeGap } from '@/api/operating'
import { useMenuStore } from '@/stores/menu'

const { t } = useI18n()
const router = useRouter()
const menuStore = useMenuStore()
const status = ref('open')
const rows = ref<KnowledgeGap[]>([])
const loading = ref(false)
const error = ref('')
const busy = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await listGaps(status.value)
    rows.value = res.data ?? []
    void menuStore.refreshPendingGaps()
  } catch (e: any) {
    error.value = e?.message || t('gaps.loadFailed')
  } finally {
    loading.value = false
  }
}

function openSession(id: string) {
  if (id) router.push(`/platform/chat/${id}`)
}

async function draft(row: KnowledgeGap) {
  busy.value = row.question_key
  try {
    await draftGap(row.question_key)
    MessagePlugin.success(t('gaps.drafted'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('gaps.actionFailed'))
  } finally {
    busy.value = ''
  }
}

async function assign(row: KnowledgeGap) {
  const assignee = window.prompt(t('gaps.assignPrompt'), row.assignee || '')
  if (assignee == null) return
  busy.value = row.question_key
  try {
    await assignGap(row.question_key, assignee)
    MessagePlugin.success(t('gaps.assigned'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('gaps.actionFailed'))
  } finally {
    busy.value = ''
  }
}

async function ignore(row: KnowledgeGap) {
  busy.value = row.question_key
  try {
    await ignoreGap(row.question_key)
    MessagePlugin.success(t('gaps.ignored'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('gaps.actionFailed'))
  } finally {
    busy.value = ''
  }
}

onMounted(load)
watch(status, load)
</script>

<style scoped>
.gap-page { flex: 1; min-height: 0; overflow-y: auto; padding: 28px 32px 48px; }
.gap-page__header { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start; }
.gap-page h2 { margin: 0 0 6px; font-size: 22px; }
.gap-page p, .gap-page small { color: var(--td-text-color-secondary); }
.gap-page__tools { display: flex; gap: 8px; }
.gap-page__tools select, .gap-page__tools button, .gap-list button {
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: inherit;
  border-radius: 8px;
  padding: 6px 10px;
  cursor: pointer;
}
.gap-page__error { color: var(--td-error-color); }
.gap-list { list-style: none; margin: 16px 0 0; padding: 0; display: flex; flex-direction: column; gap: 10px; }
.gap-list li { border: 1px solid var(--td-component-stroke); border-radius: 12px; padding: 14px; display: flex; justify-content: space-between; gap: 12px; }
.gap-list li div { display: flex; flex-direction: column; gap: 4px; }
.gap-list__actions { flex-direction: row !important; align-items: center; flex-wrap: wrap; }
</style>
