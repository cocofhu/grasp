import { computed, ref, watch, type Ref } from 'vue'
import { homeSubmissions } from '../../contracts/sessionDrafts'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { sideChildren } from '../../contracts/sideChatTree'
import type { useConversations } from '../../contracts/useConversations'

// A draft has no server ID. No checkout or session exists until its first send.
export const draftTab = '+'

export function useSideChats(
  parent: Readonly<Ref<Conversation | null>>,
  { sessions, loaded }: Pick<ReturnType<typeof useConversations>, 'sessions' | 'loaded'>,
  requested: () => string | undefined,
  select: (id: string) => void,
) {
  const rows = computed(() => parent.value ? sideChildren(parent.value, sessions.value) : [])
  const creatable = computed(() => !!parent.value?.projectId && !!parent.value.spaceId && !parent.value.workspaceDeleted && parent.value.status === 'running')
  const tabIds = ref<string[]>([])
  const active = ref('')
  const opened = ref(0)
  const pending = computed(() => !!homeSubmissions.get('side:' + parent.value?.id)?.pending)
  const unread = ref(new Set<string>())
  const byId = computed(() => new Map(rows.value.map(row => [row.id, row])))
  // A session can arrive before the first full list. Keep unresolved IDs in
  // their saved order, but only expose tabs that belong to this workspace.
  const available = (id: string) => id === draftTab || byId.value.has(id)
  const tabs = computed(() => tabIds.value.filter(available))
  const storageKey = computed(() => parent.value ? 'grasp.sideTabs:' + parent.value.id : '')
  watch(storageKey, key => {
    tabIds.value = []
    active.value = ''
    unread.value.clear()
    if (!key) return
    try {
      const ids: unknown = JSON.parse(sessionStorage.getItem(key) || '[]')
      if (Array.isArray(ids)) tabIds.value = [...new Set(ids.filter(id => typeof id === 'string' && id && id !== draftTab))]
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
    if (id === draftTab ? !creatable.value : !byId.value.has(id)) return
    if (!tabIds.value.includes(id)) tabIds.value.push(id)
    opened.value++
    active.value = id
    unread.value.delete(id)
  }
  function open(id = draftTab) {
    show(id)
    select(active.value === draftTab ? '' : active.value)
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
  function created(row: Conversation) {
    const index = tabIds.value.indexOf(draftTab)
    if (index < 0) return
    tabIds.value.splice(index, 1, row.id)
    if (active.value === draftTab) open(row.id)
  }
  // Validate links against the owner's current workspace, including on a cold load.
  watch([requested, () => byId.value.has(requested() || ''), storageKey], ([id, valid]) => {
    if (id && valid) show(id)
    else if (id && id === active.value) close(id)
    else if (active.value !== draftTab) active.value = ''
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
  watch([byId, loaded], ([, ready]) => {
    if (!ready || tabs.value.length === tabIds.value.length) return
    if (active.value && !available(active.value)) close(active.value)
    tabIds.value = tabIds.value.filter(available)
  }, { immediate: true })
  // Restore and validate before persisting, even if the owner changes in
  // the same tick as the first successful list response.
  watch([tabIds, loaded], ([ids, ready]) => {
    if (!storageKey.value || !ready) return
    try {
      const saved = ids.filter(id => id !== draftTab)
      if (saved.length) sessionStorage.setItem(storageKey.value, JSON.stringify(saved))
      else sessionStorage.removeItem(storageKey.value)
    } catch { /* The open tabs still work in memory. */ }
  }, { deep: true, flush: 'post' })
  return { rows, byId, titles, tabs, active, opened, pending, creatable, unread, open, close, home, created }
}

export type SideChats = ReturnType<typeof useSideChats>
