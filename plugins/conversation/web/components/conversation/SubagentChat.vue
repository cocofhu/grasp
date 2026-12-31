<script setup lang="ts">
import { computed, onActivated, onDeactivated, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'
import { useChatTailScroll } from '../../lib/chat/chatScroll'
import { subagentMetadata, type Subagent } from '../../lib/conversation/subagents'
import ChatMessageMeta from '../chat/ChatMessageMeta.vue'
import ConversationTurns from './ConversationTurns.vue'
import { subagentAvatar } from './subagentDisplay'

const props = defineProps<{ agent: Subagent; agents: readonly Subagent[]; online: boolean }>()
const emit = defineEmits<{ back: []; change: [key: string] }>()
const { t } = useI18n()
const name = computed(() => props.agent.name || t('pages.conversation.subagents.unnamed'))
const reply = computed(() => props.agent.turns.find(turn => turn.role === 'agent'))
const { scroller, followBottom, onScroll, scrollDown } = useChatTailScroll()
let position = 0
let active = false

function escape(event: KeyboardEvent) {
  if (event.isComposing || event.defaultPrevented) return
  event.preventDefault()
  event.stopPropagation()
  emit('back')
}
// KeepAlive detaches the scroller before onDeactivated runs.
onDeactivated(() => { active = false })
function rememberScroll() {
  if (!active || !scroller.value?.isConnected) return
  position = scroller.value.scrollTop
  onScroll()
}
onActivated(() => {
  active = true
  const el = scroller.value
  if (!el) return
  el.scrollTop = followBottom.value ? el.scrollHeight : position
  el.focus({ preventScroll: true })
})
watch(() => props.agent.turns, () => { if (active) scrollDown() }, { deep: true })
</script>

<template>
  <section class="chat-pane flex min-h-0 min-w-0 flex-1 flex-col" data-testid="subagent-chat" :aria-label="name" @keydown.esc="escape">
    <header class="flex items-center justify-between gap-2 py-2 pl-2.5 pr-4 text-xs text-txt2">
      <div class="flex min-w-0 items-center gap-1">
        <button type="button" data-testid="subagent-back" class="rounded-lg p-1.5 hover:bg-elevated" :aria-label="t('pages.conversation.subagents.back')" @click="emit('back')">
          <Icon name="arrow-left" :size="16" />
        </button>
        <ConversationPickerShell test-id="subagent-switch" :label="name" :panel-width="260" panel-align="start" content-role="group" compact flat>
          <template #trigger><SessionAvatarIcon :avatar="subagentAvatar(agent)" :size="17" /></template>
          <template #default="{ close }">
            <div class="px-2 pb-1.5 pt-2 text-xs text-txt3">{{ t('pages.conversation.subagents.switch') }}</div>
            <button
              v-for="item in agents"
              :key="item.key"
              type="button"
              data-picker-opt
              data-testid="subagent-switch-option"
              :aria-pressed="item.key === agent.key"
              @click="close(); emit('change', item.key)"
            >
              <SessionAvatarIcon :avatar="subagentAvatar(item)" :size="17" />
              <span class="min-w-0 flex-1 truncate">{{ item.name || t('pages.conversation.subagents.unnamed') }}</span>
              <Icon v-if="item.key === agent.key" name="check" :size="15" />
              <span v-else-if="item.status === 'running'" class="size-1.5 rounded-full bg-accent" />
            </button>
          </template>
        </ConversationPickerShell>
      </div>
      <span class="flex shrink-0 items-center gap-1.5 text-txt3" role="status" data-testid="subagent-status">
        <span class="size-1.5 rounded-full" :class="{
          running: 'bg-accent', completed: 'bg-ok', failed: 'bg-err', cancelled: 'bg-warn', unknown: 'bg-txt3',
        }[agent.status]" />
        {{ t(`pages.conversation.subagents.status.${agent.status}`) }}
      </span>
    </header>
    <div
      ref="scroller"
      tabindex="-1"
      role="log"
      data-testid="conversation-transcript"
      class="chat-pane-transcript scroll-area min-h-0 flex-1 overflow-y-auto"
      @scroll.passive="rememberScroll"
    >
      <div class="chat-pane-column space-y-6">
        <ConversationTurns v-if="agent.turns.length" :turns="agent.turns" :online="online" />
        <div v-if="agent.status === 'completed' && !reply?.text" class="text-sm text-txt2">
          {{ t('pages.conversation.subagents.noReply') }}
          <ChatMessageMeta v-if="!reply" :metadata="subagentMetadata(agent)" />
        </div>
        <p v-else-if="!agent.turns.length" class="text-sm text-txt2">{{ agent.summary || t('pages.conversation.subagents.empty') }}</p>
      </div>
    </div>
  </section>
</template>
