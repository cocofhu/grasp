<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ReferenceChipHost from './ReferenceChipHost.vue'
import { compactStates, type ConversationTurn } from '../../lib/conversation/acpTurn'
import { inlineReferences, referenceLabel } from '../../contracts/referenceTokens'
import { getFeatures } from '@/plugins/api/features'
import AgentTimeline from './AgentTimeline.vue'
import ChatUserMessage from './ChatUserMessage.vue'
import ThinkingBusyCue from './ThinkingBusyCue.vue'
import ContextCommandNotice from '../chat/ContextCommandNotice.vue'
import { partsOf } from '../../lib/conversation/acpReply'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'

const props = defineProps<{
  turns: readonly ConversationTurn[]
  sharedChatLinksOnly?: boolean
  defaultRepo?: string
  online?: boolean
  preparationLabel?: string
}>()
const emit = defineEmits<{ resize: [] }>()
const { t } = useI18n()
/** References whose `@label` is not in the text; the bubble shows the rest in place. */
function asideReferences(turn: { text?: string; references?: MessageReference[] }) {
  const refs = turn.references || []
  if (!refs.length || !turn.text) return refs
  return inlineReferences(turn.text, refs, (r) => referenceLabel(r, props.defaultRepo)).rest
}
function turnInterrupted(turn: { status?: string; error?: string; streaming: boolean }) {
  return !turn.streaming && (turn.status === 'stopped' || turn.status === 'failed' || !!turn.error)
}
const featurePlugins = getFeatures()
const states = computed(() => compactStates(props.turns))
// Keep the live cursor for replay, but render only the persisted command.
// Before it arrives, collapse the optimistic user and reply into one notice.
const displayed = computed(() => {
  const markers = new Set<string>()
  const commands = new Set<string>()
  const live = new Set(props.turns.filter(turn => turn.id.startsWith('live:')).map(turn => turn.id.slice(5)))
  for (const turn of props.turns) {
    if (turn.role === 'system' && turn.contextCommand === 'compact') markers.add(turn.id.slice(2))
    if (turn.role === 'user' && live.has(turn.id.slice(2)) && turn.text.trim() === '/compact') commands.add(turn.id.slice(2))
  }
  if (!markers.size && !commands.size) return props.turns
  const rows: ConversationTurn[] = []
  for (const turn of props.turns) {
    if (turn.role === 'user' && commands.has(turn.id.slice(2))) {
      if (markers.has(turn.id.slice(2))) continue
      if (!turn.status) {
        rows.push({ ...turn, role: 'system', contextCommand: 'compact', compaction: { state: 'running' } })
        continue
      }
    }
    if (turn.id.startsWith('live:') && (markers.has(turn.id.slice(5)) || commands.has(turn.id.slice(5)))) continue
    rows.push(turn)
  }
  return rows
})
</script>

<template>
  <template v-for="turn in displayed" :key="turn.id">
    <ContextCommandNotice v-if="turn.contextCommand" :command="turn.contextCommand" :actor="turn.sender" :compact-state="states.get(turn.id)" :compaction="turn.compaction" :usage="turn.usage" />
    <div v-else-if="turn.role === 'system'" class="conversation-system">
      <span>{{ turn.text }}</span>
    </div>
    <div v-else-if="turn.role === 'user'" class="flex justify-end" :data-chat-message-id="turn.id">
      <div class="min-w-0 max-w-[88%] space-y-1.5">
        <div v-if="turn.sender" class="truncate text-right text-xs font-medium text-txt2" :title="turn.sender" data-testid="project-chat-sender">{{ turn.sender }}</div>
        <slot name="attachments" :turn="turn" />
        <div v-if="asideReferences(turn).length" class="flex flex-wrap justify-end gap-1.5" data-testid="conversation-turn-references">
          <ReferenceChipHost v-for="r in asideReferences(turn)" :key="r.id || r.target" :reference="r"
            :default-repo="defaultRepo" :shared-chat-links-only="sharedChatLinksOnly" link />
        </div>
        <ChatUserMessage v-if="turn.text || turn.annotations?.length" :text="turn.text" :annotations="turn.annotations"
          :created-at="turn.createdAt" :references="turn.references" :default-repo="defaultRepo" :shared-chat-links-only="sharedChatLinksOnly" />
      </div>
    </div>
    <div v-else class="min-w-0 space-y-3" :data-reply-id="turn.id">
      <slot name="before-reply" :turn="turn" />
      <AgentTimeline
        v-if="turn.steps.length || (!turn.streaming && !turn.subagents?.length)"
        :parts="partsOf(turn)"
        :streaming="turn.streaming"
        :replay-batches="turn.replayBatches"
        :completed="!turn.streaming && !turnInterrupted(turn)"
        :interrupted="turnInterrupted(turn)"
        :started-at="turn.startedAt"
        :ended-at="turn.endedAt"
        :metadata="turn"
        quiet-thought
        message-test-id="conversation-agent-message"
      />
      <template v-if="turn.files?.length">
        <!-- Loading the optional component can resize already rendered history. -->
        <component :is="featurePlugins.artifacts.fileAttachments" v-if="featurePlugins.artifacts" :files="turn.files" @vue:mounted="emit('resize')" />
        <ul v-else class="text-xs text-txt2" data-testid="historical-file-names">
          <li v-for="(file, index) in turn.files" :key="index" class="break-all">{{ file.name }}</li>
        </ul>
      </template>
      <slot name="questions" :turn="turn" />
      <div v-if="turn.plan.length" class="border-l border-line/70 pl-3 text-[12px] leading-6">
        <div class="chat-meta mb-1">{{ t('pages.conversation.chat.plan') }}</div>
        <div v-for="(p, pi) in turn.plan" :key="pi" class="flex items-center gap-2 text-txt2">
          <Icon :name="p.status === 'completed' ? 'check' : 'clock'" :size="13" :class="p.status === 'completed' ? 'text-ok' : 'text-txt3'" />
          <span :class="p.status === 'completed' ? 'text-txt3 line-through' : ''">{{ p.content }}</span>
        </div>
      </div>
      <div
        v-if="turn.streaming && online"
        class="chat-meta grasp-status-host conversation-agent-activity flex items-center"
        data-testid="conversation-agent-activity"
        role="status"
      >
        <ThinkingBusyCue :label="preparationLabel && !turn.steps.length ? preparationLabel : t('pages.conversation.phase.running')" />
      </div>
      <div v-if="turn.status === 'stopped' && !turn.streaming" class="chat-meta">{{ t('pages.conversation.chat.stopped') }}</div>
      <div v-else-if="turn.error || turn.status === 'failed'" class="conversation-error-text rounded-md border border-err/30 bg-err/10 px-3 py-2 text-[12px] text-err">
        {{ turn.error || t('pages.conversation.chat.turnFailed') }}
      </div>
    </div>
  </template>
</template>

<style scoped>
.conversation-error-text { overflow-wrap: anywhere; }
/* Same metrics as the process rows above: the 12px lamp centres on their 16px glyph
   column (2px inset) and the copy starts on their text edge (2 + 12 + 12 = 26px). */
.conversation-agent-activity { padding-inline: 2px; }
.conversation-agent-activity :deep(.thinking-busy) { gap: 12px; font-size: 14px; line-height: 32px; }
.conversation-system {
  display: flex;
  align-items: center;
  gap: 10px;
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
}
.conversation-system::before,
.conversation-system::after {
  height: 1px;
  flex: 1;
  background: rgb(var(--c-line));
  content: '';
}
</style>
