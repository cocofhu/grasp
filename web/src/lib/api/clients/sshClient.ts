import { req } from '../httpCore'
import type { SSHGatewayInfo, UserSSHKey } from '../apiTypes'
import type { operations } from '../generated/openapi'

type SSHGatewayResponse = operations['getInstallationSshGateway']['responses'][200]['content']['application/json']

export const sshClient = {
  sshGateway: (): Promise<SSHGatewayInfo> => req<SSHGatewayResponse>('/ssh-gateway'),
  listSSHKeys: () => req<{ keys: UserSSHKey[] }>('/me/ssh-keys'),
  addSSHKey: (publicKey: string, name = '') =>
    req<UserSSHKey>('/me/ssh-keys', { method: 'POST', body: JSON.stringify({ name, publicKey }) }),
  deleteSSHKey: (id: number) => req<{ status: string }>(`/me/ssh-keys/${id}`, { method: 'DELETE' }),
}
