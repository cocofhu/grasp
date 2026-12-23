import { api as identityApi } from '@plugins/identity/web/contracts/client'
// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { installationClient } from './installationClient'
import { agentsClient } from './agentsClient'

describe('API clients (Vitest 4 coverage: exercise request builders)', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        return new Response(JSON.stringify({ items: [], keys: [], status: 'ok' }), {
          status: 200,
          headers: {
            'Content-Type': 'application/json',
            'Content-Disposition': 'attachment; filename="pack.zip"',
          },
        })
      }),
    )
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('reads an API-account model catalog by encoded connection ID without sending credentials or a body', async () => {
    const result = { models: [{ id: 'provider/Exact.Model:latest', name: 'Provider model', source: 'discovered' }] }
    vi.mocked(fetch).mockResolvedValueOnce(new Response(JSON.stringify(result), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    expect(await installationClient.listModelConnectionModels('team/account name')).toEqual(result)
    const [url, options] = vi.mocked(fetch).mock.calls[0]!
    expect(String(url)).toBe('/api/installation/model-connections/team%2Faccount%20name/models')
    expect(options?.body).toBeUndefined()
    expect(options?.method || 'GET').toBe('GET')
  })

  it('drives the Codex device sign-in endpoints with encoded session IDs', async () => {
    await installationClient.getCodexDeviceLogin()
    await installationClient.startCodexDeviceLogin({ credentialId: 'cred-1' })
    await installationClient.pollCodexDeviceLogin('cdx/1')
    await installationClient.cancelCodexDeviceLogin('cdx/1')
    const calls = vi.mocked(fetch).mock.calls.map(([url, options]) => [String(url), options?.method || 'GET', options?.body])
    expect(calls).toEqual([
      ['/api/installation/credentials/codex/device', 'GET', undefined],
      ['/api/installation/credentials/codex/device', 'POST', JSON.stringify({ credentialId: 'cred-1' })],
      ['/api/installation/credentials/codex/device/cdx%2F1/poll', 'POST', undefined],
      ['/api/installation/credentials/codex/device/cdx%2F1', 'DELETE', undefined],
    ])
  })

  it('installationClient builds audit/credential/draft URLs and issues req', async () => {
    await identityApi.getInstallation()
    await identityApi.getInstallation()
    await identityApi.updateInstallation({ name: 'n2' })
    await installationClient.getSharedAgentConfig()
    await installationClient.putSharedAgentConfig({
      files: [],
      mcp: [],
      env: {},
      layout: {},
    })
    await installationClient.listCredentials()
    await installationClient.createCredential({
      type: 'custom',
      name: 'demo',
      value: 'secret',
    })
    await installationClient.putCredential('cred-1', {
      type: 'custom',
      name: 'demo',
      value: 'rotated',
    })
    await installationClient.removeCredential('cred-1')
    await identityApi.listAudit({
      time: '7d',
      actor: 'alice',
      callerKind: 'member',
      action: 'x',
      resource: 'r',
      sessionId: 'r',
      search: 'q',
      from: 'a',
      to: 'b',
      page: 2,
      pageSize: 10,
    })
    await identityApi.listAuditFacets({ time: '7d', sessionId: 'r', from: 'a', to: 'b' })
    const url = identityApi.exportAuditUrl({
      format: 'text',
      time: '7d',
      actor: 'alice',
      callerKind: 'member',
      action: 'x',
      resource: 'r',
      sessionId: 'r',
      search: 'q',
    })
    expect(url).toContain('/audit/export')
  })

  it('agentsClient list/get plus import error path', async () => {
    await agentsClient.listAgents()
    await agentsClient.getAgent('a1')
    const file = new File(['x'], 'a.zip')
    await agentsClient.importAgent(file, { targetName: 'n', mode: 'create' })
    ;(fetch as ReturnType<typeof vi.fn>).mockResolvedValueOnce(
      new Response('not-json', { status: 500 }),
    )
    await expect(agentsClient.importAgent(file, { targetName: 'n', mode: 'overwrite' })).rejects.toThrow()
  })
})
