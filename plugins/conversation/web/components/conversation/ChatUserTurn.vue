<script setup lang="ts">
import { computed } from 'vue'
import { fmtTime } from '@/plugins/api/shared/format'
import { i18n } from '@/plugins/api/shared/i18n'
import type { ReferenceToken } from '../../contracts/referenceTokens'
import ChatCopyButton from '../chat/ChatCopyButton.vue'

const props = defineProps<{ copyText?: string; tokens?: ReferenceToken[]; stamp?: string }>()
const clockTime = computed(() => props.stamp ? new Date(props.stamp).toLocaleTimeString(i18n.global.locale.value, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }) : '')
const copyLabel = computed(() => i18n.global.t('pages.chatMessageInfo.copyMessage', 'Copy message'))
</script>

<template>
  <div class="chat-user-turn">
    <slot />
    <div v-if="copyText?.trim()" class="chat-user-actions" data-testid="chat-user-actions">
      <time v-if="stamp" :datetime="stamp" :title="fmtTime(stamp)" class="tabular-nums">{{ clockTime }}</time>
      <ChatCopyButton :text="copyText" :tokens="tokens" :label="copyLabel" tip-align="end" />
    </div>
  </div>
</template>

<style scoped>
.chat-user-turn { display: flex; min-width: 0; flex-direction: column; align-items: flex-end; }
.chat-user-actions {
  display: flex;
  min-height: 24px;
  align-items: center;
  gap: 4px;
  margin-top: 4px;
  color: rgb(var(--c-txt3));
  font-size: 11px;
  opacity: 0;
  transition: opacity var(--dur-ui);
}
.chat-user-turn:hover .chat-user-actions,
.chat-user-actions:has(:focus-visible) { opacity: 1; }
.chat-user-actions > time { position: relative; top: 1px; }
@media (hover: none) { .chat-user-actions { opacity: 1; } }
</style>
