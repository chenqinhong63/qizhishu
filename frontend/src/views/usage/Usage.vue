<template>
  <main class="usage-page">
    <header class="usage-page__header">
      <div>
        <h2>{{ t('usage.title') }}</h2>
        <p>{{ t('usage.subtitle') }}</p>
      </div>
      <div class="usage-range" role="group" :aria-label="t('usage.range')">
        <button type="button" :class="{ 'is-active': days === 7 }" @click="days = 7">{{ t('usage.days7') }}</button>
        <button type="button" :class="{ 'is-active': days === 30 }" @click="days = 30">{{ t('usage.days30') }}</button>
      </div>
    </header>

    <p class="usage-note">{{ t('usage.note') }}</p>
    <t-loading v-if="loading" :text="t('common.loading')" />
    <p v-else-if="error" class="usage-error">{{ error }}</p>

    <template v-else-if="snap">
      <section class="usage-cards">
        <article class="usage-card">
          <span>{{ t('usage.questions') }}</span>
          <strong>{{ snap.questions }}</strong>
        </article>
        <article class="usage-card">
          <span>{{ t('usage.calls') }}</span>
          <strong>{{ snap.calls }}</strong>
          <small>{{ t('usage.estimated', { count: snap.estimated_calls }) }}</small>
        </article>
        <article class="usage-card">
          <span>{{ t('usage.tokens') }}</span>
          <strong>{{ snap.total_tokens }}</strong>
          <small>{{ t('usage.tokenSplit', { input: snap.prompt_tokens, output: snap.completion_tokens }) }}</small>
        </article>
        <article class="usage-card">
          <span>{{ t('usage.cost') }}</span>
          <strong>{{ snap.priced_cost == null ? '—' : snap.priced_cost.toFixed(4) }}</strong>
          <small>{{ t('usage.unpriced', { count: snap.unpriced_tokens }) }}</small>
        </article>
        <article class="usage-card">
          <span>{{ t('usage.answerTokens') }}</span>
          <strong>{{ snap.answer_total_tokens }}</strong>
          <small>{{ t('usage.tokenSplit', { input: snap.answer_prompt_tokens, output: snap.answer_completion_tokens }) }}</small>
        </article>
      </section>

      <section class="usage-panel">
        <h3>{{ t('usage.byModel') }}</h3>
        <p v-if="!snap.models.length" class="usage-empty">{{ t('usage.empty') }}</p>
        <table v-else>
          <thead>
            <tr>
              <th>{{ t('usage.model') }}</th>
              <th>{{ t('usage.kind') }}</th>
              <th>{{ t('usage.calls') }}</th>
              <th>{{ t('usage.tokens') }}</th>
              <th>{{ t('usage.cost') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in snap.models" :key="row.model + row.kind">
              <td>{{ row.model || '—' }}</td>
              <td>{{ kindLabel(row.kind) }}</td>
              <td>{{ row.calls }}</td>
              <td>{{ row.total_tokens }}</td>
              <td>{{ row.cost == null ? '—' : row.cost.toFixed(4) }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <section class="usage-panel">
        <h3>{{ t('usage.prices') }}</h3>
        <p>{{ t('usage.priceHint') }}</p>
        <form class="usage-price" @submit.prevent="savePrice">
          <input v-model="price.model" :placeholder="t('usage.model')" />
          <input v-model.number="price.input_per_million" type="number" min="0" step="0.0001" :placeholder="t('usage.inputPrice')" />
          <input v-model.number="price.output_per_million" type="number" min="0" step="0.0001" :placeholder="t('usage.outputPrice')" />
          <button type="submit">{{ t('usage.savePrice') }}</button>
        </form>
        <ul v-if="snap.prices.length" class="usage-price-list">
          <li v-for="row in snap.prices" :key="row.model">
            {{ row.model }} · {{ t('usage.inputPrice') }} {{ row.input_per_million }} · {{ t('usage.outputPrice') }} {{ row.output_per_million }}
          </li>
        </ul>
      </section>

      <section class="usage-panel">
        <h3>{{ t('usage.daily') }}</h3>
        <ul class="usage-daily">
          <li v-for="row in snap.daily" :key="row.date">
            <span>{{ row.date }}</span>
            <span>{{ row.calls }}</span>
            <span>{{ row.total_tokens }}</span>
          </li>
        </ul>
      </section>
    </template>
  </main>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getUsage, saveUsagePrice, type UsageSnapshot } from '@/api/usage'
import { MessagePlugin } from 'tdesign-vue-next'

const { t, te } = useI18n()
const days = ref<7 | 30>(30)
const loading = ref(false)
const error = ref('')
const snap = ref<UsageSnapshot | null>(null)
const price = reactive({ model: '', input_per_million: 0, output_per_million: 0 })

function kindLabel(kind: string) {
  const key = `usage.kinds.${kind}`
  return te(key) ? t(key) : kind
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await getUsage(days.value)
    snap.value = res.data
  } catch (e: any) {
    snap.value = null
    error.value = e?.message || t('usage.loadFailed')
  } finally {
    loading.value = false
  }
}

async function savePrice() {
  try {
    await saveUsagePrice({
      model: price.model,
      input_per_million: Number(price.input_per_million) || 0,
      output_per_million: Number(price.output_per_million) || 0,
    })
    MessagePlugin.success(t('usage.priceSaved'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('usage.priceFailed'))
  }
}

onMounted(load)
watch(days, load)
</script>

<style scoped>
.usage-page { flex: 1; min-height: 0; overflow-y: auto; padding: 28px 32px 48px; }
.usage-page__header { display: flex; justify-content: space-between; gap: 16px; align-items: flex-start; }
.usage-page h2 { margin: 0 0 6px; font-size: 22px; }
.usage-page p { margin: 0; color: var(--td-text-color-secondary); }
.usage-range { display: flex; gap: 8px; }
.usage-range button, .usage-price button {
  border: 1px solid var(--td-component-stroke);
  background: var(--td-bg-color-container);
  color: inherit;
  cursor: pointer;
}
.usage-range button { padding: 6px 12px; border-radius: 8px; }
.usage-range button.is-active { border-color: var(--td-brand-color); color: var(--td-brand-color); }
.usage-note, .usage-error, .usage-empty { margin: 16px 0; }
.usage-error { color: var(--td-error-color); }
.usage-cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin-top: 16px; }
.usage-card, .usage-panel { border: 1px solid var(--td-component-stroke); border-radius: 12px; padding: 16px; }
.usage-card { display: flex; flex-direction: column; gap: 8px; }
.usage-card strong { font-size: 28px; }
.usage-card small { color: var(--td-text-color-secondary); }
.usage-panel { margin-top: 16px; }
.usage-panel h3 { margin: 0 0 12px; font-size: 16px; }
.usage-panel table { width: 100%; border-collapse: collapse; }
.usage-panel th, .usage-panel td { text-align: left; padding: 8px 6px; border-bottom: 1px solid var(--td-component-stroke); }
.usage-price { display: grid; grid-template-columns: 1.4fr 1fr 1fr auto; gap: 8px; margin-top: 12px; }
.usage-price input, .usage-price button { padding: 8px 10px; border: 1px solid var(--td-component-stroke); border-radius: 8px; background: var(--td-bg-color-container); color: inherit; }
.usage-price-list, .usage-daily { list-style: none; margin: 12px 0 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
.usage-daily li { display: grid; grid-template-columns: 120px 80px 1fr; gap: 8px; }
@media (max-width: 900px) {
  .usage-cards, .usage-price { grid-template-columns: 1fr; }
}
</style>
