import { req } from '@/plugins/api/transport/httpCore'
import type { SSHGatewayInfo, UserSSHKey } from '@/plugins/api/transport/apiTypes'
import type { operations } from '@/plugins/api/schemas'

type SSHGatewayResponse = operations['getInstallationSshGateway']['responses'][200]['content']['application/json']

export const sshClient = {
  sshGateway: (): Promise<SSHGatewayInfo> => req<SSHGatewayResponse>('/ssh-gateway'),
  listSSHKeys: () => req<{ keys: UserSSHKey[] }>('/me/ssh-keys'),
  addSSHKey: (publicKey: string, name = '') =>
    req<UserSSHKey>('/me/ssh-keys', { method: 'POST', body: JSON.stringify({ name, publicKey }) }),
  deleteSSHKey: (id: number) => req<{ status: string }>(`/me/ssh-keys/${id}`, { method: 'DELETE' }),
}
