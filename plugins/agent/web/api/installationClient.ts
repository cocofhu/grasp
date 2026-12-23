import { req } from '@/plugins/api/transport/httpCore'
import type { operations } from '@/plugins/api/schemas'
import type {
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
} from '@/plugins/api/transport/apiTypes'

type CredentialStatusResponse<Operation extends 'cancelGitHubDeviceLogin' | 'cancelCodexDeviceLogin' | 'removeInstallationCredentialAccount'> =
  operations[Operation]['responses'][200]['content']['application/json']

export const installationClient = {
  listModelConfigurations: () => req<{ items: ModelConfiguration[] }>('/installation/model-configurations'),
  createModelConfiguration: (body: ModelConfigurationBody) => req<ModelConfiguration>('/installation/model-configurations', { method: 'POST', body: JSON.stringify(body) }),
  updateModelConfiguration: (id: string, body: Partial<ModelConfigurationBody>) => req<ModelConfiguration>(`/installation/model-configurations/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteModelConfiguration: (id: string) => req<{ status: string }>(`/installation/model-configurations/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  listModelConnections: () => req<{ items: ModelConnection[] }>('/installation/model-connections'),
  listModelConnectionModels: (id: string) => req<operations['discoverConnectionModels']['responses'][200]['content']['application/json']>(`/installation/model-connections/${encodeURIComponent(id)}/models`),
  createModelConnection: (body: ModelConnectionBody) => req<ModelConnection>('/installation/model-connections', { method: 'POST', body: JSON.stringify(body) }),
  updateModelConnection: (id: string, body: Partial<ModelConnectionBody>) => req<ModelConnection>(`/installation/model-connections/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  listToolCapabilities: () => req<{ items: ToolCapability[] }>('/installation/tool-capabilities'),
  /** Installation-wide Agent baseline (extend layer before Agent overlay). */
  getSharedAgentConfig: () =>
    req<SharedAgentConfig>(`/installation/shared-agent-config`),
  putSharedAgentConfig: (
    body: SharedAgentConfig,
  ) =>
    req<SharedAgentConfig>(`/installation/shared-agent-config`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),

  /** Installation-owned credentials. GET never returns plaintext; PUT accepts a new value. */
  listCredentials: () =>
    req<CredentialsResponse>(`/installation/credentials`),
  createCredential: (body: CredentialPutBody) =>
    req<CredentialItem>(
      `/installation/credentials`,
      { method: 'POST', body: JSON.stringify(body) },
    ),
  putCredential: (credentialId: string, body: CredentialPutBody) =>
    req<CredentialItem>(
      `/installation/credentials/${encodeURIComponent(credentialId)}`,
      { method: 'PUT', body: JSON.stringify(body) },
    ),
  /** "Sign in with GitHub" (OAuth device flow); the device code and token stay on the server. */
  getGitHubDeviceLogin: () =>
    req<GitHubDeviceLoginStatus>(`/installation/credentials/github/device`),
  startGitHubDeviceLogin: (body: DeviceLoginStartBody) =>
    req<GitHubDeviceLoginSession>(
      `/installation/credentials/github/device`,
      { method: 'POST', body: JSON.stringify(body) },
    ),
  pollGitHubDeviceLogin: (sessionId: string) =>
    req<GitHubDeviceLoginPoll>(
      `/installation/credentials/github/device/${encodeURIComponent(sessionId)}/poll`,
      { method: 'POST' },
    ),
  cancelGitHubDeviceLogin: (sessionId: string) =>
    req<CredentialStatusResponse<'cancelGitHubDeviceLogin'>>(
      `/installation/credentials/github/device/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' },
    ),
  /** Codex ChatGPT device-code sign-in; the device auth ID and tokens stay on the server. */
  getCodexDeviceLogin: () =>
    req<CodexDeviceLoginStatus>(`/installation/credentials/codex/device`),
  startCodexDeviceLogin: (body: DeviceLoginStartBody) =>
    req<CodexDeviceLoginSession>(
      `/installation/credentials/codex/device`,
      { method: 'POST', body: JSON.stringify(body) },
    ),
  pollCodexDeviceLogin: (sessionId: string) =>
    req<CodexDeviceLoginPoll>(
      `/installation/credentials/codex/device/${encodeURIComponent(sessionId)}/poll`,
      { method: 'POST' },
    ),
  cancelCodexDeviceLogin: (sessionId: string) =>
    req<CredentialStatusResponse<'cancelCodexDeviceLogin'>>(
      `/installation/credentials/codex/device/${encodeURIComponent(sessionId)}`,
      { method: 'DELETE' },
    ),
  /** Removes a installation-owned API account. DELETE without this suffix only clears the secret. */
  removeCredential: (credentialId: string) =>
    req<CredentialStatusResponse<'removeInstallationCredentialAccount'>>(
      `/installation/credentials/${encodeURIComponent(credentialId)}/account`,
      { method: 'DELETE' },
    ),
}
