import { computed, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import { api } from '../client'
import type { DesktopStatus } from '../client'

/** Status poll while the desktop panel is open. */
export const DESKTOP_POLL_MS = 3_000
/** Control renewal; the sandbox returns control to the Agent 30s after the last one. */
export const DESKTOP_HEARTBEAT_MS = 10_000
/** Consecutive status failures before polling stops. */
export const DESKTOP_POLL_MAX_FAILURES = 3

function newClientId(): string {
  const c = globalThis.crypto
  if (c && typeof c.randomUUID === 'function') return c.randomUUID()
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
}

/**
 * Soft interlock for the desktop image: while `control` is true this viewer
 * holds the desktop (holder=user, renewed every 10s) and the desktop MCP
 * refuses mouse and keyboard tools. Control goes back to the Agent when the
 * viewer returns it, leaves the page, hides the tab or unmounts the panel.
 * On the browser image nothing is reported.
 */
export function useDesktopControl(sandboxId: () => number | undefined, control: Ref<boolean>) {
  const status = ref<DesktopStatus | null>(null)
  const isDesktop = computed(() => status.value?.mode === 'desktop')
  /** Polling stopped after repeated failures without the sandbox ever answering. */
  const unavailable = ref(false)
  // A late reply or release from a previous screen must not affect a new take.
  let generation = 0
  let paused = false
  let client = ''
  let pollTimer: ReturnType<typeof setInterval> | null = null
  let beatTimer: ReturnType<typeof setInterval> | null = null
  let failures = 0

  async function refresh(): Promise<DesktopStatus | null> {
    const id = sandboxId()
    if (!id || paused) return null
    const currentGeneration = generation
    try {
      const current = await api.sandboxDesktop(id)
      if (id !== sandboxId() || currentGeneration !== generation) return null
      status.value = current
      failures = 0
      unavailable.value = false
      if (current.mode !== 'desktop') stopPolling()
      return current
    } catch {
      // Older runtimes have no desktop status endpoint; stop asking.
      if (id === sandboxId() && currentGeneration === generation && ++failures >= DESKTOP_POLL_MAX_FAILURES) {
        stopPolling()
        if (!status.value) unavailable.value = true
      }
      return null
    }
  }

  async function report(holder: 'user' | 'agent', owner: string, keepalive = false, id = sandboxId()) {
    if (!id) return
    const currentGeneration = generation
    try {
      const current = await api.setSandboxDesktopControl(id, holder, owner, keepalive ? { keepalive } : undefined)
      if (!paused && id === sandboxId() && currentGeneration === generation) status.value = current
    } catch {
      /* the next poll shows the real holder */
    }
  }

  function stopBeat() {
    if (beatTimer != null) clearInterval(beatTimer)
    beatTimer = null
  }

  function take() {
    if (paused || client) return
    generation++
    client = newClientId()
    const owner = client
    void report('user', owner)
    beatTimer = setInterval(() => {
      if (client === owner) void report('user', owner)
    }, DESKTOP_HEARTBEAT_MS)
  }

  function release(keepalive = false, id = sandboxId()) {
    stopBeat()
    if (!client) return
    generation++
    const owner = client
    client = ''
    void report('agent', owner, keepalive, id)
  }

  function stopPolling() {
    if (pollTimer != null) clearInterval(pollTimer)
    pollTimer = null
  }

  watch(control, (on) => {
    if (on && isDesktop.value) take()
    else if (!on) release()
  }, { flush: 'sync' })

  watch(isDesktop, (desktop) => {
    if (desktop && control.value) take()
  })

  function pause(keepalive = false, id = sandboxId()) {
    paused = true
    stopPolling()
    release(keepalive, id)
    generation++
    control.value = false
  }

  function onPageHide() {
    pause(true)
  }

  function onVisibility() {
    if (document.visibilityState === 'hidden' && control.value && isDesktop.value) control.value = false
  }

  function startPolling() {
    if (!sandboxId()) return
    void refresh()
    pollTimer = setInterval(() => void refresh(), DESKTOP_POLL_MS)
  }

  watch(sandboxId, (_, previous) => {
    pause(true, previous)
    status.value = null
    failures = 0
    unavailable.value = false
    resume()
  }, { flush: 'sync' })

  /** Polls again after giving up, e.g. once the screen connects and the sandbox is up. */
  function resume() {
    if ((!paused && !unavailable.value) || pollTimer != null) return
    paused = false
    failures = 0
    unavailable.value = false
    startPolling()
  }

  onMounted(() => {
    startPolling()
    window.addEventListener('pagehide', onPageHide)
    document.addEventListener('visibilitychange', onVisibility)
  })

  onBeforeUnmount(() => {
    pause(true)
    window.removeEventListener('pagehide', onPageHide)
    document.removeEventListener('visibilitychange', onVisibility)
  })

  /** The Agent is mid-turn: taking over makes its mouse/keyboard tools fail. */
  const agentBusy = computed(() => !!status.value?.agentActive)
  const userHolds = computed(() => status.value?.holder === 'user')

  return { status, isDesktop, unavailable, agentBusy, userHolds, refresh, pause, resume }
}
