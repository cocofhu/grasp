<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ConversationStatus } from '@/plugins/api/transport/apiTypes'

const props = defineProps<{ status: ConversationStatus; busy?: boolean }>()
const { t } = useI18n()
const label = computed(() => (props.busy && props.status === 'running' ? t('pages.conversation.phase.running') : t(`pages.conversation.status.${props.status}`)))
</script>

<template>
  <span
    class="conversation-dot"
    :class="[`conversation-dot--${status}`, { 'conversation-dot--busy': busy && status === 'running' }]"
    :title="label"
    role="img"
    :aria-label="label"
  />
</template>

<style scoped>
.conversation-dot {
  position: relative;
  display: inline-block;
  width: 8px;
  height: 8px;
  flex-shrink: 0;
  border-radius: 999px;
  background: rgb(var(--c-txt3) / 0.5);
}
.conversation-dot--running {
  background: rgb(var(--c-ok));
}
.conversation-dot--starting {
  background: rgb(var(--c-warn));
  animation: conversation-dot-pulse 1.4s ease-in-out infinite;
}
.conversation-dot--error {
  background: rgb(var(--c-err));
}
.conversation-dot--closing {
  background: rgb(var(--c-txt3));
  animation: conversation-dot-pulse 1.4s ease-in-out infinite;
}
.conversation-dot--closed {
  background: transparent;
  box-shadow: inset 0 0 0 1.5px rgb(var(--c-txt3));
}
.conversation-dot--busy::after {
  position: absolute;
  inset: -3px;
  border: 1.5px solid rgb(var(--c-ok) / 0.55);
  border-radius: 999px;
  animation: conversation-dot-ring 1.6s ease-out infinite;
  content: '';
}
@keyframes conversation-dot-pulse {
  50% {
    opacity: 0.4;
  }
}
@keyframes conversation-dot-ring {
  from {
    opacity: 1;
    transform: scale(0.7);
  }
  to {
    opacity: 0;
    transform: scale(1.5);
  }
}
@media (prefers-reduced-motion: reduce) {
  .conversation-dot--starting,
  .conversation-dot--closing,
  .conversation-dot--busy::after {
    animation: none;
  }
}
</style>
