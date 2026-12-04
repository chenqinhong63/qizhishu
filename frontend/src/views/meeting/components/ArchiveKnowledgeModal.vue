<template>
  <t-dialog
    :visible="visible"
    :header="t('meeting.workbench.archive.title')"
    width="560px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <div class="archive">
      <p class="archive__summary">
        {{
          t('meeting.workbench.archive.contents', {
            conclusions: meeting.conclusions.length,
            actions: meeting.action_items.length,
            risks: meeting.risks.length,
          })
        }}
      </p>

      <div class="archive__field">
        <label class="archive__label">
          {{ t('meeting.workbench.archive.kb') }}<span class="archive__required" aria-hidden="true">*</span>
        </label>
        <t-loading v-if="loading" size="small" :text="t('common.loading')" />
        <template v-else>
          <t-alert v-if="loadError" theme="error" :message="loadError">
            <template #operation>
              <span class="archive__retry" role="button" tabindex="0" @click="loadKnowledgeBases" @keydown.enter="loadKnowledgeBases">
                {{ t('common.retry') }}
              </span>
            </template>
          </t-alert>
          <t-alert v-else-if="options.length === 0" theme="warning" :message="t('meeting.workbench.archive.noKb')" />
          <t-select
            v-else
            v-model="kbId"
            :options="options"
            filterable
            :placeholder="t('meeting.workbench.archive.kbPlaceholder')"
            :aria-label="t('meeting.workbench.archive.kb')"
            :status="kbMissing ? 'error' : 'default'"
            :disabled="submitting"
          />
          <p v-if="kbMissing" class="archive__error" role="alert">{{ t('meeting.workbench.archive.kbRequired') }}</p>
          <p v-else-if="hasDisabled" class="archive__hint">{{ t('meeting.workbench.archive.noEmbeddingHint') }}</p>
        </template>
      </div>

      <div class="archive__field">
        <label class="archive__label">{{ t('meeting.workbench.archive.folder') }}</label>
        <t-input
          v-model="folder"
          :aria-label="t('meeting.workbench.archive.folder')"
          :placeholder="t('meeting.workbench.archive.folderPlaceholder')"
          :disabled="submitting"
        />
      </div>

      <div class="archive__field">
        <label class="archive__label">{{ t('meeting.workbench.archive.extraTags') }}</label>
        <t-tag-input
          v-model="extraTags"
          clearable
          :max="20"
          :placeholder="t('meeting.workbench.archive.extraTagsPlaceholder')"
          :aria-label="t('meeting.workbench.archive.extraTags')"
          :disabled="submitting"
        />
        <p class="archive__hint">{{ t('meeting.workbench.archive.autoTags') }}</p>
      </div>

      <p v-if="meeting.archived_knowledge_id" class="archive__hint">{{ t('meeting.workbench.archive.updatesExisting') }}</p>
    </div>

    <template #footer>
      <t-button variant="outline" :disabled="submitting" @click="close">{{ t('common.cancel') }}</t-button>
      <t-button theme="primary" :loading="submitting" :disabled="loading || options.length === 0" @click="submit">
        {{ t('meeting.workbench.archive.submit') }}
      </t-button>
    </template>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { archiveMeeting, type ArchiveMeetingResult, type Meeting } from '@/api/meeting'
import { listKnowledgeBases } from '@/api/knowledge-base'
import { useAuthStore } from '@/stores/auth'
import { archiveTargetKnowledgeBases, knowledgeBaseCanIndex, normalizeExtraTags, type KnowledgeBaseLike } from '../meetingWorkbenchState'

const props = defineProps<{
  visible: boolean
  meeting: Meeting
}>()

const emit = defineEmits<{
  'update:visible': [value: boolean]
  archived: [result: ArchiveMeetingResult]
  /** The request failed; the meeting records the failure, so the page should reload it. */
  failed: []
}>()

const { t } = useI18n()
const authStore = useAuthStore()

const loading = ref(false)
const loadError = ref('')
const submitting = ref(false)
const knowledgeBases = ref<KnowledgeBaseLike[]>([])
const kbId = ref('')
const folder = ref('')
const extraTags = ref<string[]>([])
const kbMissing = ref(false)

const targets = computed(() => archiveTargetKnowledgeBases(knowledgeBases.value, authStore.effectiveTenantId))

// A base without an embedding model would accept the document but never index it.
const options = computed(() =>
  targets.value.map((kb) => ({
    value: kb.id,
    label: kb.name,
    disabled: !knowledgeBaseCanIndex(kb),
  })),
)
const hasDisabled = computed(() => options.value.some((o) => o.disabled))

let loadSeq = 0
async function loadKnowledgeBases() {
  const seq = ++loadSeq
  loading.value = true
  loadError.value = ''
  try {
    const res: any = await listKnowledgeBases()
    if (seq !== loadSeq) return
    knowledgeBases.value = Array.isArray(res?.data) ? res.data : []
    // Prefer the base the meeting was archived into before, if it is still a valid target.
    const previous = props.meeting.archived_kb_id
    const usable = options.value.filter((o) => !o.disabled)
    if (!usable.some((o) => o.value === kbId.value)) {
      kbId.value = usable.find((o) => o.value === previous)?.value ?? (usable.length === 1 ? usable[0].value : '')
    }
  } catch (e: any) {
    if (seq !== loadSeq) return
    loadError.value = e?.message || t('meeting.workbench.archive.kbLoadFailed')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

watch(
  () => props.visible,
  (open) => {
    if (!open) {
      loadSeq++
      return
    }
    kbId.value = ''
    folder.value = ''
    extraTags.value = []
    kbMissing.value = false
    submitting.value = false
    void loadKnowledgeBases()
  },
)

watch(kbId, (v) => {
  if (v) kbMissing.value = false
})

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

async function submit() {
  if (submitting.value) return
  if (!kbId.value) {
    kbMissing.value = true
    return
  }
  submitting.value = true
  try {
    const res = await archiveMeeting(props.meeting.id, {
      knowledge_base_id: kbId.value,
      folder_path: folder.value.trim() || undefined,
      extra_tag_names: normalizeExtraTags(extraTags.value),
    })
    submitting.value = false
    emit('update:visible', false)
    emit('archived', res.data)
  } catch (e: any) {
    submitting.value = false
    MessagePlugin.error(e?.message || t('meeting.workbench.archive.failed'))
    emit('update:visible', false)
    emit('failed')
  }
}
</script>

<style scoped lang="less">
.archive {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.archive__summary {
  margin: 0;
  color: var(--td-text-color-secondary);
}

.archive__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.archive__label {
  font-size: var(--app-text-base);
  font-weight: 500;
}

.archive__required {
  margin-left: 2px;
  color: var(--td-error-color);
}

.archive__hint {
  margin: 0;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-sm, 12px);
}

.archive__error {
  margin: 0;
  color: var(--td-error-color);
  font-size: var(--app-text-sm, 12px);
}

.archive__retry {
  cursor: pointer;
  color: var(--td-brand-color);
}
</style>
