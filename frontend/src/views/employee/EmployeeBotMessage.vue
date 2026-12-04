<template>
  <div class="employee-bot-msg">
    <div v-if="hasContent" ref="mdRoot" class="content-wrapper">
      <div class="ai-markdown-template markdown-content" v-stable-html="renderedHTML" />
    </div>
    <div v-if="canContribute" class="employee-bot-msg__actions">
      <t-button size="small" variant="text" theme="default" @click="emit('contribute', answerText)">
        <template #icon><t-icon name="upload" /></template>
        {{ $t('employee.contributeAction') }}
      </t-button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import 'katex/dist/katex.min.css'
import {
  sanitizeMarkdownHTML,
  safeMarkdownToHTML,
  createSafeImage,
  isValidImageURL,
} from '@/utils/security'
import { createChatMarkdownRenderer, renderChatMarkdown } from '@/utils/chatMarkdownRenderer'
import { useTypewriter } from '@/composables/useTypewriter'
import { vStableHtml } from '@/directives/stableHtml'

// One answer of the employee chat. It shows the answer text only: no retrieval
// trace, tool timeline, source previews or document links, because those
// resolve to knowledge the employee has no access to.

type AnswerEvent = { type?: string; superseded?: boolean; content?: string }
type AnswerSession = {
  content?: string
  is_completed?: boolean
  agentEventStream?: AnswerEvent[]
}

const props = defineProps<{
  session: AnswerSession
  /** Whether the "submit to review" action is offered on a finished answer. */
  contributable?: boolean
}>()

const emit = defineEmits<{ (e: 'contribute', content: string): void }>()

const markdownRenderer = createChatMarkdownRenderer({
  imageRenderer: ({ href, title, text }) => createSafeImage(href, text || '', title || ''),
  isValidImageUrl: isValidImageURL,
})

// Plain content when the message carries it, else the answer events of the
// stream (the stream handler keeps the final text there while it runs).
const answerText = computed(() => {
  const direct = String(props.session?.content || '')
  if (direct.trim()) return direct
  let out = ''
  for (const e of props.session?.agentEventStream || []) {
    if (e.type === 'answer' && !e.superseded && e.content) out += e.content
  }
  return out
})

const hasContent = computed(() => answerText.value.trim().length > 0)
const canContribute = computed(
  () => Boolean(props.contributable) && Boolean(props.session?.is_completed) && hasContent.value,
)

const { displayed: typedAnswer } = useTypewriter(
  () => answerText.value,
  () => Boolean(props.session?.is_completed),
)

const renderedHTML = computed(() => {
  const text = typedAnswer.value
  if (!text.trim()) return ''
  return renderChatMarkdown(text, {
    renderer: markdownRenderer,
    escapeMarkdown: safeMarkdownToHTML,
    sanitizeHtml: sanitizeMarkdownHTML,
    streaming: !props.session?.is_completed,
  })
})
</script>

<style scoped lang="less">
@import '../../components/css/chat-markdown.less';
@import '../../components/css/chat-citations.less';

.employee-bot-msg {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-xl);
  max-width: 100%;
  box-sizing: border-box;
}

.content-wrapper {
  padding: 2px 0;
}

.markdown-content {
  .chat-markdown-typography();
  .chat-citation-pills();
}

.employee-bot-msg__actions {
  margin-top: 4px;
}
</style>