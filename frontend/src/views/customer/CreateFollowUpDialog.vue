<template>
  <t-dialog
    :visible="visible"
    :header="followUp ? t('followUp.create.editTitle') : t('followUp.create.title')"
    width="640px"
    placement="center"
    :close-on-overlay-click="false"
    :close-on-esc-keydown="!submitting"
    :close-btn="!submitting"
    destroy-on-close
    @close="close"
  >
    <form class="follow-up-create" novalidate @submit.prevent="submit">
      <div class="follow-up-create__field">
        <label class="follow-up-create__label">{{ t('followUp.create.fields.result') }}</label>
        <t-textarea
          :aria-label="t('followUp.create.fields.result')"
          v-model="form.result"
          :placeholder="t('followUp.create.placeholders.result')"
          :status="has('resultRequired', 'resultTooLong') ? 'error' : 'default'"
          :disabled="submitting"
          :autosize="{ minRows: 3, maxRows: 6 }"
          autofocus
        />
        <p v-if="has('resultRequired')" class="follow-up-create__error" role="alert">
          {{ t('followUp.create.resultRequired') }}
        </p>
        <p v-if="has('resultTooLong')" class="follow-up-create__error" role="alert">
          {{ t('followUp.create.resultTooLong', { max: FOLLOW_UP_LIMITS.result }) }}
        </p>
      </div>

      <div class="follow-up-create__field">
        <label class="follow-up-create__label">{{ t('followUp.create.fields.nextFollow') }}</label>
        <t-date-picker
          :aria-label="t('followUp.create.fields.nextFollow')"
          v-model="form.nextFollowAt"
          value-type="YYYY-MM-DD HH:mm:ss"
          format="YYYY-MM-DD HH:mm"
          enable-time-picker
          clearable
          :status="has('nextFollowAtRequired') ? 'error' : 'default'"
          :disabled="submitting"
        />
        <p v-if="has('nextFollowAtRequired')" class="follow-up-create__error" role="alert">
          {{ t('followUp.create.nextFollowAtRequired') }}
        </p>
      </div>

      <div class="follow-up-create__field">
        <label class="follow-up-create__label">{{ t('followUp.create.fields.note') }}</label>
        <t-textarea
          :aria-label="t('followUp.create.fields.note')"
          v-model="form.note"
          :placeholder="t('followUp.create.placeholders.note')"
          :status="has('noteTooLong') ? 'error' : 'default'"
          :disabled="submitting"
          :autosize="{ minRows: 2, maxRows: 4 }"
        />
        <p v-if="has('noteTooLong')" class="follow-up-create__error" role="alert">
          {{ t('followUp.create.noteTooLong', { max: FOLLOW_UP_LIMITS.note }) }}
        </p>
      </div>

      <div class="follow-up-create__actions">
        <t-button variant="outline" :disabled="submitting" @click="close">{{ t('common.cancel') }}</t-button>
        <t-button theme="primary" type="submit" :loading="submitting">
          {{ followUp ? t('followUp.create.update') : t('followUp.create.submit') }}
        </t-button>
      </div>
    </form>
  </t-dialog>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  createFollowUp,
  updateFollowUp,
  type FollowUp,
} from '@/api/followUp'

/** Limits enforced by the server (internal/types/follow_ups.go). */
export const FOLLOW_UP_LIMITS = {
  result: 5000,
  note: 2000,
} as const

type FollowUpFormError = 'resultRequired' | 'nextFollowAtRequired' | 'resultTooLong' | 'noteTooLong'

const props = defineProps<{
  visible: boolean
  customerId: string
  followUp?: FollowUp | null
}>()
const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'created', followUp: FollowUp): void
  (e: 'updated', followUp: FollowUp): void
}>()

const { t } = useI18n()

const form = reactive({
  result: '',
  nextFollowAt: '',
  note: '',
})
const errors = ref<FollowUpFormError[]>([])
const submitting = ref(false)

function has(...names: FollowUpFormError[]): boolean {
  return names.some((name) => errors.value.includes(name))
}

// Client-side mirror of the server rule (server stays the authority):
// result AND next follow-up date are both required; a missing field is
// named so the salesperson knows exactly what to fill in.
function validate(): FollowUpFormError[] {
  const found: FollowUpFormError[] = []
  if (form.result.trim() === '') found.push('resultRequired')
  if (form.nextFollowAt.trim() === '') found.push('nextFollowAtRequired')
  if (form.result.length > FOLLOW_UP_LIMITS.result) found.push('resultTooLong')
  if (form.note.length > FOLLOW_UP_LIMITS.note) found.push('noteTooLong')
  return found
}

function fillFromFollowUp(fu: FollowUp | null | undefined) {
  form.result = fu?.result || ''
  form.nextFollowAt = fu?.next_follow_at ? fu.next_follow_at.replace('T', ' ').slice(0, 19) : ''
  form.note = fu?.note || ''
  errors.value = []
}

watch(
  () => props.visible,
  (visible) => {
    if (visible) fillFromFollowUp(props.followUp)
  },
)

function close() {
  if (submitting.value) return
  emit('update:visible', false)
}

function toIso(value: string): string | null {
  if (value.trim() === '') return null
  const date = new Date(value.replace(' ', 'T'))
  if (Number.isNaN(date.getTime())) return null
  return date.toISOString()
}

async function submit() {
  errors.value = validate()
  if (errors.value.length > 0) return
  submitting.value = true
  try {
    const nextFollowAt = toIso(form.nextFollowAt)
    if (props.followUp) {
      const res = await updateFollowUp(props.customerId, props.followUp.id, {
        result: form.result.trim(),
        next_follow_at: nextFollowAt,
        clear_next_follow_at: nextFollowAt === null,
        note: form.note.trim(),
      })
      emit('updated', res.data)
      MessagePlugin.success(t('followUp.messages.updateSuccess'))
    } else {
      const res = await createFollowUp(props.customerId, {
        result: form.result.trim() || undefined,
        next_follow_at: nextFollowAt,
        note: form.note.trim() || undefined,
      })
      emit('created', res.data)
      MessagePlugin.success(t('followUp.messages.createSuccess'))
    }
    emit('update:visible', false)
    Object.assign(form, { result: '', nextFollowAt: '', note: '' })
    errors.value = []
  } catch (e: any) {
    MessagePlugin.error(
      e?.message ||
        (props.followUp ? t('followUp.messages.updateFailed') : t('followUp.messages.createFailed')),
    )
  } finally {
    submitting.value = false
  }
}
</script>
