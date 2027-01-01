<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'
import ConversationStatusDot from '../../contracts/ConversationStatusDot.vue'
import type { SidebarStage, StageTab } from '../../contracts/sidebar'
import { draftTab, subagentsTab, type SideChats } from '../../lib/conversation/useSideChats'
import { subagentAvatar } from './subagentDisplay'

const props = defineProps<{ chats: SideChats; expanded: boolean; compact: boolean; unified?: boolean; stage?: SidebarStage }>()
const emit = defineEmits<{ expand: []; back: [] }>()
const { tabs, byId, agentByTab, titles, active, pending, unread, open, close, home, creatable } = props.chats
const { t } = useI18n()
const bar = ref<HTMLElement>()
const chatTabs = computed(() => tabs.value.map(id => {
  const agent = agentByTab.value.get(id)
  if (agent) return { id, agent, label: agent.name || t('pages.conversation.subagents.unnamed') }
  if (id === subagentsTab) return { id, label: t('pages.conversation.subagents.title') }
  const row = byId.value.get(id)
  const label = row ? titles.value.get(id) || t('pages.conversation.untitled') : t('pages.conversation.sideChat.draftTitle')
  return { id, row, label }
}))
// The stage groups panels by kind. Keep the sidebar in opening order so a
// newly opened tool or file appears to the right without moving the search tab.
const stageTabs = computed<StageTab[]>((previous) => {
  const tabs = props.stage?.tabs ?? []
  if (!previous?.length) return tabs
  const order = new Map(previous.map((tab, index) => [tab.id, index]))
  return [...tabs].sort((a, b) => (order.get(a.id) ?? order.size) - (order.get(b.id) ?? order.size))
})
const current = computed(() => active.value ? 'chat:' + active.value : stageTabs.value.find(tab => tab.selected)?.id)
function selectStage(select: () => void) {
  if (active.value) home()
  select()
}
function activateTab(tab: StageTab) {
  if (tab.placeholder && tab.selected && !active.value) props.stage?.newTab()
  else selectStage(tab.select)
}
function closeStage(tab: StageTab) {
  const selected = tab.selected && !active.value
  const index = stageTabs.value.indexOf(tab)
  const adjacent = stageTabs.value[index + 1] ?? stageTabs.value[index - 1]
  tab.close()
  if (!selected) return
  if (adjacent) return adjacent.select()
  const neighbor = tabs.value.at(-1)
  if (neighbor) open(neighbor)
}
function navigate(event: KeyboardEvent) {
  if (!(event.target instanceof HTMLElement) || event.target.getAttribute('role') !== 'tab') return
  const step = { ArrowLeft: -1, ArrowRight: 1 }[event.key]
  if (!step) return
  const list = Array.from(bar.value?.querySelectorAll<HTMLElement>('[role="tab"]') ?? [])
  const next = list[(list.indexOf(event.target) + step + list.length) % list.length]
  event.preventDefault()
  next?.focus()
  if (next && next.getAttribute('aria-selected') !== 'true') next.click()
}
watch(current, async () => {
  await nextTick()
  bar.value?.querySelector('[aria-selected="true"]')?.parentElement?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}, { immediate: true })
</script>

