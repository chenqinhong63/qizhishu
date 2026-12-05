<template>
  <main class="session-drill">
    <header>
      <h2>{{ title }}</h2>
      <p>{{ t('overview.drillHint', { total }) }}</p>
    </header>
    <t-loading v-if="loading" :text="t('common.loading')" />
    <p v-else-if="error" class="session-drill__error">{{ error }}</p>
    <t-empty v-else-if="!rows.length" :description="t('overview.drillEmpty')" />
    <ul v-else class="session-drill__list">
      <li v-for="row in rows" :key="row.id">
        <button type="button" @click="openChat(row.id)">
          <strong>{{ row.title || t('menu.newSession') }}</strong>
          <span>{{ row.updated_at || row.created_at }}</span>
        </button>
      </li>
    </ul>
  </main>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getSessionsList } from '@/api/chat/index'

const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const loading = ref(false)
const error = ref('')
const total = ref(0)
const rows = ref<Array<{ id: string; title?: string; created_at?: string; updated_at?: string }>>([])

const source = computed(() => typeof route.query.source === 'string' ? route.query.source : 'all')
const sinceDays = computed(() => {
  const raw = Number(route.query.since_days)
  return Number.isFinite(raw) && raw > 0 ? raw : 0
})
const hasFallback = computed(() => route.query.has_fallback === '1')

const title = computed(() => {
  if (source.value.startsWith('im:')) return t('overview.channelSessions')
  if (hasFallback.value) return t('overview.fallbackSessions')
  const sourceKey = `overview.source.${source.value}`
  if (source.value !== 'all' && te(sourceKey)) return t(sourceKey)
  return t('overview.allSessions')
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res: any = await getSessionsList(1, 50, source.value, undefined, {
      hasFallback: hasFallback.value,
      sinceDays: sinceDays.value || undefined,
    })
    rows.value = res?.data || []
    total.value = res?.total ?? rows.value.length
  } catch (e: any) {
    rows.value = []
    total.value = 0
    error.value = e?.message || t('overview.loadFailed')
  } finally {
    loading.value = false
  }
}

function openChat(id: string) {
  router.push(`/platform/chat/${id}`)
}

onMounted(load)
watch(() => route.fullPath, load)
</script>

<style scoped>
.session-drill { flex: 1; min-height: 0; overflow-y: auto; padding: 28px 32px 48px; }
.session-drill h2 { margin: 0 0 6px; }
.session-drill p { color: var(--td-text-color-secondary); }
.session-drill__error { color: var(--td-error-color); }
.session-drill__list { list-style: none; margin: 20px 0 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.session-drill__list button {
  width: 100%;
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: 10px;
  background: var(--td-bg-color-container);
  cursor: pointer;
  color: inherit;
}
</style>
