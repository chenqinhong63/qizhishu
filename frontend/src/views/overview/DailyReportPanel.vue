<template>
  <section class="report-panel">
    <h3>{{ t('dailyReport.title') }}</h3>
    <p>{{ t('dailyReport.subtitle') }}</p>
    <label class="report-panel__row">
      <input v-model="form.enabled" type="checkbox" />
      {{ t('dailyReport.enabled') }}
    </label>
    <label class="report-panel__row">
      {{ t('dailyReport.channel') }}
      <select v-model="form.channel_id">
        <option value="">{{ t('dailyReport.pickChannel') }}</option>
        <option v-for="channel in channels" :key="channel.id" :value="channel.id">
          {{ channel.name || channel.platform }} · {{ channel.platform }} · {{ channel.mode }}
        </option>
      </select>
    </label>
    <label class="report-panel__row">
      {{ t('dailyReport.chatType') }}
      <select v-model="form.chat_type">
        <option value="direct">{{ t('dailyReport.direct') }}</option>
        <option value="group">{{ t('dailyReport.group') }}</option>
      </select>
    </label>
    <label v-if="form.chat_type === 'direct'" class="report-panel__row">
      {{ t('dailyReport.recipient') }}
      <input v-model="form.recipient_user_id" :placeholder="t('dailyReport.recipientHint')" />
    </label>
    <label v-else class="report-panel__row">
      {{ t('dailyReport.chatId') }}
      <input v-model="form.chat_id" :placeholder="t('dailyReport.chatHint')" />
    </label>
    <p v-if="unsupported" class="report-panel__warn">{{ t('dailyReport.wecomWebsocket') }}</p>
    <p v-if="form.last_error" class="report-panel__warn">{{ form.last_error }}</p>
    <p v-if="form.last_sent_date">{{ t('dailyReport.lastSent', { date: form.last_sent_date }) }}</p>
    <div class="report-panel__actions">
      <button type="button" :disabled="saving" @click="save">{{ t('dailyReport.save') }}</button>
      <button type="button" :disabled="saving" @click="preview">{{ t('dailyReport.preview') }}</button>
      <button type="button" :disabled="saving" @click="send">{{ t('dailyReport.send') }}</button>
    </div>
    <pre v-if="previewText">{{ previewText }}</pre>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { getDailyReport, previewDailyReport, saveDailyReport, sendDailyReport, type DailyReportSettings } from '@/api/operating'
import { get } from '@/utils/request'

const { t } = useI18n()
const channels = ref<Array<{ id: string; name: string; platform: string; mode: string }>>([])
const saving = ref(false)
const previewText = ref('')
const form = reactive<DailyReportSettings>({
  enabled: false,
  channel_id: '',
  recipient_user_id: '',
  chat_id: '',
  chat_type: 'direct',
  last_sent_date: '',
  last_error: '',
})

const unsupported = computed(() => {
  const channel = channels.value.find((item) => item.id === form.channel_id)
  return channel?.platform === 'wecom' && channel?.mode === 'websocket'
})

async function loadChannels() {
  const res: any = await get('/api/v1/im-channels')
  const rows = Array.isArray(res?.data) ? res.data : []
  channels.value = rows.filter((row: any) => row.platform === 'wecom' || row.platform === 'feishu' || row.platform === 'lark')
}

async function load() {
  try {
    const res = await getDailyReport()
    Object.assign(form, res.data)
    await loadChannels()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('dailyReport.loadFailed'))
  }
}

async function save() {
  saving.value = true
  try {
    const res = await saveDailyReport({ ...form })
    Object.assign(form, res.data)
    MessagePlugin.success(t('dailyReport.saved'))
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('dailyReport.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function preview() {
  saving.value = true
  try {
    const res = await previewDailyReport()
    previewText.value = res.data?.text || ''
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('dailyReport.loadFailed'))
  } finally {
    saving.value = false
  }
}

async function send() {
  saving.value = true
  try {
    const res = await sendDailyReport()
    previewText.value = res.data?.text || ''
    MessagePlugin.success(t('dailyReport.sent'))
    await load()
  } catch (e: any) {
    MessagePlugin.error(e?.message || t('dailyReport.sendFailed'))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.report-panel { margin-top: 20px; border: 1px solid var(--td-component-stroke); border-radius: 12px; padding: 16px; }
.report-panel h3 { margin: 0 0 6px; }
.report-panel p { margin: 0 0 10px; color: var(--td-text-color-secondary); }
.report-panel__row { display: flex; align-items: center; gap: 8px; margin: 8px 0; }
.report-panel__row input, .report-panel__row select { flex: 1; min-width: 0; padding: 6px 8px; }
.report-panel__actions { display: flex; gap: 8px; margin-top: 12px; }
.report-panel__actions button { border: 1px solid var(--td-component-stroke); background: var(--td-bg-color-container); border-radius: 8px; padding: 6px 10px; cursor: pointer; }
.report-panel__warn { color: var(--td-warning-color); }
.report-panel pre { white-space: pre-wrap; background: var(--td-bg-color-secondarycontainer); padding: 12px; border-radius: 8px; }
</style>
