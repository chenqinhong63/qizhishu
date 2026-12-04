import { ref, reactive, watch, nextTick, onUnmounted, type Ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useStream } from '@/api/chat/streame'
import { getMessageList, stopSession } from '@/api/chat'
import { historyHasMoreAfterAttempt } from '@/utils/historyPagination'
import { useChatStreamHandler } from '@/composables/useChatStreamHandler'
import { useStickyBottomOnResize } from '@/composables/useStickyBottomOnResize'
import { AGENT_MODE_SMART_REASONING } from '@/api/agent'

/**
 * Chat session for the employee shell: plain question and answer against one
 * agent the workspace opened to employees. It is the embed chat session with
 * the embed transport swapped for the normal session endpoints, and without
 * attachments, web search, suggestions or prompt cards: an employee run cannot
 * use them, the server strips them anyway, so the client does not offer them.
 *
 * The knowledge scope is never sent. The server takes it from the agent's own
 * configuration.
 */
export function useEmployeeChatSession(options: {
  sessionId: Ref<string>
  agentId: Ref<string>
  /** 'smart-reasoning' agents use the agent endpoint, the rest the plain one. */
  agentMode: Ref<string>
  onSessionTitle?: (title: string) => void
  onTurnComplete?: (message: Record<string, unknown>) => void
}) {
  const { onChunk, error, startStream, stopStream } = useStream()

  const isAgentStreamSession = () => options.agentMode.value === AGENT_MODE_SMART_REASONING

  const limit = ref(20)
  const messagesList = reactive<Record<string, unknown>[]>([])
  const isReplying = ref(false)
  const currentAssistantMessageId = ref('')
  const isFirstEnter = ref(true)
  const loading = ref(false)
  const historyLoading = ref(true)
  const historyLoadingMore = ref(false)
  const hasMoreHistory = ref(true)
  const created_at = ref('')
  const fullContent = ref('')
  const scrollContainer = ref<HTMLElement | null>(null)
  const userHasScrolledUp = ref(false)
  const SCROLL_BOTTOM_THRESHOLD = 80

  const isNearBottom = () => {
    if (!scrollContainer.value) return true
    const { scrollTop, scrollHeight, clientHeight } = scrollContainer.value
    return scrollHeight - scrollTop - clientHeight < SCROLL_BOTTOM_THRESHOLD
  }

  const getUserQuery = (index: number) => {
    if (index <= 0) return ''
    const previous = messagesList[index - 1]
    return previous && previous.role === 'user' ? String(previous.content || '') : ''
  }

  const scrollToBottom = (force = false) => {
    if (!force && userHasScrolledUp.value) return
    nextTick(() => {
      if (scrollContainer.value) scrollContainer.value.scrollTop = scrollContainer.value.scrollHeight
    })
  }

  const onClickScrollToBottom = () => {
    userHasScrolledUp.value = false
    scrollToBottom(true)
  }

  useStickyBottomOnResize(scrollContainer, userHasScrolledUp)

  const {
    shouldRenderAssistantMessage,
    shouldShowGlobalTypingIndicator,
    handleMsgList,
    processStreamChunk,
    prepareForNewOutgoingMessage,
    markInFlightAssistantStopped,
  } = useChatStreamHandler({
    messagesList,
    loading,
    isReplying,
    currentAssistantMessageId,
    fullContent,
    isAgentStreamSession,
    scrollToBottom,
    onTurnComplete: options.onTurnComplete,
    onError: (message: string) => MessagePlugin.error(message),
    isFirstEnter,
    scrollContainer,
  })

  const debounce = <T extends (...args: never[]) => void>(fn: T, delay: number) => {
    let timer: ReturnType<typeof setTimeout>
    return (...args: Parameters<T>) => {
      clearTimeout(timer)
      timer = setTimeout(() => fn(...args), delay)
    }
  }

  const loadMessages = (
    data: { session_id: string; created_at: string; limit: number },
    isScrollType = false,
    scrollHeight?: number,
  ) => {
    if (isScrollType) {
      if (historyLoadingMore.value || !hasMoreHistory.value) return
      historyLoadingMore.value = true
    }
    getMessageList(data)
      .then(async (res: any) => {
        const batch = res?.data as Record<string, unknown>[] | undefined
        if (!batch?.length) {
          hasMoreHistory.value = historyHasMoreAfterAttempt(hasMoreHistory.value, {
            status: 'loaded',
            itemCount: 0,
            pageSize: limit.value,
            cursorAdvanced: false,
          })
          return
        }
        const nextCursor = String(batch[0].created_at)
        const cursorAdvanced = !(isScrollType && created_at.value && nextCursor === created_at.value)
        hasMoreHistory.value = historyHasMoreAfterAttempt(hasMoreHistory.value, {
          status: 'loaded',
          itemCount: batch.length,
          pageSize: limit.value,
          cursorAdvanced,
        })
        if (!cursorAdvanced) return
        created_at.value = nextCursor
        await handleMsgList(batch, isScrollType, scrollHeight)
      })
      .catch((err: unknown) => {
        console.error('Failed to load messages:', err)
        if (isScrollType) {
          hasMoreHistory.value = historyHasMoreAfterAttempt(hasMoreHistory.value, { status: 'failed' })
        }
      })
      .finally(() => {
        historyLoading.value = false
        historyLoadingMore.value = false
      })
  }

  const onChatScrollTop = () => {
    if (historyLoadingMore.value || !hasMoreHistory.value || !scrollContainer.value) return
    const { scrollTop, scrollHeight } = scrollContainer.value
    isFirstEnter.value = false
    if (scrollTop <= 0) {
      loadMessages(
        { session_id: options.sessionId.value, created_at: created_at.value, limit: limit.value },
        true,
        scrollHeight,
      )
    }
  }
  const debouncedScrollTop = debounce(onChatScrollTop, 500)

  let lastScrollTop = 0
  const handleScroll = () => {
    const el = scrollContainer.value
    if (el) {
      const currentTop = el.scrollTop
      if (currentTop < lastScrollTop - 1) {
        userHasScrolledUp.value = !isNearBottom()
      } else if (isNearBottom()) {
        userHasScrolledUp.value = false
      }
      lastScrollTop = currentTop
    }
    debouncedScrollTop()
  }

  const handleStopGeneration = () => {
    stopStream()
    markInFlightAssistantStopped(currentAssistantMessageId.value)
    const messageId = currentAssistantMessageId.value
    if (messageId) {
      stopSession(options.sessionId.value, messageId).catch((err: unknown) =>
        console.error('Failed to stop generation:', err),
      )
    }
    loading.value = false
    isReplying.value = false
  }

  const sendMsg = async (value: string) => {
    const query = value.trim()
    if (!query || !options.sessionId.value || !options.agentId.value) return
    stopStream()
    prepareForNewOutgoingMessage()
    isReplying.value = true
    loading.value = true

    messagesList.push({
      content: query,
      role: 'user',
      mentioned_items: [],
      images: [],
      attachments: [],
      channel: 'web',
      created_at: new Date().toISOString(),
    })
    userHasScrolledUp.value = false
    scrollToBottom(true)

    const agentEnabled = isAgentStreamSession()
    await startStream({
      session_id: options.sessionId.value,
      query,
      agent_enabled: agentEnabled,
      agent_id: options.agentId.value,
      method: 'POST',
      url: agentEnabled ? '/api/v1/agent-chat' : '/api/v1/knowledge-chat',
    })
  }

  watch(error, (newError) => {
    if (newError) {
      MessagePlugin.error(newError)
      isReplying.value = false
      loading.value = false
      currentAssistantMessageId.value = ''
    }
  })

  onChunk((data) => {
    if (data.response_type === 'session_title') {
      const title = String(data.content || (data.data as { title?: string })?.title || '').trim()
      if (title) options.onSessionTitle?.(title)
      return
    }
    processStreamChunk(data)
  })

  const resetAndLoad = (sid: string) => {
    stopStream()
    messagesList.splice(0)
    historyLoading.value = true
    historyLoadingMore.value = false
    hasMoreHistory.value = true
    created_at.value = ''
    loading.value = false
    isReplying.value = false
    currentAssistantMessageId.value = ''
    userHasScrolledUp.value = false
    isFirstEnter.value = true
    fullContent.value = ''
    if (!sid) {
      historyLoading.value = false
      return
    }
    loadMessages({ session_id: sid, created_at: '', limit: limit.value })
  }

  watch(() => options.sessionId.value, (sid) => resetAndLoad(sid), { immediate: true })

  onUnmounted(() => {
    stopStream()
    fullContent.value = ''
  })

  return {
    messagesList,
    loading,
    isReplying,
    historyLoading,
    scrollContainer,
    userHasScrolledUp,
    shouldRenderAssistantMessage,
    shouldShowGlobalTypingIndicator,
    getUserQuery,
    handleScroll,
    scrollToBottom,
    onClickScrollToBottom,
    sendMsg,
    handleStopGeneration,
  }
}