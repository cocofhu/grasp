import type {
  Workspace,
  AuditEvent,
  AuditFacets,
  AuditStats,
} from '../../shared/types'
import { origin, req } from '../httpCore'
import type { operations } from '../generated/openapi'
import type {
  PaginatedResponse,
  CredentialItem,
  CredentialPutBody,
  DeviceLoginStartBody,
  CredentialsResponse,
  CodexDeviceLoginPoll,
  CodexDeviceLoginSession,
  CodexDeviceLoginStatus,
  GitHubDeviceLoginPoll,
  GitHubDeviceLoginSession,
  GitHubDeviceLoginStatus,
  SharedAgentConfig,
  ModelConnection,
  ModelConnectionBody,
  ToolCapability,
  ModelConfiguration,
  ModelConfigurationBody,
} from '../apiTypes'
import type { components } from '../generated/openapi'

type CredentialStatusResponse<Operation extends 'cancelGitHubDeviceLogin' | 'cancelCodexDeviceLogin' | 'removeWorkspaceCredentialAccount'> =
  operations[Operation]['responses'][200]['content']['application/json']

export const workspaceClient = {
  listModelConfigurations: () => req<{ items: ModelConfiguration[] }>('/workspace/model-configurations'),
  createModelConfiguration: (body: ModelConfigurationBody) => req<ModelConfiguration>('/workspace/model-configurations', { method: 'POST', body: JSON.stringify(body) }),
  updateModelConfiguration: (id: string, body: Partial<ModelConfigurationBody>) => req<ModelConfiguration>(`/workspace/model-configurations/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteModelConfiguration: (id: string) => req<{ status: string }>(`/workspace/model-configurations/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  listModelConnections: () => req<{ items: ModelConnection[] }>('/workspace/model-connections'),
  listModelConnectionModels: (id: string) => req<operations['discoverConnectionModels']['responses'][200]['content']['application/json']>(`/workspace/model-connections/${encodeURIComponent(id)}/models`),
  createModelConnection: (body: ModelConnectionBody) => req<ModelConnection>('/workspace/model-connections', { method: 'POST', body: JSON.stringify(body) }),
  updateModelConnection: (id: string, body: Partial<ModelConnectionBody>) => req<ModelConnection>(`/workspace/model-connections/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  listToolCapabilities: () => req<{ items: ToolCapability[] }>('/workspace/tool-capabilities'),
  updateWorkspace: (body: components['schemas']['WorkspaceDetailsUpdate']) =>
    req<Workspace>('/workspace', { method: 'PATCH', body: JSON.stringify(body) }),
  getWorkspace: (opts?: { signal?: AbortSignal }) =>
    req<Workspace>('/workspace', opts?.signal ? { signal: opts.signal } : undefined),
  /** Workspace shared Agent baseline (extend layer before Agent overlay). */
  getSharedAgentConfig: () =>
    req<SharedAgentConfig>(`/workspace/shared-agent-config`),
  putSharedAgentConfig: (
    body: SharedAgentConfig,
  ) =>
    req<SharedAgentConfig>(`/workspace/shared-agent-config`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),

  /** Workspace-owned credentials. GET never returns plaintext; PUT accepts a new value. */
  listCredentials: () =>
    req<CredentialsResponse>(`/workspace/credentials`),
  createCredential: (body: CredentialPutBody) =>
    req<CredentialItem>(
      `/workspace/credentials`,
      { method: 'POST', body: JSON.stringify(body) },
    ),
  putCredential: (credentialId: string, body: CredentialPutBody) =>
    req<CredentialItem>(
      `/workspace/credentials/${encodeURIComponent(credentialId)}`,
      { method: 'PUT', body: JSON.stringify(body) },
    ),
  /** "Sign in with GitHub" (OAuth device flow); the device code and token stay on the server. */
  getGitHubDeviceLogin: () =>
    req<GitHubDeviceLoginStatus>(`/workspace/credentials/github/device`),
  startGitHubDeviceLogin: (body: DeviceLoginStartBody) =>
    req<GitHubDeviceLoginSession>(
      `/workspace/credentials/github/device`,
      { method: 'POST', body: JSON.stringify(body) },
    ),
  pollGitHubDeviceLogin: (sessionId: string) =>
    req<GitHubDeviceLoginPoll>(
      `/workspace/credentials/github/device/${encodeURIComponent(sessionId)}/poll`,
      { method: 'POST' },
    ),
  cancelGitHubDeviceLogin: (sessionId: string) =>
    req<CredentialStatusResponse<'cancelGitHubDeviceLogin'>>(
      `/workspace/credentials/github/device/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' },
    ),
  /** Codex ChatGPT device-code sign-in; the device auth ID and tokens stay on the server. */
  getCodexDeviceLogin: () =>
    req<CodexDeviceLoginStatus>(`/workspace/credentials/codex/device`),
  startCodexDeviceLogin: (body: DeviceLoginStartBody) =>
    req<CodexDeviceLoginSession>(
      `/workspace/credentials/codex/device`,
      { method: 'POST', body: JSON.stringify(body) },
    ),
  pollCodexDeviceLogin: (sessionId: string) =>
    req<CodexDeviceLoginPoll>(
      `/workspace/credentials/codex/device/${encodeURIComponent(sessionId)}/poll`,
      { method: 'POST' },
    ),
  cancelCodexDeviceLogin: (sessionId: string) =>
    req<CredentialStatusResponse<'cancelCodexDeviceLogin'>>(
      `/workspace/credentials/codex/device/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' },
    ),
  /** Removes a workspace-owned API account. DELETE without this suffix only clears the secret. */
  removeCredential: (credentialId: string) =>
    req<CredentialStatusResponse<'removeWorkspaceCredentialAccount'>>(
      `/workspace/credentials/${encodeURIComponent(credentialId)}/account`,
      { method: 'DELETE' },
    ),

  /** Workspace audit timeline (paginated). Default time window: 24h. */
  listAudit: (
    params?: {
      time?: string
      actor?: string
      callerKind?: string
      action?: string
      resource?: string
      runId?: string
      nodeId?: string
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
    if (params?.runId) q.set('runId', params.runId)
    if (params?.nodeId) q.set('nodeId', params.nodeId)
    if (params?.search) q.set('search', params.search)
    if (params?.from) q.set('from', params.from)
    if (params?.to) q.set('to', params.to)
    q.set('page', String(params?.page ?? 1))
    q.set('pageSize', String(params?.pageSize ?? 20))
    return req<PaginatedResponse<AuditEvent> & { stats?: AuditStats }>(
      `/workspace/audit?${q}`,
    )
  },

  /** Run / node / resource options for dual-mode audit filters. */
  listAuditFacets: (
    params?: {
      time?: string
      runId?: string
      from?: string
      to?: string
    },
  ) => {
    const q = new URLSearchParams()
    q.set('time', params?.time || '24h')
    if (params?.runId) q.set('runId', params.runId)
    if (params?.from) q.set('from', params.from)
    if (params?.to) q.set('to', params.to)
    return req<AuditFacets>(`/workspace/audit/facets?${q}`)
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
      runId?: string
      nodeId?: string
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
    if (params?.runId) q.set('runId', params.runId)
    if (params?.nodeId) q.set('nodeId', params.nodeId)
    if (params?.search) q.set('search', params.search)
    return `${origin()}/api/workspace/audit/export?${q}`
  },

}
