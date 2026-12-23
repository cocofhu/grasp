import { origin, req, rootWsUrl, wsUrl } from '@/plugins/api/transport/httpCore'
import type { operations } from '@/plugins/api/schemas'
import type {
  DesktopStatus,
  SandboxCapacity,
  SandboxCleanupResult,
  SandboxLogView,
  SandboxStopResult,
  SandboxView,
} from '@/plugins/api/transport/apiTypes'

type SandboxKeepAliveInput = operations['setSandboxKeepAlive']['requestBody']['content']['application/json']

export const sandboxesClient = {
  /** The one noVNC address of a sandbox desktop and its active app preview. */
  sandboxVncWsUrl: (sandboxId: number) =>
    rootWsUrl(`/sandbox-vnc/${sandboxId}/ws`),
  /** Sound of that desktop: raw PCM frames (see lib/shared/desktopAudio). */
  sandboxAudioWsUrl: (sandboxId: number) =>
    rootWsUrl(`/sandbox-audio/${sandboxId}/ws`),
  sandboxCapacity: () => req<SandboxCapacity>('/sandboxes/capacity'),
  // Sandboxes across all purposes and backends.
  listSandboxes: () => req<SandboxView[]>('/sandboxes'),
  getSandbox: (id: number) => req<SandboxView>(`/sandboxes/${id}`),
  wakeSandbox: (id: number) => req<SandboxView>(`/sandboxes/${id}/wake`, { method: 'POST' }),
  setSandboxKeepAlive: (id: number, keepAlive: boolean) =>
    req<SandboxView>(`/sandboxes/${id}/keep-alive`, { method: 'PUT', body: JSON.stringify({ keepAlive } satisfies SandboxKeepAliveInput) }),
  stopSandbox: (id: number) => req<SandboxStopResult>(`/sandboxes/${id}/stop`, { method: 'POST' }),
  cleanupSandboxes: () => req<SandboxCleanupResult>('/sandboxes/cleanup', { method: 'POST' }),
  sandboxTerminalWsUrl: (id: number) => wsUrl(`/sandboxes/${id}/terminal`),
  sandboxIdeUrl: (id: number) => `${origin()}/sandbox/${id}/?folder=/root/workspace`,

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
