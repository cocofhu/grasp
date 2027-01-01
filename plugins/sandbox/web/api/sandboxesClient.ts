import { SANDBOX_WORKSPACE } from '../contracts/sandboxDisplayState'
import { origin, req, wsUrl } from '@/plugins/api/transport/httpCore'
import type { operations } from '@/plugins/api/schemas'
import type {
  SandboxCapacity,
  SandboxCleanupResult,
  SandboxLogView,
  SandboxStopResult,
  SandboxView,
} from '@/plugins/api/transport/apiTypes'

type SandboxKeepAliveInput = operations['setSandboxKeepAlive']['requestBody']['content']['application/json']

export const sandboxesClient = {
  sandboxCapacity: () => req<SandboxCapacity>('/sandboxes/capacity'),
  // Sandboxes across all purposes and backends.
  listSandboxes: (signal?: AbortSignal) => req<SandboxView[]>('/sandboxes', { signal }),
  projectShellTargets: (projectId: string) => req<Pick<SandboxView, 'id' | 'projectId' | 'status'>[]>(
    '/sandboxes?projectId=' + encodeURIComponent(projectId),
  ),
  getSandbox: (id: number) => req<SandboxView>(`/sandboxes/${id}`),
  wakeSandbox: (id: number) => req<SandboxView>(`/sandboxes/${id}/wake`, { method: 'POST' }),
  setSandboxKeepAlive: (id: number, keepAlive: boolean) =>
    req<SandboxView>(`/sandboxes/${id}/keep-alive`, { method: 'PUT', body: JSON.stringify({ keepAlive } satisfies SandboxKeepAliveInput) }),
  stopSandbox: (id: number) => req<SandboxStopResult>(`/sandboxes/${id}/stop`, { method: 'POST' }),
  cleanupSandboxes: () => req<SandboxCleanupResult>('/sandboxes/cleanup', { method: 'POST' }),
  sandboxTerminalWsUrl: (id: number, sessionId?: string, projectId?: string) => {
    const query = [
      sessionId && 'sessionId=' + encodeURIComponent(sessionId),
      projectId && 'projectId=' + encodeURIComponent(projectId),
    ].filter(Boolean).join('&')
    return wsUrl(`/sandboxes/${id}/terminal${query ? '?' + query : ''}`)
  },
  sandboxIdeUrl: (id: number, workDir?: string) =>
    `${origin()}/sandbox/${id}/?folder=${encodeURIComponent(workDir || SANDBOX_WORKSPACE).replaceAll('%2F', '/')}`,
  sandboxLog: (id: number, opts?: { signal?: AbortSignal }) =>
    req<SandboxLogView>(
      `/sandboxes/${id}/log`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
}
