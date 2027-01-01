import { computed, ref, watch, type Ref } from 'vue'
import { homeSubmissions } from '../../contracts/sessionDrafts'
import type { Subagent } from './subagents'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { sideChildren } from '../../contracts/sideChatTree'
import type { useConversations } from '../../contracts/useConversations'

// A draft has no server ID. No checkout or session exists until its first send.
export const draftTab = '+'

// Local transcript tabs have no session, URL, socket or draft. Only open them
// from the current conversation's observed agents, never from saved IDs.
export const subagentsTab = ':subagents'
const taskPrefix = ':subagent:'
const localTab = (id: string) => id === draftTab || id === subagentsTab || id.startsWith(taskPrefix)

export function useSideChats(
  parent: Readonly<Ref<Conversation | null>>,
  { sessions, loaded }: Pick<ReturnType<typeof useConversations>, 'sessions' | 'loaded'>,
  requested: () => string | undefined,
  select: (id: string) => void,
  agents: Readonly<Ref<readonly Subagent[]>> = ref([]),
) {
  const rows = computed(() => parent.value ? sideChildren(parent.value, sessions.value) : [])
  const creatable = computed(() => !!parent.value?.projectId && !!parent.value.spaceId && !parent.value.workspaceDeleted && parent.value.status === 'running')
  const tabIds = ref<string[]>([])
  const active = ref('')
  const opened = ref(0)
  const submission = computed(() => homeSubmissions.get('side:' + parent.value?.id))
  const pending = computed(() => !!submission.value?.pending)
  const unread = ref(new Set<string>())
  const byId = computed(() => new Map(rows.value.map(row => [row.id, row])))
  // A session can arrive before the first full list. Keep unresolved IDs in
  // their saved order, but only expose tabs that belong to this workspace.
  const agentByTab = computed(() => new Map(agents.value.map(agent => [taskPrefix + agent.key, agent])))
  const selectedAgent = computed(() => agentByTab.value.get(active.value))
  const available = (id: string) => localTab(id)
    ? id === draftTab || (id === subagentsTab ? agents.value.length > 0 : agentByTab.value.has(id))
    : byId.value.has(id)
  const tabs = computed(() => tabIds.value.filter(available))
  const storageKey = computed(() => parent.value ? 'grasp.sideTabs:' + parent.value.id : '')
  watch(storageKey, key => {
    tabIds.value = []
    active.value = ''
    unread.value.clear()
    if (!key) return
    try {
      const ids: unknown = JSON.parse(sessionStorage.getItem(key) || '[]')
      if (Array.isArray(ids)) tabIds.value = [...new Set(ids.filter(id => typeof id === 'string' && id && !localTab(id)))]
    } catch { /* Private browsing or invalid storage. */ }
  }, { immediate: true, flush: 'sync' })
  const titles = computed(() => {
    const count = new Map<string, number>()
    const names = new Map<string, string>()
    for (const row of rows.value) count.set(row.title, (count.get(row.title) ?? 0) + 1)
    for (const row of rows.value) {
      const n = count.get(row.title)!
      names.set(row.id, n > 1 && row.title ? row.title + ' · ' + n : row.title)
      count.set(row.title, n - 1)
    }
    return names
  })
  function show(id: string) {
    if (!available(id) || (id === draftTab && !creatable.value)) return false
    if (!tabIds.value.includes(id)) tabIds.value.push(id)
    opened.value++
    active.value = id
    unread.value.delete(id)
    return true
  }
  function open(id = draftTab) {
    if (show(id)) select(localTab(id) ? '' : id)
  }
  function openAgent(key: string) {
    const id = taskPrefix + key
    if (!agentByTab.value.has(id)) return
    const index = tabIds.value.indexOf(active.value)
    if (index >= 0 && selectedAgent.value && !tabIds.value.includes(id)) tabIds.value.splice(index, 1, id)
    open(id)
  }
  function home() {
    active.value = ''
    select('')
  }
  function close(id: string) {
    if (id === draftTab && pending.value) return
    const index = tabIds.value.indexOf(id)
    if (index < 0) return
    tabIds.value.splice(index, 1)
    if (id !== active.value) return
    const next = tabIds.value.slice(index).find(available) ?? tabs.value.at(-1)
    if (next) open(next)
    else home()
  }
  // Switching tabs unmounts the draft, but its request still belongs to
  // this parent. Replace the tab without taking focus from another chat.
  watch(() => submission.value?.session, row => {
    if (!row || !byId.value.has(row.id)) return
    const index = tabIds.value.indexOf(draftTab)
    if (index < 0) return
    if (tabIds.value.includes(row.id)) tabIds.value.splice(index, 1)
    else tabIds.value.splice(index, 1, row.id)
    if (active.value === draftTab) open(row.id)
  })
  // Validate links against the owner's current workspace, including on a cold load.
  watch([requested, () => byId.value.has(requested() || ''), storageKey], ([id, valid]) => {
    if (id && valid && !localTab(id)) show(id)
    else if (id && id === active.value) close(id)
    else if (!localTab(active.value)) active.value = ''
  }, { immediate: true })
  watch(() => rows.value.map(row => ({ id: row.id, busy: row.busy, updated: row.updatedAt })), (next, before) => {
    const previous = new Map(before.map(row => [row.id, row]))
    for (const row of next) {
      const prev = previous.get(row.id)
      if (prev && row.id !== active.value && !row.busy && (prev.busy || prev.updated !== row.updated)) unread.value.add(row.id)
    }
    for (const id of unread.value) {
      if (!byId.value.has(id)) unread.value.delete(id)
    }
  })
  watch([byId, loaded, agentByTab], ([, ready]) => {
    if (!ready || tabs.value.length === tabIds.value.length) return
    if (active.value && !available(active.value)) close(active.value)
    tabIds.value = tabIds.value.filter(available)
  }, { immediate: true })
  // Restore and validate before persisting, even if the owner changes in
  // the same tick as the first successful list response.
  watch([tabIds, loaded], ([ids, ready]) => {
    if (!storageKey.value || !ready) return
    try {
      const saved = ids.filter(id => !localTab(id))
      if (saved.length) sessionStorage.setItem(storageKey.value, JSON.stringify(saved))
      else sessionStorage.removeItem(storageKey.value)
    } catch { /* The open tabs still work in memory. */ }
  }, { deep: true, flush: 'post' })
  return { agents, agentByTab, selectedAgent, openAgent, rows, byId, titles, tabs, active, opened, pending, creatable, unread, open, close, home }
}

export type SideChats = ReturnType<typeof useSideChats>
