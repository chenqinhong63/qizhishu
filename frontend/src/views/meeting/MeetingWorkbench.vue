<template>
  <main class="workbench">
    <header class="workbench__top">
      <t-button variant="text" size="small" @click="goBack">
        <template #icon><t-icon name="chevron-left" size="16px" /></template>
        {{ t('common.back') }}
      </t-button>
    </header>

    <div v-if="loading" class="workbench__state">
      <t-loading :text="t('common.loading')" />
    </div>

    <div v-else-if="notFound" class="workbench__state">
      <t-empty :description="t('meeting.workbench.notFound')" />
      <t-button variant="outline" @click="goBack">{{ t('common.back') }}</t-button>
    </div>

    <div v-else-if="errorMessage && !meeting" class="workbench__state">
      <t-alert theme="error" :message="errorMessage" />
      <t-button variant="outline" @click="load()">{{ t('common.retry') }}</t-button>
    </div>

    <template v-else-if="meeting">
      <section class="workbench__head">
        <div class="workbench__title-row">
          <h2 :title="meeting.title">{{ meeting.title }}</h2>
          <t-tag size="small" variant="light" :theme="meetingStatusTheme(meeting.status)">
            {{ t(`meeting.status.${meeting.status}`) }}
          </t-tag>
          <t-tag
            v-if="meeting.archive_status !== 'not_archived' && meeting.status !== 'archived'"
            size="small"
            variant="light"
            :theme="meetingArchiveTheme(meeting.archive_status)"
          >
            {{ t(`meeting.archiveStatus.${meeting.archive_status}`) }}
          </t-tag>
        </div>

        <div v-if="canWrite" class="workbench__toolbar">
          <t-select
            v-if="showGenerate && modelOptions.length > 0"
            v-model="modelId"
            class="workbench__model"
            clearable
            :options="modelOptions"
            :placeholder="t('meeting.workbench.model.default')"
            :aria-label="t('meeting.workbench.model.label')"
            :disabled="busy"
          />
          <t-tooltip v-if="showGenerate" :content="transcriptBlank ? t('meeting.workbench.phase.needTranscript') : ''" :disabled="!transcriptBlank">
            <t-button
              :theme="meeting.status === 'generated' ? 'default' : 'primary'"
              :variant="meeting.status === 'generated' ? 'outline' : 'base'"
              :loading="starting"
              :disabled="transcriptBlank || busy"
              @click="generate"
            >
              <template #icon><t-icon name="root-list" size="16px" /></template>
              {{ generateLabel }}
            </t-button>
          </t-tooltip>
          <t-button v-if="canConfirmNow" theme="primary" :disabled="busy" @click="askConfirm">
            <template #icon><t-icon name="check" size="16px" /></template>
            {{ t('meeting.workbench.actions.confirm') }}
          </t-button>
          <t-button v-if="canUnconfirmNow" variant="outline" :disabled="busy" @click="askUnconfirm">
            {{ t('meeting.workbench.actions.unconfirm') }}
          </t-button>
          <t-button v-if="meeting.status === 'confirmed'" theme="primary" :disabled="busy || !canArchiveNow" @click="archiveVisible = true">
            <template #icon><t-icon name="folder-add" size="16px" /></template>
            {{ archiveLabel }}
          </t-button>
        </div>
      </section>

      <!-- State banners -->
      <t-alert v-if="meeting.status === 'generating'" theme="info" class="workbench__banner">
        <template #message>
          <div class="workbench__banner-body">
            <t-loading size="small" />
            <div>
              <strong>{{ t('meeting.workbench.phase.generatingTitle') }}</strong>
              <p>{{ t('meeting.workbench.phase.generatingHint') }}</p>
            </div>
          </div>
        </template>
      </t-alert>
      <t-alert
        v-else-if="meeting.status === 'failed'"
        theme="error"
        class="workbench__banner"
        :title="t('meeting.workbench.phase.failedTitle')"
        :message="meeting.generation_error || t('meeting.workbench.phase.failedFallback')"
      />
      <t-alert
        v-if="meeting.archive_status === 'failed' && meeting.status === 'confirmed'"
        theme="error"
        class="workbench__banner"
        :title="t('meeting.workbench.phase.archiveFailedTitle')"
        :message="meeting.archive_error || t('meeting.workbench.phase.archiveFailedFallback')"
      />
      <t-alert v-if="meeting.archive_status === 'archiving'" theme="info" class="workbench__banner">
        <template #message>
          <div class="workbench__banner-body">
            <t-loading size="small" />
            <strong>{{ t('meeting.workbench.phase.archivingTitle') }}</strong>
          </div>
        </template>
      </t-alert>
      <t-alert v-if="meeting.status === 'archived'" theme="success" class="workbench__banner">
        <template #message>
          <div class="workbench__banner-body workbench__banner-body--wrap">
            <strong>{{ t('meeting.workbench.phase.archivedTitle') }}</strong>
            <span v-if="meeting.archived_at" class="workbench__muted">{{ formatTime(meeting.archived_at) }}</span>
            <span class="workbench__links">
              <a v-if="meeting.archived_kb_id" href="javascript:void(0)" @click.prevent="openKnowledgeBase">
                {{ t('meeting.workbench.phase.openKb') }}
              </a>
              <a v-if="meeting.archived_kb_id" href="javascript:void(0)" @click.prevent="askKnowledgeBase">
                {{ t('meeting.workbench.phase.askKb') }}
              </a>
            </span>
          </div>
        </template>
      </t-alert>
      <t-alert
        v-if="meeting.status === 'confirmed' || meeting.status === 'archived'"
        theme="warning"
        class="workbench__banner"
        :message="t('meeting.workbench.phase.lockedHint')"
      />
      <t-alert
        v-else-if="meeting.status === 'draft' && !transcriptBlank"
        theme="info"
        class="workbench__banner"
        :message="t('meeting.workbench.phase.draftHint')"
      />
      <t-alert
        v-else-if="meeting.status === 'draft' && transcriptBlank"
        theme="info"
        class="workbench__banner"
        :message="t('meeting.workbench.phase.needTranscript')"
      />
      <t-alert v-if="!canWrite" theme="info" class="workbench__banner" :message="t('meeting.workbench.phase.readOnly')" />

      <div class="workbench__grid">
        <aside ref="leftPane" class="workbench__left">
          <MeetingInfoCard
            ref="infoCard"
            :meeting="meeting"
            :can-edit="canEditContent"
            :saving="savingInfo"
            @save="saveInfo"
          />
          <TranscriptViewer
            ref="viewer"
            :transcript="meeting.raw_transcript"
            :highlight="highlight"
            :can-edit="canEditContent"
            :saving="savingTranscript"
            @save="saveTranscript"
            @clear="highlight = null"
          />
        </aside>

        <section class="workbench__right" :aria-busy="meeting.status === 'generating'">
          <t-tabs v-model="tab" class="workbench__tabs">
            <t-tab-panel value="minutes" :label="t('meeting.workbench.tabs.minutes')">
              <MinutesSection
                ref="minutes"
                class="workbench__panel"
                :summary="meeting.summary"
                :discussions="meeting.discussions"
                :conclusions="meeting.conclusions"
                :total-lines="totalLines"
                :can-edit="canEditContent"
                :saving="savingMinutes"
                @evidence="showEvidence"
                @save="saveMinutes"
              />
            </t-tab-panel>
            <t-tab-panel value="actions">
              <template #label>
                <span class="workbench__tab-label">
                  {{ t('meeting.workbench.tabs.actions') }}
                  <t-badge :count="meeting.action_items.length" :offset="[4, -2]" size="small" show-zero />
                  <t-icon v-if="unassigned > 0" name="error-circle" size="14px" class="workbench__tab-warn" />
                </span>
              </template>
              <ActionItemTable
                class="workbench__panel"
                :items="meeting.action_items"
                :total-lines="totalLines"
                :can-edit="canEditContent"
                :can-progress="canWrite && meeting.status !== 'generating'"
                :busy-id="busyItemId"
                :save="saveActionItem"
                :remove="removeActionItem"
                :progress="progressActionItem"
                @evidence="showEvidence"
              />
            </t-tab-panel>
            <t-tab-panel value="risks">
              <template #label>
                <span class="workbench__tab-label">
                  {{ t('meeting.workbench.tabs.risks') }}
                  <t-badge :count="meeting.risks.length" :offset="[4, -2]" size="small" show-zero />
                </span>
              </template>
              <RiskDisputeList
                class="workbench__panel"
                :risks="meeting.risks"
                :total-lines="totalLines"
                :can-edit="canEditContent"
                :busy-id="busyItemId"
                :save="saveRisk"
                :remove="removeRisk"
                @evidence="showEvidence"
              />
            </t-tab-panel>
          </t-tabs>
        </section>
      </div>

      <ArchiveKnowledgeModal
        v-model:visible="archiveVisible"
        :meeting="meeting"
        @archived="onArchived"
        @failed="reload"
      />
    </template>
  </main>
