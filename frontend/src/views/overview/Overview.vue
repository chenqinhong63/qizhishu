<template>
  <main class="overview-page">
    <header class="overview-page__header">
      <div>
        <h2>{{ t('overview.title') }}</h2>
        <p>{{ t('overview.subtitle') }}</p>
      </div>
      <div class="overview-range" role="group" :aria-label="t('overview.range')">
        <button type="button" :class="{ 'is-active': days === 7 }" @click="days = 7">{{ t('overview.days7') }}</button>
        <button type="button" :class="{ 'is-active': days === 30 }" @click="days = 30">{{ t('overview.days30') }}</button>
      </div>
    </header>

    <p class="overview-note">{{ t('overview.fallbackNote') }}</p>
    <t-loading v-if="loading" :text="t('common.loading')" />
    <p v-else-if="error" class="overview-error">{{ error }}</p>

    <template v-else-if="snap">
      <section class="overview-cards">
        <button type="button" class="overview-card" @click="goKnowledge">
          <span>{{ t('overview.assets') }}</span>
          <strong>{{ snap.knowledge_bases }} / {{ snap.documents }} / {{ snap.chunks }}</strong>
          <small>{{ t('overview.assetsHint') }}</small>
        </button>
        <button type="button" class="overview-card" @click="goSessions()">
          <span>{{ t('overview.questions') }}</span>
          <strong>{{ snap.questions }}</strong>
          <small>{{ t('overview.sessions', { count: snap.sessions }) }}</small>
        </button>
        <button type="button" class="overview-card" @click="goSessions()">
          <span>{{ t('overview.activeUsers') }}</span>
          <strong>{{ snap.active_users }}</strong>
        </button>
        <button type="button" class="overview-card" @click="goSessions(true)">
          <span>{{ t('overview.fallbackRate') }}</span>
          <strong>{{ formatRate(snap.fallback_rate) }}</strong>
          <small>{{ t('overview.fallbackCount', { count: snap.fallback_answers }) }}</small>
        </button>
        <button type="button" class="overview-card" @click="goSessions()">
          <span>{{ t('overview.citedRate') }}</span>
          <strong>{{ formatRate(snap.cited_rate) }}</strong>
        </button>
        <button type="button" class="overview-card" @click="goMeetings">
          <span>{{ t('overview.overdue') }}</span>
          <strong>{{ snap.overdue_actions }}</strong>
        </button>
      </section>

      <section class="overview-charts">
        <article>
          <h3>{{ t('overview.trend') }}</h3>
          <svg class="overview-line" viewBox="0 0 320 120" role="img" :aria-label="t('overview.trend')">
            <polyline fill="none" stroke="currentColor" stroke-width="2" :points="linePoints" />
          </svg>
        </article>
        <article>
          <h3>{{ t('overview.sources') }}</h3>
          <ul class="overview-sources">
            <li v-for="share in snap.source_shares" :key="share.source">
              <button type="button" @click="goSource(share.source)">
                <span>{{ sourceLabel(share.source) }}</span>
                <span class="overview-bar"><i :style="{ width: barWidth(share.sessions) }" /></span>
                <strong>{{ share.sessions }}</strong>
              </button>
            </li>
          </ul>
          <p v-if="!snap.source_shares.length" class="overview-empty">{{ t('overview.noSources') }}</p>
        </article>
      </section>
      <DailyReportPanel />
    </template>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getOverview, type OverviewSnapshot } from '@/api/overview'
import DailyReportPanel from './DailyReportPanel.vue'

const { t, te } = useI18n()
const router = useRouter()
const days = ref<7 | 30>(30)
const loading = ref(false)
const error = ref('')
const snap = ref<OverviewSnapshot | null>(null)

function formatRate(value: number | null) {
  if (value == null) return '—'
  return `${Math.round(value * 1000) / 10}%`
}

const linePoints = computed(() => {
  const rows = snap.value?.daily_questions || []
  if (!rows.length) return ''
  const max = Math.max(1, ...rows.map((row) => row.questions))
  return rows.map((row, index) => {
    const x = rows.length === 1 ? 160 : (index / (rows.length - 1)) * 300 + 10
    const y = 110 - (row.questions / max) * 96
    return `${x},${y}`
  }).join(' ')
})

const sourceTotal = computed(() => (snap.value?.source_shares || []).reduce((sum, row) => sum + row.sessions, 0))

function barWidth(count: number) {
  if (!sourceTotal.value) return '0%'
  return `${Math.round((count / sourceTotal.value) * 100)}%`
}

function sourceLabel(source: string) {
  const key = `overview.source.${source}`
  return te(key) ? t(key) : source
}

function goKnowledge() {
  router.push('/platform/knowledge-bases')
}

function goMeetings() {
  router.push({ path: '/platform/meetings', query: { tab: 'actions', overdue: '1' } })
}

function goSessions(fallback = false) {
  router.push({
    path: '/platform/sessions',
    query: {
      source: 'all',
      since_days: String(days.value),
      ...(fallback ? { has_fallback: '1' } : {}),
    },
  })
}

function goSource(source: string) {
  router.push({ path: '/platform/sessions', query: { source, since_days: String(days.value) } })
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await getOverview(days.value)
    snap.value = res.data
  } catch (e: any) {
    snap.value = null
    error.value = e?.message || t('overview.loadFailed')
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(days, load)
</script>

<style scoped>
.overview-page { flex: 1; min-height: 0; overflow-y: auto; padding: 28px 32px 48px; }
.overview-page__header { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start; }
.overview-page h2 { margin: 0 0 6px; font-size: 22px; }
.overview-page p { margin: 0; color: var(--td-text-color-secondary); }
.overview-range { display: flex; gap: 8px; }
.overview-range button, .overview-card, .overview-sources button {
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: inherit;
  cursor: pointer;
}
.overview-range button { padding: 6px 12px; border-radius: 8px; }
.overview-range button.is-active { border-color: var(--td-brand-color); color: var(--td-brand-color); }
.overview-note, .overview-error, .overview-empty { margin: 16px 0; }
.overview-error { color: var(--td-error-color); }
.overview-cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin-top: 16px; }
.overview-card { text-align: left; border-radius: 12px; padding: 16px; display: flex; flex-direction: column; gap: 8px; }
.overview-card strong { font-size: 28px; }
.overview-card small { color: var(--td-text-color-secondary); }
.overview-charts { display: grid; grid-template-columns: 1.2fr 1fr; gap: 16px; margin-top: 20px; }
.overview-charts article { border: 1px solid var(--td-component-stroke); border-radius: 12px; padding: 16px; }
.overview-charts h3 { margin: 0 0 12px; font-size: 16px; }
.overview-line { width: 100%; height: 140px; color: var(--td-brand-color); }
.overview-sources { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.overview-sources button { width: 100%; display: grid; grid-template-columns: 72px 1fr 40px; gap: 8px; align-items: center; border: 0; background: transparent; padding: 0; }
.overview-bar { height: 8px; background: var(--td-bg-color-secondarycontainer); border-radius: 99px; overflow: hidden; }
.overview-bar i { display: block; height: 100%; background: var(--td-brand-color); }
@media (max-width: 900px) {
  .overview-cards, .overview-charts { grid-template-columns: 1fr; }
}
</style>
