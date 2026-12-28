import { computed, ref, watch, type Ref } from 'vue'
import { homeSubmissions } from '../../contracts/sessionDrafts'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { sideChildren } from '../../contracts/sideChatTree'

// A draft has no server ID. No checkout or session exists until its first send.
export const draftTab = '+'

export function useSideChats(
  parent: Readonly<Ref<Conversation | null>>,
  sessions: Readonly<Ref<Conversation[]>>,
  requested: () => string | undefined,
  select: (id: string) => void,
) {
  const rows = computed(() => parent.value ? sideChildren(parent.value, sessions.value) : [])
  const creatable = computed(() => !!parent.value?.projectId && !!parent.value.spaceId && !parent.value.workspaceDeleted && parent.value.status === 'running')
  const tabs = ref<string[]>([])
  const active = ref('')
  const pending = computed(() => !!homeSubmissions.get('side:' + parent.value?.id)?.pending)
  const unread = ref(new Set<string>())
  const byId = computed(() => new Map(rows.value.map(row => [row.id, row])))
  function show(id: string) {
    if (id === draftTab ? !creatable.value : !byId.value.has(id)) return
    if (!tabs.value.includes(id)) tabs.value.push(id)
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
    const index = tabs.value.indexOf(id)
    if (index < 0) return
    tabs.value.splice(index, 1)
    if (id !== active.value) return
    const next = tabs.value[index] || tabs.value[index - 1]
    if (next) open(next)
    else home()
  }
  function created(row: Conversation) {
    const index = tabs.value.indexOf(draftTab)
    if (index < 0) return
    tabs.value.splice(index, 1, row.id)
    if (active.value === draftTab) open(row.id)
  }
  // Validate links against the owner's current workspace, including on a cold load.
  watch([requested, () => byId.value.has(requested() || '')], ([id, valid]) => {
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
    for (const id of [...tabs.value]) {
      if (id !== draftTab && !byId.value.has(id)) close(id)
    }
  })
  return { rows, byId, tabs, active, pending, creatable, unread, open, close, home, created }
}

export type SideChats = ReturnType<typeof useSideChats>