</template>

<script setup lang="ts">
import { computed, h, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import {
  confirmMeeting,
  createMeetingActionItem,
  createMeetingRisk,
  deleteMeetingActionItem,
  deleteMeetingRisk,
  generateMeeting,
  getMeeting,
  unconfirmMeeting,
  updateMeeting,
  updateMeetingActionItem,
  updateMeetingRisk,
  type ArchiveMeetingResult,
  type Meeting,
  type MeetingActionItem,
  type MeetingActionItemInput,
  type MeetingActionStatus,
  type MeetingRisk,
  type MeetingRiskInput,
  type UpdateMeetingInput,
} from '@/api/meeting'
import { listModels } from '@/api/model'
import { useAuthStore } from '@/stores/auth'
import ActionItemTable from './components/ActionItemTable.vue'
import ArchiveKnowledgeModal from './components/ArchiveKnowledgeModal.vue'
import MeetingInfoCard from './components/MeetingInfoCard.vue'
import MinutesSection from './components/MinutesSection.vue'
import RiskDisputeList from './components/RiskDisputeList.vue'
import TranscriptViewer from './components/TranscriptViewer.vue'
import { meetingArchiveTheme, meetingStatusTheme } from './meetingListState'
import {
  canArchiveMeeting,
  canConfirmStatus,
  canGenerateMeeting,
  canUnconfirmStatus,
  generateConflictKind,
  hasGeneratedContent,
  isEditableStatus,
  needsPolling,
  openQuestionCount,
  splitTranscriptLines,
  unassignedActionCount,
  type EvidenceRef,
} from './meetingWorkbenchState'

const POLL_INTERVAL_MS = 3000

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()

const meeting = ref<Meeting | null>(null)
const loading = ref(true)
const notFound = ref(false)
const errorMessage = ref('')

const tab = ref<'minutes' | 'actions' | 'risks'>('minutes')
const highlight = ref<EvidenceRef | null>(null)
const archiveVisible = ref(false)

const starting = ref(false)
const confirming = ref(false)
const savingInfo = ref(false)
const savingTranscript = ref(false)
const savingMinutes = ref(false)
const busyItemId = ref<string | null>(null)

const modelId = ref('')
const modelOptions = ref<{ value: string; label: string }[]>([])

const leftPane = ref<HTMLElement | null>(null)
const infoCard = ref<InstanceType<typeof MeetingInfoCard> | null>(null)
const viewer = ref<InstanceType<typeof TranscriptViewer> | null>(null)
const minutes = ref<InstanceType<typeof MinutesSection> | null>(null)

const meetingId = computed(() => String(route.params.meetingId ?? ''))

// ---------------------------------------------------------------------------
// Derived state
// ---------------------------------------------------------------------------

// The server is the authority; this only decides which controls to show.
const canWrite = computed(() => {
  const m = meeting.value
  if (!m) return false
  return authStore.hasRole('contributor') && (m.created_by === authStore.currentUserId || authStore.hasRole('admin'))
})
const canEditContent = computed(() => !!meeting.value && canWrite.value && isEditableStatus(meeting.value.status))
const transcriptBlank = computed(() => !meeting.value?.raw_transcript.trim())
const totalLines = computed(() => (meeting.value ? splitTranscriptLines(meeting.value.raw_transcript).length : 0))
const unassigned = computed(() => (meeting.value ? unassignedActionCount(meeting.value.action_items) : 0))
const showGenerate = computed(() => !!meeting.value && canGenerateMeeting(meeting.value))
const canConfirmNow = computed(() => !!meeting.value && canConfirmStatus(meeting.value.status))
const canUnconfirmNow = computed(() => !!meeting.value && canUnconfirmStatus(meeting.value.status))
const canArchiveNow = computed(() => !!meeting.value && canArchiveMeeting(meeting.value))
// Anything in flight blocks the other write actions.
const busy = computed(
  () =>
    starting.value ||
    confirming.value ||
    savingInfo.value ||
    savingTranscript.value ||
    savingMinutes.value ||
    busyItemId.value !== null,
)

const generateLabel = computed(() => {
  switch (meeting.value?.status) {
    case 'generated':
      return t('meeting.workbench.actions.regenerate')
    case 'failed':
    case 'generating': // only offered once the run has gone stale
      return t('meeting.workbench.actions.retryGenerate')
    default:
      return t('meeting.workbench.actions.generate')
  }
})

const archiveLabel = computed(() => {
  const m = meeting.value
  if (!m) return ''
  if (m.archive_status === 'failed') return t('meeting.workbench.actions.retryArchive')
  return m.archived_knowledge_id
    ? t('meeting.workbench.actions.reArchive')
    : t('meeting.workbench.actions.archive')
})

function formatTime(value: string): string {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString(locale.value, { hour12: false })
}

// ---------------------------------------------------------------------------
// Loading and polling
// ---------------------------------------------------------------------------

let requestSeq = 0
let pollTimer: ReturnType<typeof setTimeout> | null = null

function stopPolling() {
  if (pollTimer) clearTimeout(pollTimer)
  pollTimer = null
}

function schedulePoll() {
  stopPolling()
  if (!meeting.value || !needsPolling(meeting.value)) return
  pollTimer = setTimeout(() => void load({ silent: true }), POLL_INTERVAL_MS)
}

async function load(options: { silent?: boolean } = {}) {
  const seq = ++requestSeq
  const id = meetingId.value
  stopPolling()
  if (!options.silent) {
    loading.value = true
    notFound.value = false
    errorMessage.value = ''
    meeting.value = null
  }
  try {
    const res = await getMeeting(id)
    if (seq !== requestSeq) return
    meeting.value = res.data
    errorMessage.value = ''
  } catch (e: any) {
    if (seq !== requestSeq) return
    // The server answers 404 for a missing meeting and for another workspace's, identically.
    if (e?.status === 404 || e?.response?.status === 404) {
      notFound.value = true
      meeting.value = null
    } else if (!options.silent) {
      errorMessage.value = e?.message || t('meeting.workbench.loadFailed')
    }
  } finally {
    if (seq === requestSeq) {
      loading.value = false
      schedulePoll()
    }
  }
}

/** Refresh in place after a change, without blanking the page. */
function reload() {
  return load({ silent: true })
}

/** Takes a meeting returned by a write; falls back to a reload if it lacks the children. */
function applyMeeting(m: Meeting | undefined) {
  if (m && Array.isArray(m.action_items) && Array.isArray(m.risks)) {
    requestSeq++
    meeting.value = m
    schedulePoll()
  } else {
    void reload()
  }
}

watch(
  meetingId,
  (id) => {
    if (!id) return
    highlight.value = null
    tab.value = 'minutes'
    void load()
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  requestSeq++
  stopPolling()
})

// ---------------------------------------------------------------------------
// Models
// ---------------------------------------------------------------------------

async function loadModels() {
  try {
    const models = await listModels('KnowledgeQA')
    modelOptions.value = (models ?? [])
      .filter((m) => m.id)
      .map((m) => ({ value: m.id as string, label: m.display_name || m.name }))
  } catch {
    // Optional: without the list the workspace default model is used.
    modelOptions.value = []
  }
}
void loadModels()

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

function goBack() {
  router.push({ name: 'meetingList' })
}

function errorText(e: any, fallbackKey: string): string {
  return e?.message || t(fallbackKey)
}

function ask(options: {
  header: string
  body: string
  confirm: string
  theme?: 'default' | 'warning' | 'danger'
}): Promise<boolean> {
  return new Promise((resolve) => {
    let settled = false
    const done = (value: boolean) => {
      if (settled) return
      settled = true
      dialog.destroy()
      resolve(value)
    }
    const dialog = DialogPlugin.confirm({
      header: options.header,
      // pre-line keeps the warning lines apart (a plain string body would run them together).
      body: () => h('div', { style: 'white-space: pre-line' }, options.body),
      theme: options.theme ?? 'default',
      confirmBtn: { content: options.confirm, theme: options.theme === 'danger' ? 'danger' : 'primary' },
      cancelBtn: t('common.cancel'),
      onConfirm: () => done(true),
      onCancel: () => done(false),
      onClose: () => done(false),
    })
  })
}

function showEvidence(evidence: EvidenceRef) {
  // A fresh object each time, so asking for the same lines again scrolls back to them.
  highlight.value = { ...evidence }
  void nextTick(() => leftPane.value?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
}

// ---------------------------------------------------------------------------
// Generate / confirm / archive
// ---------------------------------------------------------------------------

async function runGenerate(force: boolean): Promise<void> {
  starting.value = true
  try {
    await generateMeeting(meetingId.value, {
      model_id: modelId.value || undefined,
      force_overwrite: force || undefined,
    })
    highlight.value = null
    MessagePlugin.success(t('meeting.workbench.messages.generateStarted'))
    await reload()
  } catch (e: any) {
    starting.value = false
    if (!force && generateConflictKind(e) === 'manualEdits') {
      if (await askRegenerate()) return runGenerate(true)
      return
    }
    MessagePlugin.error(errorText(e, 'meeting.workbench.messages.generateFailed'))
    void reload()
    return
  }
  starting.value = false
}

function askRegenerate(): Promise<boolean> {
  return ask({
    header: t('meeting.workbench.regenerate.title'),
    body: t('meeting.workbench.regenerate.body'),
    confirm: t('meeting.workbench.regenerate.submit'),
    theme: 'warning',
  })
}

async function generate() {
  const m = meeting.value
  if (!m || starting.value) return
  // A meeting that already holds minutes is replaced wholesale: say so first.
  if (hasGeneratedContent(m) && !(await askRegenerate())) return
  await runGenerate(hasGeneratedContent(m))
}

async function askConfirm() {
  const m = meeting.value
  if (!m || confirming.value) return
  const lines = [t('meeting.workbench.confirm.body')]
  const noOwner = unassignedActionCount(m.action_items)
  const open = openQuestionCount(m.risks)
  if (noOwner > 0) lines.push(t('meeting.workbench.confirm.warnUnassigned', { count: noOwner }))
  if (open > 0) lines.push(t('meeting.workbench.confirm.warnOpen', { count: open }))
  const ok = await ask({
    header: t('meeting.workbench.confirm.title'),
    body: lines.join('\n'),
    confirm: t('meeting.workbench.actions.confirm'),
    theme: noOwner > 0 || open > 0 ? 'warning' : 'default',
  })
  if (!ok) return
  confirming.value = true
  try {
    const res = await confirmMeeting(m.id)
    MessagePlugin.success(t('meeting.workbench.messages.confirmed'))
    applyMeeting(res.data?.meeting)
  } catch (e: any) {
    MessagePlugin.error(errorText(e, 'meeting.workbench.messages.confirmFailed'))
    void reload()
  } finally {
    confirming.value = false
  }
}

async function askUnconfirm() {
  const m = meeting.value
  if (!m || confirming.value) return
  const ok = await ask({
    header: t('meeting.workbench.unconfirm.title'),
    body: m.status === 'archived' ? t('meeting.workbench.unconfirm.bodyArchived') : t('meeting.workbench.unconfirm.body'),
    confirm: t('meeting.workbench.actions.unconfirm'),
    theme: 'warning',
  })
  if (!ok) return
  confirming.value = true
  try {
    const res = await unconfirmMeeting(m.id)
    MessagePlugin.success(t('meeting.workbench.messages.unconfirmed'))
    applyMeeting(res.data)
  } catch (e: any) {
    MessagePlugin.error(errorText(e, 'meeting.workbench.messages.unconfirmFailed'))
    void reload()
  } finally {
    confirming.value = false
  }
}

function onArchived(_result: ArchiveMeetingResult) {
  MessagePlugin.success(t('meeting.workbench.archive.success'))
  void reload()
}

function openKnowledgeBase() {
  const kb = meeting.value?.archived_kb_id
  if (kb) router.push({ name: 'knowledgeBaseDetail', params: { kbId: kb } })
}

function askKnowledgeBase() {
  const kb = meeting.value?.archived_kb_id
  if (kb) router.push({ name: 'kbCreatChat', params: { kbId: kb } })
}

// ---------------------------------------------------------------------------
// Edits
// ---------------------------------------------------------------------------

async function saveMeetingFields(input: UpdateMeetingInput, flag: { value: boolean }): Promise<boolean> {
  const m = meeting.value
  if (!m || flag.value) return false
  flag.value = true
  try {
    const res = await updateMeeting(m.id, input)
    applyMeeting(res.data)
    MessagePlugin.success(t('meeting.workbench.messages.saved'))
    return true
  } catch (e: any) {
    MessagePlugin.error(errorText(e, 'meeting.workbench.messages.saveFailed'))
    // A 409 means the meeting changed state under us (e.g. confirmed elsewhere).
    if (e?.status === 409) void reload()
    return false
  } finally {
    flag.value = false
  }
}

async function saveInfo(input: UpdateMeetingInput) {
  if (await saveMeetingFields(input, savingInfo)) infoCard.value?.finishEdit()
}

async function saveTranscript(text: string) {
  if (await saveMeetingFields({ raw_transcript: text }, savingTranscript)) viewer.value?.finishEdit()
}

async function saveMinutes(input: { summary: string } & Pick<UpdateMeetingInput, 'discussions' | 'conclusions'>) {
  if (await saveMeetingFields(input, savingMinutes)) minutes.value?.finishEdit()
}

/** Runs an item write and refreshes; returns whether it succeeded. */
async function itemWrite(id: string | null, fn: () => Promise<unknown>, failKey: string): Promise<boolean> {
  if (busyItemId.value) return false
  busyItemId.value = id ?? '__new__'
  try {
    await fn()
    await reload()
    return true
  } catch (e: any) {
    MessagePlugin.error(errorText(e, failKey))
    if (e?.status === 409 || e?.status === 404) void reload()
    return false
  } finally {
    busyItemId.value = null
  }
}

function saveActionItem(id: string | null, input: MeetingActionItemInput): Promise<boolean> {
  const mid = meetingId.value
  return itemWrite(
    id,
    () => (id ? updateMeetingActionItem(mid, id, input) : createMeetingActionItem(mid, input)),
    'meeting.workbench.messages.saveFailed',
  ).then((ok) => {
    if (ok) MessagePlugin.success(t('meeting.workbench.messages.saved'))
    return ok
  })
}

async function removeActionItem(item: MeetingActionItem): Promise<void> {
  const ok = await itemWrite(item.id, () => deleteMeetingActionItem(meetingId.value, item.id), 'common.deleteFailed')
  if (ok) MessagePlugin.success(t('common.deleteSuccess'))
}

async function progressActionItem(item: MeetingActionItem, status: MeetingActionStatus): Promise<void> {
  await itemWrite(
    item.id,
    () => updateMeetingActionItem(meetingId.value, item.id, { status }),
    'meeting.workbench.messages.saveFailed',
  )
}

function saveRisk(id: string | null, input: MeetingRiskInput): Promise<boolean> {
  const mid = meetingId.value
  return itemWrite(
    id,
    () => (id ? updateMeetingRisk(mid, id, input) : createMeetingRisk(mid, input)),
    'meeting.workbench.messages.saveFailed',
  ).then((ok) => {
    if (ok) MessagePlugin.success(t('meeting.workbench.messages.saved'))
    return ok
  })
}

async function removeRisk(risk: MeetingRisk): Promise<void> {
  const ok = await itemWrite(risk.id, () => deleteMeetingRisk(meetingId.value, risk.id), 'common.deleteFailed')
  if (ok) MessagePlugin.success(t('common.deleteSuccess'))
}
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.workbench {
  .resource-list-content();
  color: var(--td-text-color-primary);
}

.workbench__top {
  margin-bottom: 8px;
  flex-shrink: 0;
}

.workbench__state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 80px 0;
}

.workbench__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
  flex-shrink: 0;
}

