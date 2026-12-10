<template>
  <div class="message-channels">
    <div class="header" style="--wails-draggable: drag">
      <div class="header-title" style="--wails-draggable: drag">
        <h2 style="--wails-draggable: drag">
          <t-icon name="chat-message" size="24px" />
          {{ $t('messageChannels.title') }}
        </h2>
        <p class="header-subtitle" style="--wails-draggable: drag">{{ $t('messageChannels.subtitle') }}</p>
      </div>
    </div>

    <div class="channels-main">
      <section class="quick-start">
        <h3 class="quick-start__title">{{ $t('messageChannels.quickTitle') }}</h3>
        <ol class="quick-start__steps">
          <li>{{ $t('messageChannels.step1') }}</li>
          <li>{{ $t('messageChannels.step2') }}</li>
          <li>{{ $t('messageChannels.step3') }}</li>
        </ol>

        <div class="platform-grid">
          <button
            v-for="p in PLATFORMS"
            :key="p.value"
            type="button"
            class="platform-tile"
            :disabled="!isAdmin"
            :data-platform="p.value"
            @click="startConnect(p.value)"
          >
            <img class="platform-tile__logo" :src="p.logo" :alt="$t(`messageChannels.names.${p.value}`)" />
            <span class="platform-tile__body">
              <span class="platform-tile__name">{{ $t(`messageChannels.names.${p.value}`) }}</span>
              <span class="platform-tile__hint">{{ $t(`messageChannels.hints.${p.value}`) }}</span>
            </span>
            <span class="platform-tile__action">{{ $t('messageChannels.connect') }}</span>
          </button>
        </div>
        <p v-if="!isAdmin" class="quick-start__admin-note">{{ $t('messageChannels.adminOnly') }}</p>
      </section>

      <IMChannelPanel ref="panelRef" v-model:filter-agent-id="filterAgentId" :platforms="PLATFORM_VALUES" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import IMChannelPanel from '@/components/IMChannelPanel.vue'
import { useAuthStore } from '@/stores/auth'
import type { IMChannel } from '@/api/agent'
import wecomLogo from '@/assets/img/im/wecom.svg'
import wechatLogo from '@/assets/img/im/wechat.svg'
import dingtalkLogo from '@/assets/img/im/dingtalk.svg'
import feishuLogo from '@/assets/img/im/feishu.svg'
import qqbotLogo from '@/assets/img/im/qqbot.png'
import telegramLogo from '@/assets/img/im/telegram.svg'

type IMPlatform = IMChannel['platform']

// The six chat apps this page offers; the panel's create drawer is restricted
// to the same list so users are never shown platforms we do not promote here.
const PLATFORMS: Array<{ value: IMPlatform; logo: string }> = [
  { value: 'wecom', logo: wecomLogo },
  { value: 'wechat', logo: wechatLogo },
  { value: 'dingtalk', logo: dingtalkLogo },
  { value: 'feishu', logo: feishuLogo },
  { value: 'qqbot', logo: qqbotLogo },
  { value: 'telegram', logo: telegramLogo },
]
const PLATFORM_VALUES = PLATFORMS.map((p) => p.value)

const authStore = useAuthStore()
const isAdmin = computed(() => authStore.hasRole('admin'))

const filterAgentId = ref('')
const panelRef = ref<InstanceType<typeof IMChannelPanel> | null>(null)

function startConnect(platform: IMPlatform) {
  panelRef.value?.openCreateFor(platform)
}
</script>

<style scoped lang="less">
@import (reference) '@/components/css/resource-card.less';

.message-channels { .resource-list-content(); }

.header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
  flex-shrink: 0;

  .header-title {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  h2 {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
    color: var(--td-text-color-primary);
    font-family: var(--app-font-family);
    font-size: var(--app-text-4xl);
    font-weight: 600;
    line-height: 32px;
  }
}

.header-subtitle {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
  line-height: 20px;
}

.channels-main {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding-bottom: var(--app-space-6);
}

.quick-start {
  margin-bottom: var(--app-space-6);
}

.quick-start__title {
  margin: 0 0 var(--app-space-2);
  color: var(--td-text-color-primary);
  font-size: var(--app-text-lg);
  font-weight: 600;
}

.quick-start__steps {
  margin: 0 0 var(--app-space-4);
  padding-left: 1.4em;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-base);
  line-height: 1.8;
}

.quick-start__admin-note {
  margin: var(--app-space-3) 0 0;
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
}

.platform-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: var(--app-space-3);
}

.platform-tile {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-lg);
  text-align: left;
  cursor: pointer;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;

  &:hover:not(:disabled) {
    border-color: var(--td-brand-color);
  }

  &:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 2px;
  }

  &:disabled {
    cursor: not-allowed;
    opacity: 0.6;
  }
}

.platform-tile__logo {
  flex-shrink: 0;
  width: 36px;
  height: 36px;
  object-fit: contain;
}

.platform-tile__body {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 2px;
}

.platform-tile__name {
  color: var(--td-text-color-primary);
  font-size: var(--app-text-md);
  font-weight: 600;
}

.platform-tile__hint {
  color: var(--td-text-color-secondary);
  font-size: var(--app-text-sm);
  line-height: 1.4;
}

.platform-tile__action {
  flex-shrink: 0;
  color: var(--td-brand-color);
  font-size: var(--app-text-base);
  white-space: nowrap;
}
</style>
