<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'
import type { Subagent } from '../../lib/conversation/subagents'
import { agentStatuses, subagentAvatar } from './subagentDisplay'

const props = defineProps<{ agents: readonly Subagent[]; menu?: boolean }>()
const { t } = useI18n()
const counts = computed(() => agentStatuses.flatMap(status => {
  const count = props.agents.filter(agent => agent.status === status).length
  return count ? [t(`pages.conversation.subagents.count.${status}`, { count })] : []
}).join(' · '))
</script>

<template>
  <button type="button" class="summary" :class="{ inline: !menu }" :title="counts">
    <span class="flex shrink-0 gap-0.5">
      <SessionAvatarIcon v-for="agent in agents.slice(0, 4)" :key="agent.key" :avatar="subagentAvatar(agent)" :size="17" />
    </span>
    <span v-if="!menu" class="text-txt">{{ t('pages.conversation.subagents.title') }}</span>
    <span class="flex min-w-0 items-center gap-1.5 text-xs">
      <span v-if="agents.some(a => a.status === 'running')" class="size-1.5 shrink-0 rounded-full bg-accent" />
      <span class="truncate">{{ counts }}</span>
    </span>
    <Icon name="chevron-right" :size="14" class="shrink-0" />
  </button>
</template>

<style scoped>
.summary { display: flex; align-items: center; gap: 9px; max-width: 100%; border-radius: 9px; color: rgb(var(--c-txt2)); font-size: 13px; line-height: 20px; }
.summary.inline { padding: 6px 7px; margin-left: -7px; }
.summary.inline:hover { background: rgb(var(--c-txt) / .045); }
</style>