.workbench__title-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;

  h2 {
    margin: 0;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--app-font-family);
    font-size: var(--app-text-4xl);
    font-weight: 600;
    line-height: 32px;
  }
}

.workbench__toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.workbench__model {
  width: 200px;
}

.workbench__banner {
  margin-bottom: 8px;
  flex-shrink: 0;
}

.workbench__banner-body {
  display: flex;
  align-items: center;
  gap: 10px;

  p {
    margin: 2px 0 0;
    color: var(--td-text-color-secondary);
  }

  &--wrap {
    flex-wrap: wrap;
  }
}

.workbench__muted {
  color: var(--td-text-color-secondary);
}

.workbench__links {
  display: inline-flex;
  gap: 14px;
  margin-left: auto;

  a {
    color: var(--td-brand-color);
    cursor: pointer;
  }
}

.workbench__grid {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: minmax(300px, 38fr) minmax(0, 62fr);
  gap: 16px;
  overflow-y: auto;
  padding-bottom: var(--app-space-8);
  align-items: start;
}

.workbench__left {
  position: sticky;
  top: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.workbench__right {
  min-width: 0;
  padding: 4px 12px 12px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
}

.workbench__panel {
  padding-top: 12px;
}

.workbench__tab-label {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.workbench__tab-warn {
  color: var(--td-warning-color);
}

@media (max-width: 900px) {
  .workbench__grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .workbench__left {
    position: static;
  }
}
</style>
