<template>
  <t-dialog
    :visible="visible"
    :header="$t('contribution.submit.dialogTitle')"
    :confirm-btn="{ content: $t('contribution.submit.confirm'), loading: submitting, disabled: !canSubmit }"
    :cancel-btn="$t('common.cancel')"
    width="640px"
    destroy-on-close
    @confirm="submit"
    @close="close"
    @cancel="close"
  >
    <div class="contribute-dialog">
      <p class="contribute-dialog__hint">{{ $t('contribution.submit.hint') }}</p>
      <t-form label-align="top">
        <t-form-item :label="$t('contribution.submit.titleLabel')">
          <t-input
            v-model="form.title"
            :maxlength="200"
            :placeholder="$t('contribution.submit.titlePlaceholder')"
          />
        </t-form-item>
        <t-form-item :label="$t('contribution.submit.contentLabel')">
          <t-textarea
            v-model="form.content"
            :autosize="{ minRows: 8, maxRows: 16 }"
            :maxlength="maxLength"
          />
        </t-form-item>
      </t-form>
    </div>
  </t-dialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { submitContribution } from '@/api/contribution'

const props = defineProps<{
  visible: boolean
  /** Prefilled content, usually the answer the person is looking at. */
  initialContent?: string
  sourceSessionId?: string
  sourceMessageId?: string
  maxLength?: number
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'submitted'): void
}>()

const { t } = useI18n()
const submitting = ref(false)
const form = reactive({ title: '', content: '' })
const maxLength = computed(() => props.maxLength || 20000)
const canSubmit = computed(() => form.content.trim().length > 0)

watch(
  () => props.visible,
  (open) => {
    if (open) {
      form.title = ''
      form.content = props.initialContent || ''
    }
  },
  { immediate: true },
)

function close() {
  emit('update:visible', false)
}

/** The request layer already lifts the server message to the top level. */
function errorText(err: unknown): string {
  return (err as { message?: string })?.message || t('contribution.submit.failed')
}

async function submit() {
  if (!canSubmit.value || submitting.value) return
  submitting.value = true
  try {
    await submitContribution({
      title: form.title.trim(),
      content: form.content.trim(),
      source_session_id: props.sourceSessionId,
      source_message_id: props.sourceMessageId,
    })
    MessagePlugin.success(t('contribution.submit.success'))
    emit('submitted')
    close()
  } catch (err) {
    MessagePlugin.error(errorText(err))
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped lang="less">
.contribute-dialog__hint {
  margin: 0 0 12px;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}
</style>