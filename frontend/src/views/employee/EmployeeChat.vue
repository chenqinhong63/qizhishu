<template>
  <div class="employee-shell">
    <aside class="employee-side">
      <div class="employee-side__brand">
        <img class="employee-side__logo" src="@/assets/img/qizhishu.svg" alt="企知枢">
      </div>
      <t-button block theme="primary" class="employee-side__new" @click="startNewChat">
        <template #icon><t-icon name="add" /></template>
        {{ $t('employee.newChat') }}
      </t-button>

      <div class="employee-side__title">{{ $t('employee.history') }}</div>
      <div class="employee-side__list">
        <div v-if="sessions.length === 0" class="employee-side__empty">{{ $t('employee.noHistory') }}</div>
        <div
          v-for="item in sessions"
          :key="item.id"
          class="employee-session"
          :class="{ 'is-active': item.id === sessionId }"
          @click="openSession(item.id)"
        >
          <span class="employee-session__title">{{ item.title || $t('employee.untitled') }}</span>
          <t-popconfirm :content="$t('employee.deleteConfirm')" @confirm="removeSession(item.id)">
            <t-icon name="delete" class="employee-session__delete" @click.stop />
          </t-popconfirm>
        </div>
      </div>

      <div class="employee-side__footer">
        <t-button v-if="canContribute" block variant="outline" @click="mineVisible = true">
          <template #icon><t-icon name="root-list" /></template>
          {{ $t('contribution.mine.title') }}
        </t-button>
        <div class="employee-side__user">
          <span class="employee-side__name" :title="userName">{{ userName }}</span>
          <t-button size="small" variant="text" theme="default" @click="logout">
            <template #icon><t-icon name="logout" /></template>
            {{ $t('auth.logout') }}
          </t-button>
        </div>
      </div>
    </aside>

    <main class="employee-main">
      <header class="employee-main__bar">
        <span class="employee-main__heading">{{ $t('employee.title') }}</span>
        <t-select
          v-if="agents.length > 1"
          v-model="selectedAgentId"
          class="employee-main__agent"
          size="small"
          :options="agentOptions"
          :placeholder="$t('employee.agentLabel')"
          @change="onAgentChange"
        />
        <span v-else-if="agents.length === 1" class="employee-main__agent-name">{{ agents[0].name }}</span>
        <div class="employee-main__actions">
          <t-button variant="text" shape="square" :title="$t('employee.newChat')" @click="startNewChat">
            <template #icon><t-icon name="add" /></template>
          </t-button>
          <t-button v-if="canContribute" variant="text" shape="square" :title="$t('contribution.mine.title')" @click="mineVisible = true">
            <template #icon><t-icon name="root-list" /></template>
          </t-button>
          <t-button variant="text" shape="square" :title="$t('auth.logout')" @click="logout">
            <template #icon><t-icon name="logout" /></template>
          </t-button>
        </div>
      </header>

      <div v-if="agentsLoading" class="employee-main__state">
        <t-loading size="small" />
      </div>
      <div v-else-if="agents.length === 0" class="employee-main__state">
        <t-icon name="chat-bubble-error" size="40px" />
        <h3>{{ $t('employee.noAgents') }}</h3>
        <p>{{ $t('employee.noAgentsDesc') }}</p>
      </div>

      <template v-else>
        <div ref="scrollContainer" class="employee-chat__scroll" @scroll="handleScroll">
          <div class="employee-chat__messages">
            <div v-if="messagesList.length === 0 && !historyLoading" class="employee-welcome">
              <h2>{{ $t('employee.welcomeTitle') }}</h2>
              <p>{{ $t('employee.welcomeDesc') }}</p>
            </div>

            <div
              v-for="(message, index) in messagesList"
              :key="(message.id as string) || `${message.role}-${message.created_at}-${index}`"
              class="employee-row"
            >
              <div v-if="message.role === 'user'" class="employee-user">
                <div class="employee-user__bubble">{{ String(message.content || '') }}</div>
              </div>
              <EmployeeBotMessage
                v-else-if="message.role === 'assistant' && shouldRenderAssistantMessage(message)"
                :session="message as any"
                :contributable="canContribute"
                @contribute="(text: string) => openContribute(text, message)"
              />
            </div>

            <div v-if="showTyping" class="employee-typing" role="status" :aria-label="$t('employee.thinking')">
              <span class="employee-typing__spinner" aria-hidden="true" />
            </div>
          </div>
        </div>

        <transition name="employee-fade">
          <div v-show="userHasScrolledUp" class="employee-scroll-btn" @click="onClickScrollToBottom">
            <t-icon name="chevron-down" />
          </div>
        </transition>

        <div class="employee-chat__input">
          <EmbedInputField
            :is-replying="isReplying"
            @send-msg="onSendMsg"
            @stop-generation="handleStopGeneration"
          />
        </div>
      </template>
    </main>

    <ContributeDialog
      v-model:visible="contributeVisible"
      :initial-content="contributeContent"
      :source-session-id="sessionId"
      :source-message-id="contributeMessageId"
      :max-length="contributionMaxLength"
    />
    <MyContributions v-model:visible="mineVisible" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import EmbedInputField from '@/components/EmbedInputField.vue'
