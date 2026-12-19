export { apiState, blobContentUrl } from './httpCore'
export type * from './apiTypes'

import { authRedirectPath } from '../composables/useAuth'
import { req } from './httpCore'
import type { AuthLoginResponse, AuthMeResponse, Account } from './apiTypes'
import { installationClient } from './clients/installationClient'
import { previewClient } from './clients/previewClient'
import { agentsClient } from './clients/agentsClient'
import { sandboxesClient } from './clients/sandboxesClient'
import { artifactsClient } from './clients/artifactsClient'
import { settingsClient } from './clients/settingsClient'
import { statsClient } from './clients/statsClient'
import { notificationsClient } from './clients/notificationsClient'
import { projectsClient } from './clients/projectsClient'
import { conversationClient } from './clients/conversationClient'
import { sshClient } from './clients/sshClient'

export const api = {
  ...installationClient,
  ...previewClient,
  ...agentsClient,
  ...sandboxesClient,
  ...artifactsClient,
  ...settingsClient,
  ...statsClient,
  ...notificationsClient,
  ...conversationClient,
  ...projectsClient,
  ...sshClient,
}

function authJSON<T>(path: string, method: string, body: object) {
  return req<T>(path, { method, body: JSON.stringify(body) })
}

const accountsPath = '/admin/accounts'

export const authApi = {
  setupStatus: () => req<{ required: boolean }>('/auth/setup'),
  setup: (username: string, password: string, setupCode: string, redirect = '/') =>
    authJSON<AuthLoginResponse>('/auth/setup', 'POST', { username, password, setupCode, redirect: authRedirectPath(redirect) }),
  changePassword: (current: string, next: string) =>
    authJSON<void>('/auth/password', 'PUT', { current_password: current, new_password: next }),
  accounts: () => req<Account[]>(accountsPath),
  createAccount: (username: string, password: string, isAdmin: boolean) =>
    authJSON<Account>(accountsPath, 'POST', { username, password, is_admin: isAdmin }),
  updateAccount: (username: string, patch: Partial<Pick<Account, 'is_admin' | 'disabled'>>) =>
    authJSON<Account>(`${accountsPath}/${encodeURIComponent(username)}`, 'PATCH', patch),
  resetPassword: (username: string, password: string) =>
    authJSON<void>(`${accountsPath}/${encodeURIComponent(username)}/password`, 'PUT', { new_password: password }),
  login: (username: string, password: string, redirect = '/') =>
    req<AuthLoginResponse>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password, redirect: authRedirectPath(redirect) }),
    }),
  logout: () => req<{ status: string }>('/auth/logout', { method: 'POST' }),
  me: () => req<AuthMeResponse>('/auth/me'),
}
