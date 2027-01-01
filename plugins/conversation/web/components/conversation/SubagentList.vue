<script setup lang="ts">
import { computed, onActivated, onDeactivated, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { relTime } from '@/plugins/api/shared/format'
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'
import { subagentReplyNotice, type Subagent } from '../../lib/conversation/subagents'
import { agentStatuses, subagentAvatar } from './subagentDisplay'

const props = defineProps<{
  agents: readonly Subagent[]
  nested?: boolean
  filtered?: boolean
  partial?: boolean
  loading?: boolean
}>()
const emit = defineEmits<{ select: [key: string]; older: []; all: []; back: [] }>()
const { t } = useI18n()
const pageSize = 5
function summary(agent: Subagent) {
  const notice = subagentReplyNotice(agent)
  return notice ? t(notice) : agent.summary
}
const expanded = ref(new Set<Subagent['status']>())
const groups = computed(() => agentStatuses.map(status => ({
  status,
  label: t(`pages.conversation.subagents.status.${status}`),
  rows: props.agents.filter(agent => agent.status === status),
})).filter(group => group.rows.length))
const scroller = ref<HTMLElement>()
let position = 0
let active = false
function rememberScroll() {
  if (active && scroller.value?.isConnected) position = scroller.value.scrollTop
}
onDeactivated(() => { active = false })
onActivated(() => {
  active = true
  const el = scroller.value
  if (!el) return
  el.scrollTop = position
  el.focus({ preventScroll: true })
})
</script>

<template>
  <div ref="scroller" data-testid="subagents-list" @scroll.passive="rememberScroll" tabindex="-1" class="scroll-area min-h-0 flex-1 overflow-y-auto overscroll-contain px-3 pb-4">
    <div v-if="nested || filtered || partial" class="flex flex-wrap items-center gap-2 px-2.5 pt-3 text-xs text-txt3">
      <button v-if="nested" type="button" class="flex items-center gap-1 p-1 text-txt2" data-testid="subagents-back" @click="emit('back')">
        <Icon name="arrow-left" :size="14" />{{ t('pages.conversation.sideChat.title') }}
      </button>
      <template v-if="filtered">
        <span>{{ t('pages.conversation.subagents.thisTurn') }}</span>
        <button type="button" data-testid="subagents-all" class="ml-auto p-1 text-accent" @click="emit('all')">
          {{ t('pages.conversation.subagents.all') }}
        </button>
      </template>
      <span v-else-if="partial">{{ t('pages.conversation.subagents.partial') }}</span>
    </div>
    <section v-for="group in groups" :key="group.status" :aria-label="group.label">
      <h4 class="mx-2.5 mb-1 mt-4 flex items-center gap-1.5 text-[13px] text-txt3">
        <span v-if="group.status === 'running'" class="size-1.5 rounded-full bg-accent" />
        {{ group.label }} · {{ group.rows.length }}
      </h4>
      <button
        v-for="agent in group.rows.slice(0, expanded.has(group.status) ? undefined : pageSize)"
        :key="agent.key"
        type="button"
        data-testid="subagent-row"
        class="row flex w-full items-center gap-3 rounded-[10px] p-2.5 text-left"
        @click="emit('select', agent.key)"
      >
        <SessionAvatarIcon :avatar="subagentAvatar(agent)" :size="22" />
        <span class="flex min-w-0 flex-1 flex-col gap-0.5">
          <span class="flex min-w-0 items-center gap-2">
            <span class="flex-1 truncate text-sm font-medium text-txt">{{ agent.name || t('pages.conversation.subagents.unnamed') }}</span>
            <time v-if="agent.updatedAt" class="text-xs text-txt3" :datetime="agent.updatedAt">{{ relTime(agent.updatedAt) }}</time>
            <Icon v-else name="chevron-right" :size="14" class="text-txt3" />
          </span>
          <span v-if="agent.summary || agent.status === 'completed'" class="truncate text-[13px]" :class="agent.summary ? 'text-txt2' : 'text-txt3'">{{ summary(agent) }}</span>
        </span>
      </button>
      <button
        v-if="group.rows.length > pageSize"
        type="button"
        class="row ml-8 flex items-center gap-1 rounded-lg px-3 py-2 text-xs text-txt2"
        data-testid="subagents-more"
        :aria-expanded="expanded.has(group.status)"
        @click="expanded.has(group.status) ? expanded.delete(group.status) : expanded.add(group.status)"
      >
        {{ expanded.has(group.status) ? t('pages.conversation.subagents.collapse') : t('pages.conversation.subagents.more', { count: group.rows.length - pageSize }) }}
        <Icon name="chevron-down" :size="13" :class="{ 'rotate-180': expanded.has(group.status) }" />
      </button>
    </section>
    <button v-if="partial && !filtered" type="button" data-testid="subagents-older" :disabled="loading" class="row mt-2 w-full rounded-lg py-2 text-xs text-txt2" @click="emit('older')">
      {{ t(loading ? 'pages.chatNavigation.loadingEarlier' : 'pages.chatNavigation.loadEarlier') }}
    </button>
  </div>
</template>

<style scoped>
.row:hover, .row:focus-visible { background: rgb(var(--c-txt) / .045); }
</style>
