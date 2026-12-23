// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { sshClient } from './sshClient'

describe('sshClient', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ enabled: true, keys: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } })))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('builds the gateway and key endpoints', async () => {
    await sshClient.sshGateway()
    await sshClient.listSSHKeys()
    await sshClient.addSSHKey('ssh-ed25519 AAAA', 'laptop')
    await sshClient.addSSHKey('ssh-ed25519 BBBB')
    await sshClient.deleteSSHKey(4)
    const calls = vi.mocked(fetch).mock.calls.map(([url, o]) => [String(url), o?.method || 'GET', o?.body])
    expect(calls).toEqual([
      ['/api/ssh-gateway', 'GET', undefined],
      ['/api/me/ssh-keys', 'GET', undefined],
      ['/api/me/ssh-keys', 'POST', JSON.stringify({ name: 'laptop', publicKey: 'ssh-ed25519 AAAA' })],
      ['/api/me/ssh-keys', 'POST', JSON.stringify({ name: '', publicKey: 'ssh-ed25519 BBBB' })],
      ['/api/me/ssh-keys/4', 'DELETE', undefined],
    ])
  })
})
