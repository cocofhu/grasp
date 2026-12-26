import { req } from '@/plugins/api/transport/httpCore'
import type { UserSSHKey } from '@/plugins/api/transport/apiTypes'

export const sshClient = {
  listSSHKeys: () => req<{ keys: UserSSHKey[] }>('/me/ssh-keys'),
  addSSHKey: (publicKey: string, name = '') =>
    req<UserSSHKey>('/me/ssh-keys', { method: 'POST', body: JSON.stringify({ name, publicKey }) }),
  deleteSSHKey: (id: number) => req<{ status: string }>(`/me/ssh-keys/${id}`, { method: 'DELETE' }),
}
