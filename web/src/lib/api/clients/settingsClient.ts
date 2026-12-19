import { req, rootWsUrl } from '../httpCore'
import type {
  HealthResponse,
  PlatformStatusMetrics,
} from '../apiTypes'
import type { components } from '../generated/openapi'

type SettingsResponse = components['schemas']['InstallationSettingsResponse']
type SettingsPatch = components['schemas']['InstallationSettingsPatch']

export const settingsClient = {
  health: () => req<HealthResponse>(`/health`),
  /** The one noVNC address of a sandbox desktop and its active app preview. */
  sandboxVncWsUrl: (sandboxId: number) =>
    rootWsUrl(`/sandbox-vnc/${sandboxId}/ws`),
  /** Sound of that desktop: raw PCM frames (see lib/shared/desktopAudio). */
  sandboxAudioWsUrl: (sandboxId: number) =>
    rootWsUrl(`/sandbox-audio/${sandboxId}/ws`),
  platformStatus: (params?: { timezone?: string; utcOffsetMinutes?: number }) => {
    const q = new URLSearchParams()
    if (params?.timezone) q.set('timezone', params.timezone)
    if (params?.utcOffsetMinutes != null && Number.isFinite(params.utcOffsetMinutes)) {
      q.set('utcOffsetMinutes', String(Math.round(params.utcOffsetMinutes)))
    }
    const qs = q.toString()
    return req<PlatformStatusMetrics>(qs ? `/stats/platform-status?${qs}` : '/stats/platform-status')
  },
  // platform settings (scheduling params)
  getSettings: () => req<SettingsResponse>('/settings'),
  updateSettings: (patch: SettingsPatch | Record<string, number | string>) =>
    req<SettingsResponse>('/settings', {
      method: 'PUT',
      body: JSON.stringify(patch),
    }),
}
