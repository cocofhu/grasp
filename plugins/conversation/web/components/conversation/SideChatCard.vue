<script setup lang="ts">
import { drafts } from '../../contracts/sessionDrafts'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'
import ConversationStatusDot from '../../contracts/ConversationStatusDot.vue'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import SubagentSummary from './SubagentSummary.vue'
import { subagentsTab, type SideChats } from '../../lib/conversation/useSideChats'

const emit = defineEmits<{ remove: [row: Conversation]; agents: [] }>()
const props = defineProps<{ chats: SideChats; partial?: boolean }>()
const { agents, rows, creatable, unread, open, active, tabs, titles } = props.chats
const { t } = useI18n()
function matching(query: string) {
  return rows.value.filter(row => !query || (titles.value.get(row.id) || t('pages.conversation.untitled')).toLowerCase().includes(query))
}
</script>

<template>
  <ConversationPickerShell
    v-if="creatable || rows.length || agents.length"
    test-id="side-chat"
    class="side-chat-picker"
    :search-placeholder="t('pages.conversation.sideChat.search')"
    :label="t('pages.conversation.sideChat.title')"
    :panel-width="304"
    panel-align="end"
    content-role="group"
    flat
  >
    <template #label="{ label }"><span class="sr-only">{{ label }}</span></template>
    <template #trigger>
      <span class="relative shrink-0">
        <Icon name="chat" :size="16" />
        <span v-if="unread.size" class="absolute -right-0.5 -top-0.5 size-2 rounded-full bg-accent" role="status"
          :aria-label="t('pages.conversation.sideChat.unread')" />
      </span>
    </template>
    <template #default="{ close, query }">
      <section data-testid="side-chat-card">
        <div v-if="agents.length && (creatable || rows.length) && !query" class="px-2.5 py-1.5 text-xs text-txt3">
          {{ t('pages.conversation.sideChat.title') }}
        </div>
        <button v-if="creatable && !query" type="button" data-testid="side-chat-new" data-picker-opt @click="close(); open()">
          <Icon name="plus" :size="16" />
          {{ t('pages.conversation.sideChat.draftTitle') }}
        </button>
        <div v-if="query && !matching(query).length" class="p-3 text-center text-xs text-txt3">{{ t('pages.conversation.sideChat.noResults') }}</div>
        <div v-for="row in matching(query)" :key="row.id" class="flex items-center gap-1">
          <button class="min-w-0 flex-1" type="button" :data-testid="'side-chat-row-' + row.id"
            data-picker-opt :aria-pressed="active === row.id" @click="close(); open(row.id)">
            <SessionAvatarIcon v-if="row.avatar" :avatar="row.avatar" :size="18" />
            <Icon v-else name="chat" :size="16" class="shrink-0" />
            <span class="flex-1 truncate" :title="row.title">{{ titles.get(row.id) || t('pages.conversation.untitled') }}</span>
            <span v-if="active !== row.id && drafts.get(row.id)?.text" class="text-[11px] text-txt3">{{ t('pages.conversation.sideChat.draft') }}</span>
            <span v-else-if="tabs.includes(row.id)" class="text-[11px] text-txt3">{{ t(active === row.id ? 'pages.conversation.sideChat.current' : 'pages.conversation.sideChat.opened') }}</span>
            <span v-if="unread.has(row.id)" role="status" class="size-2 shrink-0 rounded-full bg-accent" :aria-label="t('pages.conversation.sideChat.unread')" />
            <ConversationStatusDot v-else :status="row.status" :busy="row.busy" />
          </button>
          <button
            type="button"
            class="side-remove"
            data-picker-opt
            :data-testid="'side-chat-delete-' + row.id"
            :aria-label="t('pages.conversation.delete.title') + ' · ' + (titles.get(row.id) || t('pages.conversation.untitled'))"
            :title="t('pages.conversation.delete.title')"
            @click="close(false); emit('remove', row)"
          >
            <Icon name="trash" :size="14" />
          </button>
        </div>
        <template v-if="agents.length && !query">
          <div class="px-2.5 py-1.5 text-xs text-txt3" :class="{ 'mt-2 border-t border-line': creatable || rows.length }">
            {{ t('pages.conversation.subagents.title') }}
            <span v-if="partial"> · {{ t('pages.conversation.subagents.partial') }}</span>
          </div>
          <SubagentSummary
            menu
            data-picker-opt
            data-testid="subagents-open"
            :aria-pressed="active === subagentsTab"
            :agents="agents"
            @click="close(); emit('agents')"
          />
        </template>
      </section>
    </template>
  </ConversationPickerShell>
</template>

<style scoped>
.side-chat-picker :deep(.conversation-picker__trigger) {
  color: rgb(var(--c-txt2));
  font-size: 13px;
  border-radius: 9px;
}
.side-chat-picker :deep(.conversation-picker__chev) { display: none; }
button[aria-pressed='true'] {
  background: rgb(var(--c-accent-dim));
  color: rgb(var(--c-accent-2));
}
button.side-remove[data-picker-opt] {
  flex: 0 0 34px;
  width: 34px;
  justify-content: center;
  color: rgb(var(--c-txt3));
}
button.side-remove[data-picker-opt]:is(:hover, :focus-visible) {
  background: rgb(var(--c-err) / 0.09);
  color: rgb(var(--c-err));
}
@media (pointer: coarse) {
  button.side-remove[data-picker-opt] { flex-basis: 40px; min-height: 40px; }
}
</style>