<template>
  <nav ref="bar" data-testid="side-chat-tabs" :aria-label="t('pages.conversationWorkspace.tabs')" class="flex min-w-0 shrink-0 items-center gap-1 border-b border-line px-2 py-1.5 text-xs text-txt2">
    <button v-if="compact || !unified" type="button" class="tab-action" :data-testid="active ? 'side-chat-back' : 'conversation-panel-close'"
      :aria-label="t('pages.conversation.sideChat.backMain')" @click="unified ? emit('back') : home()">
      <Icon name="arrow-left" :size="16" />
    </button>
    <div class="flex min-w-0 items-center gap-0.5 overflow-x-auto" role="tablist" data-testid="react-artifact-tabs" @keydown="navigate">
      <div v-for="{ id, row, agent, label } in chatTabs" :key="'chat:' + id" class="tab" :class="{ selected: active === id }">
        <button type="button" role="tab" :aria-selected="active === id" :data-testid="agent ? 'subagent-tab' : 'side-chat-tab-' + id" :title="label"
          class="tab-body" @click="open(id)">
          <span class="relative inline-flex shrink-0">
            <SessionAvatarIcon v-if="agent" :avatar="subagentAvatar(agent)" :size="17" />
            <Icon v-else-if="id === subagentsTab" name="robot" :size="14" />
            <SessionAvatarIcon v-else-if="row?.avatar" :avatar="row.avatar" :size="17" />
            <Icon v-else name="chat" :size="14" />
            <span v-if="agent?.status === 'running'" class="tab-status size-1.5 bg-accent" />
            <span v-else-if="row" class="tab-status">
              <span v-if="unread.has(id)" role="status" class="size-2 rounded-full bg-accent" :aria-label="t('pages.conversation.sideChat.unread')" />
              <ConversationStatusDot v-else :status="row.status" :busy="row.busy" />
            </span>
          </span>
          <span class="truncate">{{ label }}</span>
        </button>
        <button type="button" class="tab-action !size-6" :disabled="id === draftTab && pending" :aria-label="t('pages.conversation.sideChat.closeTab', { title: label })" :data-testid="agent ? 'subagent-close' : 'side-chat-close-' + id" @click="close(id)">
          <Icon name="close" :size="12" />
        </button>
      </div>
      <div v-for="tab in stageTabs" :key="'stage:' + tab.id" class="tab" :class="{ selected: !active && tab.selected }"
        :data-artifact-id="tab.artifactId" :data-revision="tab.revision">
        <button type="button" role="tab" class="tab-body" :aria-selected="!active && tab.selected" :title="tab.label"
          :data-testid="'react-artifact-tab-' + tab.name" @click="activateTab(tab)">
          <Icon :name="tab.icon" :size="14" class="shrink-0" />
          <span class="truncate">{{ tab.label }}</span>
          <span v-if="tab.unread" class="size-1.5 shrink-0 rounded-full bg-accent">
            <span class="sr-only">{{ tab.unread.label }}</span>
          </span>
        </button>
        <button v-if="!tab.placeholder || chatTabs.length || stageTabs.length > 1"
          type="button" class="tab-action !size-6" :aria-label="t('pages.conversation.sideChat.closeTab', { title: tab.label })"
          :data-testid="'react-artifact-tab-close-' + tab.name" @click="closeStage(tab)">
          <Icon name="close" :size="12" />
        </button>
      </div>
    </div>
    <button v-if="stage" type="button" class="tab-action" data-testid="react-artifact-tab-new"
      :aria-label="t('pages.conversationWorkspace.newTab')" :title="t('pages.conversationWorkspace.newTab')" @click="selectStage(stage.newTab)">
      <Icon name="plus" :size="16" />
    </button>
    <button v-else-if="!unified && creatable" type="button" class="tab-action" data-testid="side-chat-add" :aria-label="t('pages.conversation.sideChat.draftTitle')" @click="open()">
      <Icon name="plus" :size="16" />
    </button>
    <div class="flex-1" />
    <ConversationPickerShell v-if="stage && (chatTabs.length || stageTabs.length)" test-id="sidebar-tabs" class="all-tabs shrink-0"
      :label="t('pages.conversationWorkspace.tabs')" :panel-width="260" panel-align="end" content-role="group" compact flat>
      <template #trigger><Icon name="chevron-down" :size="16" /></template>
      <template #label="{ label }"><span class="sr-only">{{ label }}</span></template>
      <template #default="{ close: dismiss }">
        <button v-for="chat in chatTabs" :key="'chat:' + chat.id" type="button" data-picker-opt @click="dismiss(); open(chat.id)">
          <SessionAvatarIcon v-if="chat.agent" :avatar="subagentAvatar(chat.agent)" :size="17" />
          <Icon v-else-if="chat.id === subagentsTab" name="robot" :size="15" />
          <SessionAvatarIcon v-else-if="chat.row?.avatar" :avatar="chat.row.avatar" :size="17" />
          <Icon v-else name="chat" :size="15" />
          <span class="min-w-0 flex-1 truncate">{{ chat.label }}</span>
          <Icon v-if="chat.id === active" name="check" :size="15" />
          <span v-else-if="unread.has(chat.id)" class="size-2 rounded-full bg-accent" />
        </button>
        <button v-for="tab in stageTabs" :key="'stage:' + tab.id" type="button" data-picker-opt @click="dismiss(); selectStage(tab.select)">
          <Icon :name="tab.icon" :size="15" /><span class="min-w-0 flex-1 truncate">{{ tab.label }}</span>
          <Icon v-if="tab.selected && !active" name="check" :size="15" />
        </button>
      </template>
    </ConversationPickerShell>
    <button v-if="!compact" type="button" class="tab-action" data-testid="side-chat-expand" :aria-label="t(expanded ? 'pages.conversation.sideChat.restore' : 'pages.conversationWorkspace.expand')" @click="emit('expand')">
      <Icon :name="expanded ? 'drawer-collapse' : 'expand'" :size="16" />
    </button>
  </nav>
</template>

<style scoped>
.tab { display: flex; align-items: center; border-radius: 9px; color: rgb(var(--c-txt3)); }
.tab:only-child { flex: none; max-width: 190px; }
.tab:not(:only-child) { container: sidebar-tab / inline-size; width: 160px; min-width: 112px; }
.tab:hover { color: rgb(var(--c-txt2)); background: rgb(var(--c-txt) / .035); }
.tab.selected { background: rgb(var(--c-txt) / .07); color: rgb(var(--c-txt)); }
.tab-body { display: flex; flex-grow: 1; align-items: center; gap: 7px; min-width: 0; height: 32px; padding: 0 4px 0 10px; }
.tab-body:only-child { padding-right: 10px; }
.tab > .tab-action { margin-right: 3px; }
@container sidebar-tab (width < 152px) {
  .tab-body { gap: 4px; padding: 0 0 0 6px; font-size: 11px; }
  .tab-body > svg { width: 12px; height: 12px; }
  .tab > .tab-action { margin-right: 1px; }
}
.tab-status { display: flex; position: absolute; bottom: -2px; right: -3px; border-radius: 50%; box-shadow: 0 0 0 1.5px rgb(var(--c-bg)); transform: scale(.85); }
.tab-action, .all-tabs :deep(.conversation-picker__trigger) { display: grid; place-items: center; flex: none; width: 30px; height: 30px; padding: 0; border-radius: 7px; }
.all-tabs :deep(.conversation-picker__chev) { display: none; }
.tab-action:hover:not(:disabled) { background: rgb(var(--c-txt) / .07); color: rgb(var(--c-txt)); }
[role="tablist"] { scrollbar-width: none; }
</style>
