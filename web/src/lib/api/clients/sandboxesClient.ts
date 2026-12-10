import { origin, req, wsUrl } from '../httpCore'
import type {
  DesktopStatus,
  SandboxCapacity,
  SandboxCleanupResult,
  SandboxDestroyResult,
  SandboxLogView,
  SandboxStopResult,
  SandboxView,
} from '../apiTypes'

export const sandboxesClient = {
  sandboxCapacity: () => req<SandboxCapacity>('/sandboxes/capacity'),
  // Sandboxes across all purposes and backends.
  listSandboxes: () => req<SandboxView[]>('/sandboxes'),
  getSandbox: (id: number) => req<SandboxView>(`/sandboxes/${id}`),
  stopSandbox: (id: number) => req<SandboxStopResult>(`/sandboxes/${id}/stop`, { method: 'POST' }),
  destroySandbox: (id: number) => req<SandboxDestroyResult>(`/sandboxes/${id}`, { method: 'DELETE' }),
  cleanupSandboxes: () => req<SandboxCleanupResult>('/sandboxes/cleanup', { method: 'POST' }),
  sandboxTerminalWsUrl: (id: number) => wsUrl(`/sandboxes/${id}/terminal`),
  sandboxIdeUrl: (id: number) => `${origin()}/sandbox/${id}/?folder=/root/workspace`,
  // Reverse-proxy to the in-container acp-bridge native web UI (8765). The
  // trailing slash matters so the UI resolves its relative assets/WS against
  // this subpath (document.baseURI).
  sandboxBridgeUrl: (id: number) => `${origin()}/sandbox-bridge/${id}/`,

  sandboxDesktop: (id: number) => req<DesktopStatus>(`/sandboxes/${id}/desktop`),
  /** holder=user must be renewed (heartbeat); the sandbox hands control back to the Agent after 30s. */
  setSandboxDesktopControl: (id: number, holder: 'user' | 'agent', client: string, opts?: { keepalive?: boolean }) =>
    req<DesktopStatus>(`/sandboxes/${id}/desktop/control`, {
      method: 'PUT',
      body: JSON.stringify({ holder, client }),
      ...(opts?.keepalive ? { keepalive: true } : {}),
    }),
  sandboxLog: (id: number, opts?: { signal?: AbortSignal }) =>
    req<SandboxLogView>(
      `/sandboxes/${id}/log`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
}
