import { computed, ref, watch } from 'vue'
import { useAuth } from '@/lib/composables/useAuth'
import { api } from '@/lib/api/api'
import type { SoloSession } from '@/lib/api/apiTypes'

const sessions = ref<SoloSession[]>([])
const maxSandboxes = ref(15)
const usedSandboxes = ref(0)
const loaded = ref(false)
const loading = ref(false)
const error = ref('')
let inflight: Promise<void> | null = null
/** Local renames (session) and deletes (null) made while a refresh is in flight; its older snapshot must not undo them. */
let flightEdits: Map<string, SoloSession | null> | null = null

const { user } = useAuth()
watch(() => user.value?.username, () => {
  inflight = null
  flightEdits = null
  sessions.value = []
  error.value = ''
  loaded.value = loading.value = false
  usedSandboxes.value = 0
  maxSandboxes.value = 15
}, { flush: 'sync' })

/** Matches SoloService title truncation (Unicode code points); explicit rename must reject past this. */
export const SOLO_TITLE_MAX = 60

/** Open sessions, including stopped ones that can resume. */
export function isSoloActive(s: Pick<SoloSession, 'status'>): boolean {
  return s.status === 'starting' || s.status === 'running' || s.status === 'stopping' || s.status === 'stopped'
}

/** Sessions holding a sandbox; stopped ones do not count against the quota. */
export function isSoloComputing(s: Pick<SoloSession, 'status' | 'sandbox'>): boolean {
  return !s.sandbox?.paused && (s.status === 'starting' || s.status === 'running' || s.status === 'stopping')
}

/** Closed or failed sessions shown in sidebar search before a query is entered. */
function isSoloEnded(s: Pick<SoloSession, 'status'>): boolean {
  return s.status === 'closed' || s.status === 'error'
}

/** Shared session data for the project tree, sidebar search and session details. */
export function useSoloSessions() {
  async function refresh() {
    if (inflight) return inflight
    loading.value = true
    const edits = new Map<string, SoloSession | null>()
    flightEdits = edits
    inflight = (async () => {
      try {
        const r = await api.listSoloSessions()
        if (flightEdits !== edits) return
        let next = r.sessions ?? []
        if (edits.size) {
          next = next.filter((s) => edits.get(s.id) !== null).map((s) => {
            const edit = edits.get(s.id)
            return edit && !(Date.parse(s.updatedAt) > Date.parse(edit.updatedAt)) ? edit : s
          })
          const added = [...edits.values()].filter((s): s is SoloSession => !!s && !next.some((x) => x.id === s.id))
          next = [...added, ...next]
        }
        sessions.value = next
        if (r.maxSandboxes > 0) maxSandboxes.value = r.maxSandboxes
        usedSandboxes.value = r.usedSandboxes ?? 0
        error.value = ''
      } catch (e: any) {
        if (flightEdits === edits) error.value = String(e?.message || e)
      } finally {
        if (flightEdits === edits) {
          loaded.value = true
          loading.value = false
          inflight = flightEdits = null
        }
      }
    })()
    return inflight
  }

  /** Writes one session back into the list (create / rename / status). */
  function upsert(s: SoloSession) {
    const i = sessions.value.findIndex((x) => x.id === s.id)
    if (i >= 0) sessions.value.splice(i, 1, s)
    else sessions.value.unshift(s)
    flightEdits?.set(s.id, s)
  }

  function remove(id: string) {
    sessions.value = sessions.value.filter((x) => x.id !== id)
    flightEdits?.set(id, null)
  }

  const active = computed(() => sessions.value.filter(isSoloActive))
  const computing = computed(() => sessions.value.filter(isSoloComputing))
  const ended = computed(() => sessions.value.filter(isSoloEnded))

  return { sessions, active, computing, ended, maxSandboxes, usedSandboxes, loaded, loading, error, refresh, upsert, remove }
}
