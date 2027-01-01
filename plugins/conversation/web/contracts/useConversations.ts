import { computed, ref, watch } from 'vue'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { api } from '@plugins/conversation/web/contracts/client'
import type { SandboxView, Conversation } from '@/plugins/api/transport/apiTypes'
import { workspaceChats } from './sideChatTree'
import type { Draft } from './sessionDrafts'

const sessions = ref<Conversation[]>([])
const avatarTarget = ref<Conversation | null>(null)
const deleteTarget = ref<{ session: Conversation; side: boolean } | null>(null)
const maxSandboxes = ref(15)
const usedSandboxes = ref(0)
const loaded = ref(false)
const loading = ref(false)
const error = ref('')
let inflight: Promise<void> | null = null
/** Local renames (session) and deletes (null) made while a refresh is in flight; its older snapshot must not undo them. */
let flightEdits: Map<string, Conversation | null> | null = null

const { user } = useAuth()
watch(() => user.value?.username, () => {
  inflight = null
  flightEdits = null
  sessions.value = []
  avatarTarget.value = null
  deleteTarget.value = null
  error.value = ''
  loaded.value = loading.value = false
  usedSandboxes.value = 0
  maxSandboxes.value = 15
}, { flush: 'sync' })

/** Matches the session title limit in Unicode code points. Explicit renames reject longer titles. */
export const CONVERSATION_TITLE_MAX = 60

// Only for the local transcript header. Shared lists and notifications must
// always use the title chosen by the server after the first turn starts.
export function provisionalTitle({ text, images, tokens }: Draft) {
  const line = text.trim().split('\n', 1)[0] || images[0]?.name || tokens[0]?.ref.title || ''
  return Array.from(line.slice(0, 2 * CONVERSATION_TITLE_MAX)).slice(0, CONVERSATION_TITLE_MAX).join('')
}

/** Open sessions, including those still closing. */
export function isConversationActive(s: Pick<Conversation, 'status'>): boolean {
  return s.status === 'starting' || s.status === 'running' || s.status === 'closing'
}

/** A project can share one live sandbox across several conversations. */
export function isConversationComputing(s: Pick<Conversation, 'status' | 'sandbox'>): boolean {
  return !s.sandbox?.paused && isConversationActive(s)
}

// Keep a closed main chat reachable while its shared siblings are active.
const mainChats = computed(() => workspaceChats(sessions.value)
  .filter(({ main, sides }) => isConversationActive(main) || sides.some(isConversationActive))
  .map(({ main }) => main))

/** Shared session data for the project tree, sidebar search and session details. */
export function useConversations() {
  async function refresh() {
    if (inflight) return inflight
    loading.value = true
    const edits = new Map<string, Conversation | null>()
    flightEdits = edits
    inflight = (async () => {
      try {
        const r = await api.listConversations()
        if (flightEdits !== edits) return
        let next = r.sessions ?? []
        if (edits.size) {
          next = next.filter((s) => edits.get(s.id) !== null).map((s) => {
            const edit = edits.get(s.id)
            return edit && !(Date.parse(s.updatedAt) > Date.parse(edit.updatedAt)) ? edit : s
          })
          const added = [...edits.values()].filter((s): s is Conversation => !!s && !next.some((x) => x.id === s.id))
          next = [...added, ...next]
        }
        sessions.value = next
        loaded.value = true
        if (r.maxSandboxes > 0) maxSandboxes.value = r.maxSandboxes
        usedSandboxes.value = r.usedSandboxes ?? 0
        error.value = ''
      } catch (e: any) {
        if (flightEdits === edits) error.value = String(e?.message || e)
      } finally {
        if (flightEdits === edits) {
          loading.value = false
          inflight = flightEdits = null
        }
      }
    })()
    return inflight
  }

  /** Writes one session back into the list (create / rename / status). */
  function upsert(s: Conversation) {
    const i = sessions.value.findIndex((x) => x.id === s.id)
    if (i >= 0) sessions.value.splice(i, 1, s)
    else sessions.value.unshift(s)
    flightEdits?.set(s.id, s)
  }

  // PATCH returns the saved record without live sandbox or queue details.
  async function updatePresentation(id: string, changes: Parameters<typeof api.updateConversation>[1]) {
    const owner = user.value?.username
    const saved = await api.updateConversation(id, changes)
    const row = sessions.value.find(s => s.id === id)
    if (!row || owner !== user.value?.username) return
    upsert({
      ...row,
      ...(changes.title !== undefined && { title: saved.title }),
      ...(changes.avatar && { avatar: saved.avatar }),
      updatedAt: saved.updatedAt,
    })
  }

  /** Publish only fields exposed by the session, never sandbox credentials or endpoints. */
  function updateSandbox(view: SandboxView, woke = false) {
    for (const row of sessions.value) {
      // Closed chats still show the shared project's current idle policy.
      if (row.sandboxId !== view.id || row.workspaceDeleted || (view.projectId && row.projectId !== view.projectId)) continue
      const sandbox = {
        ...row.sandbox,
        id: view.id, name: view.name, status: view.status, connected: view.connected,
        hasCodeServer: view.hasCodeServer, containerStatus: view.containerStatus, error: view.error,
        keepAlive: view.keepAlive, modelActiveAt: view.modelActiveAt, destroyAt: view.destroyAt,
        recoveryKind: view.recoveryKind, createdAt: view.createdAt,
        ...(woke || view.containerStatus ? {
          paused: !woke && row.status === 'running' && (view.containerStatus === 'stopped' || view.containerStatus === 'exited'),
        } : {}),
      }
      upsert({ ...row, sandbox })
    }
  }

  function requestDelete(session: Conversation, side = false) {
    deleteTarget.value = { session, side }
  }

  function remove(ids: string | string[]) {
    const removed = new Set(typeof ids === 'string' ? [ids] : ids)
    sessions.value = sessions.value.filter(row => !removed.has(row.id))
    for (const id of removed) flightEdits?.set(id, null)
  }

  const active = computed(() => sessions.value.filter(isConversationActive))
  const computing = computed(() => sessions.value.filter(isConversationComputing))

  return { sessions, mainChats, avatarTarget, deleteTarget, requestDelete, updatePresentation, active, computing, maxSandboxes, usedSandboxes, loaded, loading, error, refresh, upsert, updateSandbox, remove }
}