import EmployeeBotMessage from '@/views/employee/EmployeeBotMessage.vue'
import ContributeDialog from '@/views/employee/ContributeDialog.vue'
import MyContributions from '@/views/employee/MyContributions.vue'
import { useEmployeeChatSession } from '@/composables/useEmployeeChatSession'
import { createSessions, delSession, getSessionsList } from '@/api/chat'
import { logout as logoutApi } from '@/api/auth'
import { getContributionConfig, listEmployeeAgents, type EmployeeAgent } from '@/api/contribution'
import { useAuthStore } from '@/stores/auth'

// The whole workspace UI of an employee: ask questions, read answers, and
// propose content for the knowledge base. It deliberately shares no screen
// with the workspace console, whose first requests (knowledge base lists and
// so on) an employee is not allowed to make.

const AGENT_KEY = 'employee_agent_id'

const router = useRouter()
const { t } = useI18n()
const authStore = useAuthStore()

const agents = ref<EmployeeAgent[]>([])
const agentsLoading = ref(true)
const selectedAgentId = ref('')
const sessionId = ref('')
const sessions = ref<Array<{ id: string; title: string }>>([])

const contributionEnabled = ref(false)
const contributionMaxLength = ref(20000)
// Only administrators may propose content (the backend enforces it too);
// employees keep the read-only config so this hides the entry for them.
const canContribute = computed(() => contributionEnabled.value && authStore.hasRole('admin'))
const contributeVisible = ref(false)
const contributeContent = ref('')
const contributeMessageId = ref('')
const mineVisible = ref(false)

const userName = computed(() => authStore.user?.username || authStore.user?.email || '')
const agentOptions = computed(() => agents.value.map((a) => ({ label: a.name, value: a.id })))
const selectedAgent = computed(() => agents.value.find((a) => a.id === selectedAgentId.value) || null)
const agentIdRef = computed(() => selectedAgentId.value)
const agentModeRef = computed(() => selectedAgent.value?.agent_mode || '')

const {
  messagesList,
  loading,
  isReplying,
  historyLoading,
  scrollContainer,
  userHasScrolledUp,
  shouldRenderAssistantMessage,
  shouldShowGlobalTypingIndicator,
  handleScroll,
  onClickScrollToBottom,
  sendMsg,
  handleStopGeneration,
} = useEmployeeChatSession({
  sessionId,
  agentId: agentIdRef,
  agentMode: agentModeRef,
  onSessionTitle: (title) => {
    const current = sessions.value.find((s) => s.id === sessionId.value)
    if (current) current.title = title
    else void loadSessions()
  },
  onTurnComplete: () => void loadSessions(),
})

const showTyping = computed(() => shouldShowGlobalTypingIndicator(messagesList, loading.value))

async function loadSessions() {
  try {
    const res: any = await getSessionsList(1, 50)
    sessions.value = (res?.data || []).map((s: any) => ({ id: s.id, title: s.title }))
  } catch (err) {
    console.error('Failed to load sessions:', err)
  }
}

async function loadAgents() {
  agentsLoading.value = true
  try {
    agents.value = await listEmployeeAgents()
    const remembered = localStorage.getItem(AGENT_KEY)
    const pick = agents.value.find((a) => a.id === remembered) || agents.value[0]
    selectedAgentId.value = pick?.id || ''
  } catch (err) {
    MessagePlugin.error((err as { message?: string })?.message || t('employee.loadFailed'))
  } finally {
    agentsLoading.value = false
  }
}

async function loadContributionConfig() {
  try {
    const cfg = await getContributionConfig()
    contributionEnabled.value = cfg.enabled
    contributionMaxLength.value = cfg.max_content_length || 20000
  } catch {
    contributionEnabled.value = false
  }
}

function onAgentChange(value: unknown) {
  localStorage.setItem(AGENT_KEY, String(value))
  startNewChat()
}

function startNewChat() {
  sessionId.value = ''
}

function openSession(id: string) {
  if (id !== sessionId.value) sessionId.value = id
}

async function removeSession(id: string) {
  try {
    await delSession(id)
    sessions.value = sessions.value.filter((s) => s.id !== id)
    if (sessionId.value === id) startNewChat()
  } catch (err) {
    MessagePlugin.error((err as { message?: string })?.message || t('employee.deleteFailed'))
  }
}

async function onSendMsg(query: string, _images: File[], _files: File[], onPrepared: () => void) {
  const text = query.trim()
  if (!text || isReplying.value || !selectedAgentId.value) return
  if (!sessionId.value) {
    try {
      const res: any = await createSessions({})
      const id = res?.data?.id
      if (!id) throw new Error(t('employee.startFailed'))
      sessionId.value = id
      // Let the session watcher reset the list before the question is added.
      await nextTick()
    } catch (err) {
      MessagePlugin.error((err as { message?: string })?.message || t('employee.startFailed'))
      return
    }
  }
  onPrepared()
  await sendMsg(text)
}

