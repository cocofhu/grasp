// The canvas tracks progress and logs. Chat recovery belongs to SoloSessionPane.
import type { ComputedRef, Ref } from 'vue'
import { notifyRecentActivity } from '@/lib/run/recentRuns'
import { openRunEventsSocket } from '@/lib/run/runEventsSocket'
import { notifyRunArtifactEdit } from '@/lib/chat/artifactUnread'
import { applySidebarEnter, noteSidebarRunStatus } from '@/lib/inbox/sidebarHandoff'
import { createWsReconnectController } from '@/lib/run/wsReconnect'
import { createWsHeartbeat } from '@/lib/run/wsHeartbeat'
import type { AcpEvent, Run } from '@/lib/shared/types'
import type { EventPageState } from '@/lib/run/useRunDetailLiveLog'

export function useRunDetailWs(opts: {
  runId: ComputedRef<string>
  run: Ref<Run>
  selected: Ref<string | null>
  manual: Ref<boolean>
  liveBusy: Record<string, boolean>
  liveNode: Ref<string | null>
  eventPages: Record<string, EventPageState>
  nodeTab: Ref<string>
  fetchNodeEvents: (nodeId: string | null, opts?: { signal?: AbortSignal; isCurrent?: () => boolean }) => Promise<boolean>
  mergeLiveWsAcpPage: (nodeId: string, wsEvents: AcpEvent[]) => void
  rehydrateByNode: Record<string, string>
  rehydrateNodeEvents: (nodeId: string | null, opts?: { force?: boolean }) => Promise<void>
  fetchSandboxLog: (
    nodeId: string | null,
    opts?: { intent?: 'user_initiated' | 'silent_poll' },
  ) => Promise<void> | void
  maybePollSandboxForBoot: () => void
  loadRun: (hard?: boolean, silent?: boolean) => Promise<void> | void
  refreshArtifactPreview?: (frame?: { previewArtifact?: string }) => void
}) {
  const {
    runId,
    run,
    selected,
    manual,
    liveBusy,
    liveNode,
    eventPages,
    nodeTab,
    fetchNodeEvents,
    mergeLiveWsAcpPage,
    rehydrateByNode,
    rehydrateNodeEvents,
    fetchSandboxLog,
    maybePollSandboxForBoot,
    loadRun,
    refreshArtifactPreview,
  } = opts

  const wsReconnect = createWsReconnectController({
    connect: () => connectWs({ fromReconnect: true }),
    shouldReconnect: () =>
      !!runId.value &&
      (run.value.status === 'queued' || run.value.status === 'running' || run.value.status === 'waiting_human'),
  })
  const heartbeat = createWsHeartbeat({
    onTimeout: () => {
      const socket = ws
      ws = undefined
      wsConnected = false
      heartbeat.stop()
      socket?.close()
      wsReconnect.onClose()
    },
  })

  let timer: number | undefined
  let ws: WebSocket | undefined
  let wsConnected = false

  function teardownRealtime() {
    wsReconnect.reset()
    heartbeat.stop()
    const socket = ws
    ws = undefined
    socket?.close()
    wsConnected = false
    if (timer) {
      window.clearInterval(timer)
      timer = undefined
    }
  }

  async function initAfterLoadSuccess(args: {
    applyDetailArtifactsDeepLink: () => boolean
    applyOutputDeepLinkFocus: () => boolean
    defaultNode: string | null | undefined
    syncAllMcpCallsFromRun: () => void
  }) {
    args.applyDetailArtifactsDeepLink()
    if (!args.applyOutputDeepLinkFocus() && !selected.value) selected.value = args.defaultNode || null
    args.syncAllMcpCallsFromRun()
    void rehydrateNodeEvents(selected.value)
    fetchSandboxLog(selected.value)
    connectWs()
    if (!timer) {
      timer = window.setInterval(() => {
        const active =
          run.value.status === 'queued' ||
          run.value.status === 'running' ||
          run.value.status === 'waiting_human'
        if (!active) return
        // Hidden tab: skip the frequent 2s tick (g1.2 / f5).
        if (typeof document !== 'undefined' && document.hidden) return
        // Auto path is always soft + silent — never hard load (g1.3).
        void loadRun(false, true)
        const sel = selected.value
        // Only skip REST once we already have displayable live events;
        // busy-only / empty live frames must keep the 2s poll fallback.
        const skipPoll =
          wsConnected &&
          !!sel &&
          liveNode.value === sel &&
          !!eventPages[sel]?.live &&
          (eventPages[sel]?.events.length || 0) > 0
        if (!skipPoll && sel) {
          const rh = rehydrateByNode[sel] || 'idle'
          // Do not auto-recover from error; keep polling only after ready.
          if (rh === 'error' || rh === 'loading') {
            /* stay put */
          } else if (rh === 'ready') {
            void fetchNodeEvents(sel)
          } else {
            void rehydrateNodeEvents(sel)
          }
        }
        if (nodeTab.value === 'sandbox') {
          fetchSandboxLog(selected.value, { intent: 'silent_poll' })
        }
        // Boot-stage empty state needs fresh sandbox row status/containerStatus.
        maybePollSandboxForBoot()
      }, 2000)
    }
  }

  function connectWs(opts?: { fromReconnect?: boolean }) {
    const id = runId.value
    if (!id) return
    if (opts?.fromReconnect) {
      const socket = ws
      ws = undefined
      wsConnected = false
      heartbeat.stop()
      socket?.close()
    }
    openRunEventsSocket<any>({
      runId: id,
      heartbeat,
      reconnect: wsReconnect,
      isCurrent: (socket) => ws === socket,
      adopt: (socket) => {
        ws = socket
      },
      onOpen: () => {
        wsConnected = true
      },
      onClosed: () => {
        wsConnected = false
        ws = undefined
      },
      onFrame: (m) => {
        if (m.type === 'node_enter') {
          applySidebarEnter(runId.value, m, run.value?.nodes)
        }
        if (m.type === 'status') noteSidebarRunStatus(runId.value, m.status)
        if (['node_enter', 'status', 'trace'].includes(m.type)) notifyRecentActivity()
        if (m.type === 'snapshot' && m.run?.id === id && opts?.fromReconnect) {
          void loadRun(false, true)
        }
        if (m.type === 'acp' && m.nodeId) {
          const wsEvents: AcpEvent[] = Array.isArray(m.events) ? m.events : []
          mergeLiveWsAcpPage(m.nodeId, wsEvents)
          if (typeof m.busy === 'boolean') {
            liveBusy[m.nodeId] = m.busy
          }
          liveNode.value = m.nodeId
          if (!manual.value) selected.value = m.nodeId
        } else if (
          m.type === 'trace' ||
          m.type === 'status' ||
          m.type === 'node_enter' ||
          m.type === 'artifact_edit'
        ) {
          if (m.type === 'artifact_edit') notifyRunArtifactEdit()
          if (m.type === 'status') liveNode.value = null
          loadRun(false, true)
          if (m.type === 'artifact_edit') refreshArtifactPreview?.(m)
        }
      },
    })
  }

  return {
    teardownRealtime,
    initAfterLoadSuccess,
    connectWs,
    get wsConnected() {
      return wsConnected
    },
  }
}
