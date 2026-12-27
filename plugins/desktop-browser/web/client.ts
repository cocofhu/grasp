import { req, rootWsUrl } from '@/plugins/api/transport/httpCore'
import type { components } from '@/plugins/api/schemas'

export type DesktopStatus = components['schemas']['SandboxDesktopStatus']

export const vncPath = (id: number) => `/sandbox-vnc/${id}/ws`

export const api = {
  /** The one noVNC address of a sandbox desktop and its active app preview. */
  sandboxVncWsUrl: (sandboxId: number) =>
    rootWsUrl(vncPath(sandboxId)),
  /** Sound of that desktop: raw PCM frames (see lib/shared/desktopAudio). */
  sandboxAudioWsUrl: (sandboxId: number, viewer: string) =>
    rootWsUrl(`/sandbox-audio/${sandboxId}/ws?viewer=${encodeURIComponent(viewer)}`),
  sandboxDesktop: (id: number) => req<DesktopStatus>(`/sandboxes/${id}/desktop`),
  /** holder=user must be renewed (heartbeat); the sandbox hands control back to the Agent after 30s. */
  setSandboxDesktopControl: (id: number, holder: 'user' | 'agent', client: string, opts?: { keepalive?: boolean }) =>
    req<DesktopStatus>(`/sandboxes/${id}/desktop/control`, {
      method: 'PUT',
      body: JSON.stringify({ holder, client }),
      ...(opts?.keepalive ? { keepalive: true } : {}),
    }),
}
