import type { Installation, AuditFacets } from '@/plugins/api/shared/types'
import { origin, req } from '@/plugins/api/transport/httpCore'
import type {
  HealthResponse,
} from '@/plugins/api/transport/apiTypes'
import type { components } from '@/plugins/api/schemas'

type SettingsResponse = components['schemas']['InstallationSettingsResponse']
type SettingsPatch = components['schemas']['InstallationSettingsPatch']

export const settingsClient = {
  updateInstallation: (body: components['schemas']['InstallationDetailsUpdate']) =>
    req<Installation>('/installation', { method: 'PATCH', body: JSON.stringify(body) }),
  getInstallation: (opts?: { signal?: AbortSignal }) =>
    req<Installation>('/installation', opts?.signal ? { signal: opts.signal } : undefined),
  health: () => req<HealthResponse>(`/health`),
  // platform settings (scheduling params)
  getSettings: () => req<SettingsResponse>('/settings'),
  updateSettings: (patch: SettingsPatch | Record<string, number | string>) =>
    req<SettingsResponse>('/settings', {
      method: 'PUT',
      body: JSON.stringify(patch),
    }),
  /** Installation audit timeline (paginated). Default time window: 24h. */
  listAudit: (
    params?: {
      time?: string
      actor?: string
      callerKind?: string
      action?: string
      resource?: string
      sessionId?: string
      search?: string
      from?: string
      to?: string
      page?: number
      pageSize?: number
    },
  ) => {
    const q = new URLSearchParams()
    q.set('time', params?.time || '24h')
    if (params?.actor) q.set('actor', params.actor)
    if (params?.callerKind) q.set('callerKind', params.callerKind)
    if (params?.action) q.set('action', params.action)
    if (params?.resource) q.set('resource', params.resource)
    if (params?.sessionId) q.set('sessionId', params.sessionId)
    if (params?.search) q.set('search', params.search)
    if (params?.from) q.set('from', params.from)
    if (params?.to) q.set('to', params.to)
    q.set('page', String(params?.page ?? 1))
    q.set('pageSize', String(params?.pageSize ?? 20))
    return req<components['schemas']['AuditPage']>(
      `/installation/audit?${q}`,
    )
  },

  /** Session and resource options for audit filters. */
  listAuditFacets: (
    params?: {
      time?: string
      sessionId?: string
      from?: string
      to?: string
    },
  ) => {
    const q = new URLSearchParams()
    q.set('time', params?.time || '24h')
    if (params?.sessionId) q.set('sessionId', params.sessionId)
    if (params?.from) q.set('from', params.from)
    if (params?.to) q.set('to', params.to)
    return req<AuditFacets>(`/installation/audit/facets?${q}`)
  },

  /** Download URL for audit export (JSON); triggers meta-audit on server. */
  exportAuditUrl: (
    params?: {
      format?: 'json' | 'text'
      time?: string
      actor?: string
      callerKind?: string
      action?: string
      resource?: string
      sessionId?: string
      search?: string
    },
  ) => {
    const q = new URLSearchParams()
    q.set('format', params?.format || 'json')
    q.set('time', params?.time || '24h')
    if (params?.actor) q.set('actor', params.actor)
    if (params?.callerKind) q.set('callerKind', params.callerKind)
    if (params?.action) q.set('action', params.action)
    if (params?.resource) q.set('resource', params.resource)
    if (params?.sessionId) q.set('sessionId', params.sessionId)
    if (params?.search) q.set('search', params.search)
    return `${origin()}/api/installation/audit/export?${q}`
  },

}
