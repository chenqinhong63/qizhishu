<template>
  <main class="meeting-workbench">
    <header class="meeting-workbench__header">
      <t-button variant="text" size="small" @click="goBack">
        <template #icon><t-icon name="chevron-left" size="16px" /></template>
        {{ t('common.back') }}
      </t-button>
    </header>

    <div v-if="loading" class="meeting-workbench__state">
      <t-loading :text="t('common.loading')" />
    </div>

    <div v-else-if="notFound" class="meeting-workbench__state">
      <t-empty :description="t('meeting.workbench.notFound')" />
      <t-button variant="outline" @click="goBack">{{ t('common.back') }}</t-button>
    </div>

    <div v-else-if="errorMessage" class="meeting-workbench__state">
      <t-alert theme="error" :message="errorMessage" />
      <t-button variant="outline" @click="load">{{ t('common.retry') }}</t-button>
    </div>

    <section v-else-if="meeting" class="meeting-workbench__body">
      <div class="meeting-workbench__title-row">
        <h2>{{ meeting.title }}</h2>
        <t-tag size="small" variant="light" :theme="meetingStatusTheme(meeting.status)">
          {{ t(`meeting.status.${meeting.status}`) }}
        </t-tag>
        <t-tag size="small" variant="light" :theme="meetingArchiveTheme(meeting.archive_status)">
          {{ t(`meeting.archiveStatus.${meeting.archive_status}`) }}
        </t-tag>
      </div>
      <p class="meeting-workbench__meta">
        <span v-if="meeting.meeting_date">{{ meeting.meeting_date }}</span>
        <span v-for="part in dimensions" :key="part">{{ part }}</span>
        <span>{{ t('meeting.workbench.transcriptLength', { count: meeting.transcript_length }) }}</span>
      </p>
      <t-alert theme="info" :message="t('meeting.workbench.pendingNotice')" />
    </section>
  </main>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getMeeting, type Meeting } from '@/api/meeting'
import { meetingArchiveTheme, meetingDimensions, meetingStatusTheme } from './meetingListState'

// Placeholder shell: T9 replaces the body with the review workbench. It already
// owns the route, the load/not-found/error states, and the header.
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const meeting = ref<Meeting | null>(null)
const loading = ref(true)
const notFound = ref(false)
const errorMessage = ref('')

const meetingId = computed(() => String(route.params.meetingId ?? ''))
const dimensions = computed(() => (meeting.value ? meetingDimensions(meeting.value) : []))

let requestSeq = 0

async function load() {
  const seq = ++requestSeq
  const id = meetingId.value
  loading.value = true
  notFound.value = false
  errorMessage.value = ''
  meeting.value = null
  try {
    const res = await getMeeting(id)
    if (seq !== requestSeq) return
    meeting.value = res.data
  } catch (e: any) {
    if (seq !== requestSeq) return
    // The server answers 404 for a missing meeting and for another workspace's, identically.
    if (e?.status === 404 || e?.response?.status === 404) notFound.value = true
    else errorMessage.value = e?.message || t('meeting.workbench.loadFailed')
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function goBack() {
  router.push({ name: 'meetingList' })
}

watch(meetingId, (id) => { if (id) void load() }, { immediate: true })
onBeforeUnmount(() => { requestSeq++ })
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.meeting-workbench {
  .resource-list-content();
  color: var(--td-text-color-primary);
}

.meeting-workbench__header {
  margin-bottom: 12px;
  flex-shrink: 0;
}

.meeting-workbench__state {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 80px 0;
}

.meeting-workbench__body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.meeting-workbench__title-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;

  h2 {
    margin: 0;
    font-family: var(--app-font-family);
    font-size: var(--app-text-4xl);
    font-weight: 600;
    line-height: 32px;
  }
}

.meeting-workbench__meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
}
</style>