function openContribute(text: string, message: Record<string, unknown>) {
  contributeContent.value = text
  contributeMessageId.value = String(message.id || '')
  contributeVisible.value = true
}

async function logout() {
  try {
    await logoutApi()
  } catch (err) {
    console.error('logout failed:', err)
  }
  authStore.logout()
  MessagePlugin.success(t('auth.logout'))
  router.push('/login')
}

onMounted(async () => {
  await Promise.all([loadAgents(), loadSessions(), loadContributionConfig()])
})
</script>

<style scoped lang="less">
.employee-shell {
  display: flex;
  height: 100vh;
  width: 100%;
  background: var(--td-bg-color-page);
  color: var(--td-text-color-primary);
}

.employee-side {
  width: 260px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px 12px;
  box-sizing: border-box;
  background: var(--td-bg-color-container);
  border-right: 1px solid var(--td-component-stroke);
}

.employee-side__brand {
  padding: 0 4px 4px;
}

.employee-side__logo {
  height: 28px;
}

.employee-side__title {
  padding: 4px 6px 0;
  font-size: var(--app-text-sm, 12px);
  color: var(--td-text-color-placeholder);
}

.employee-side__list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.employee-side__empty {
  padding: 24px 6px;
  text-align: center;
  color: var(--td-text-color-placeholder);
  font-size: var(--app-text-md);
}

.employee-session {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  border-radius: var(--app-radius-sm, 8px);
  cursor: pointer;

  &:hover,
  &.is-active {
    background: var(--td-bg-color-container-hover);
  }

  &.is-active {
    font-weight: 600;
  }

  &:hover .employee-session__delete {
    opacity: 1;
  }
}

.employee-session__title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--app-text-md);
}

.employee-session__delete {
  opacity: 0;
  color: var(--td-text-color-placeholder);

  &:hover {
    color: var(--td-error-color);
  }
}

.employee-side__footer {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.employee-side__user {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.employee-side__name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.employee-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  position: relative;
}

.employee-main__bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 20px;
}

.employee-main__heading {
  font-weight: 600;
  font-size: var(--app-text-xl);
}

.employee-main__agent {
  width: 200px;
}

.employee-main__actions {
  display: none;
  margin-left: auto;
  gap: 4px;
}

.employee-main__agent-name {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-md);
}

.employee-main__state {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--td-text-color-secondary);

  h3 {
    margin: 4px 0 0;
    color: var(--td-text-color-primary);
  }

  p {
    margin: 0;
  }
}

.employee-chat__scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.employee-chat__messages {
  display: flex;
  flex-direction: column;
  gap: 20px;
  max-width: 800px;
  margin: 0 auto;
  padding: 12px 20px 0;
  box-sizing: border-box;
}

.employee-welcome {
  padding: 12vh 0 0;
  text-align: center;

  h2 {
    margin: 0 0 8px;
  }

  p {
    margin: 0;
    color: var(--td-text-color-secondary);
  }
}

.employee-row {
  display: flex;
  flex-direction: column;
  width: 100%;
}

.employee-user {
  display: flex;
  justify-content: flex-end;
}

.employee-user__bubble {
  max-width: 80%;
  padding: 10px 14px;
  border-radius: 14px 14px 4px 14px;
  background: color-mix(in srgb, var(--td-brand-color) 10%, var(--td-bg-color-container));
  white-space: pre-wrap;
  word-break: break-word;
  line-height: 1.55;
}

.employee-typing {
  min-height: 28px;
  display: flex;
  align-items: center;
  padding-left: 4px;
}

.employee-typing__spinner {
  width: 12px;
  height: 12px;
  box-sizing: border-box;
  border: 1.5px solid var(--td-component-stroke);
  border-top-color: var(--td-text-color-secondary);
  border-radius: 50%;
  animation: employee-spin calc(var(--app-motion-slow) * 3) linear infinite;
}

@keyframes employee-spin {
  to {
    transform: rotate(360deg);
  }
}

.employee-chat__input {
  flex-shrink: 0;
  max-width: 800px;
  width: 100%;
  margin: 0 auto;
  padding: 8px 20px 20px;
  box-sizing: border-box;
}

.employee-scroll-btn {
  position: absolute;
  left: 50%;
  bottom: 120px;
  transform: translateX(-50%);
  width: 36px;
  height: 36px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.1);
  cursor: pointer;
  color: var(--td-text-color-secondary);
}

.employee-fade-enter-active,
.employee-fade-leave-active {
  transition: opacity var(--app-motion-base) ease;
}

.employee-fade-enter-from,
.employee-fade-leave-to {
  opacity: 0;
}

@media (max-width: 768px) {
  .employee-side {
    display: none;
  }

  .employee-main__actions {
    display: flex;
  }
}
</style>
