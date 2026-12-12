import { shallowRef, ref, watch, type Ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '@/lib/api/api'
import type { Run } from '@/lib/shared/types'
import { openRunEventsSocket } from './runEventsSocket'
import { applySidebarEnter, noteSidebarRunStatus } from '@/lib/inbox/sidebarHandoff'
import { notifyRecentActivity } from './recentRuns'
import { createWsHeartbeat } from './wsHeartbeat'
import { createWsReconnectController } from './wsReconnect'

// The Solo pane streams the conversation. This subscription only keeps its run
// binding and confirm permission current. A historical run opens in detail.
export function useRunLive(runId: Ref<string>) {
  const router = useRouter()
  const run = shallowRef<Run | null>(null)
  const loadError = ref(false)
  let reload = async () => {}

  watch(runId, (id, _, onCleanup) => {
    run.value = null
    loadError.value = false
    let disposed = false
    let ws: WebSocket | null = null
    let pending: AbortController | null = null
    let refresh = 0
    let poll = 0
    const terminal = () => ['completed', 'failed', 'cancelled'].includes(run.value?.status ?? '')
    const reconnect = createWsReconnectController({
      connect,
      shouldReconnect: () => !disposed && !terminal(),
    })
    const heartbeat = createWsHeartbeat({
      onTimeout() {
        ws?.close()
      },
    })

    function stop() {
      reconnect.reset()
      heartbeat.stop()
      window.clearInterval(poll)
      window.clearTimeout(refresh)
      const socket = ws
      ws = null
      socket?.close()
    }

    function connect() {
      if (disposed || terminal() || ws) return
      openRunEventsSocket<{ type: string; status?: string; nodeId?: string; mode?: string; kind?: string; name?: string }>({
        runId: id,
        heartbeat,
        reconnect,
        isCurrent: socket => !disposed && socket === ws,
        adopt: socket => { ws = socket },
        onClosed: () => { ws = null },
        onFrame(frame) {
          if (frame.type === 'node_enter') applySidebarEnter(id, frame, run.value?.nodes)
          if (frame.type === 'status') noteSidebarRunStatus(id, frame.status)
          if (frame.type === 'node_enter' || frame.type === 'status') notifyRecentActivity()
          if (!['snapshot', 'status', 'node_enter', 'trace', 'session'].includes(frame.type) || refresh) return
          refresh = window.setTimeout(() => {
            refresh = 0
            void load()
          }, 150)
        },
      })
    }

    async function load() {
      if (disposed || pending) return
      const controller = new AbortController()
      pending = controller
      try {
        const current = await api.getRun(id, { signal: controller.signal })
        if (disposed) return
        if (!current.workflowSession || (!current.workflowSession.id && ['completed', 'failed', 'cancelled'].includes(current.status))) {
          stop()
          await router.replace({ name: 'run-detail', params: { id } })
          return
        }
        run.value = current
        loadError.value = false
        if (terminal()) stop()
        else connect()
      } catch {
        if (!disposed && !run.value) loadError.value = true
      } finally {
        pending = null
      }
    }

    reload = load
    poll = window.setInterval(load, 4000)
    void load()
    onCleanup(() => {
      disposed = true
      pending?.abort()
      stop()
    })
  }, { immediate: true })

  return { run, loadError, reload: () => reload() }
}
