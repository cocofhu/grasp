// @vitest-environment happy-dom
import { i18n } from '@/lib/shared/i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../composables/useShutdownState', async () => {
  const actual = await vi.importActual<typeof import('../composables/useShutdownState')>(
    '../composables/useShutdownState',
  )
  return {
    ...actual,
    mutationsBlocked: vi.fn(() => false),
    isDraining: vi.fn(() => false),
    isMutationMethod: actual.isMutationMethod,
    showDrainToast: vi.fn(),
    shutdownState: { mode: 'normal', graceRemainingSeconds: 0, message: '', checked: false },
  }
})

import { api, apiState, authApi } from './api'
import { mutationsBlocked, showDrainToast, shutdownState } from '../composables/useShutdownState'

const fetchMock = vi.fn()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
  apiState.online = false
  apiState.checked = false
  vi.mocked(mutationsBlocked).mockReturnValue(false)
  shutdownState.message = ''
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function jsonResponse(data: unknown, status = 200, headers?: Record<string, string>) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

describe('notifications client', () => {
  it('lists items and posts read / read-all without id arrays', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ items: [{ sessionId: 'r1', unread: true }] }))
    await expect(api.listNotifications()).resolves.toMatchObject({
      items: [{ sessionId: 'r1', unread: true }],
    })
    const lastCall = () => fetchMock.mock.calls[fetchMock.mock.calls.length - 1]
    expect(String(lastCall()?.[0])).toMatch(/\/notifications$/)

    fetchMock.mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
    await expect(api.markNotificationRead('r1')).resolves.toEqual({ status: 'ok' })
    const readCall = lastCall()
    expect(String(readCall?.[0])).toMatch(/\/notifications\/read$/)
    expect(readCall?.[1]).toMatchObject({ method: 'POST' })
    expect(JSON.parse(String(readCall?.[1]?.body))).toEqual({ sessionId: 'r1' })

    fetchMock.mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
    await expect(api.markAllNotificationsRead()).resolves.toEqual({ status: 'ok' })
    const allCall = lastCall()
    expect(String(allCall?.[0])).toMatch(/\/notifications\/read-all$/)
    expect(allCall?.[1]).toMatchObject({ method: 'POST' })
    expect(allCall?.[1]?.body).toBeUndefined()
  })
})

describe('api req helpers', () => {
  it('keeps repository selection separate from a project and its session space', async () => {
    fetchMock.mockImplementation(() => Promise.resolve(jsonResponse({})))
    const project = { name: 'Shop', requestId: 'create', repos: [{ repositoryId: 'web' }] }
    const session = { agentName: 'coder', requestId: 'launch', projectId: 'shop', spaceId: 'main' }

    await api.listRepositories()
    await api.getRepository('team/web')
    await api.listProjects()
    await api.createProject(project)
    await api.createConversation(session)
    await api.searchLaunchReferences({ lane: 'github', q: 'fix', agent: 'coder', repositories: ['web', 'api'] })

    expect(fetchMock.mock.calls.map(([url, options]) => [url, options?.method || 'GET', options?.body])).toEqual([
      ['/api/repositories', 'GET', undefined],
      ['/api/repositories/team%2Fweb', 'GET', undefined],
      ['/api/projects', 'GET', undefined],
      ['/api/projects', 'POST', JSON.stringify(project)],
      ['/api/conversations', 'POST', JSON.stringify(session)],
      ['/api/conversations/references/search?lane=github&q=fix&agent=coder&repositories=web%2Capi', 'GET', undefined],
    ])
  })

  it('covers agents, sandboxes, artifacts, and settings', async () => {
    const agent = { name: 'a1', files: [] }
    fetchMock
      .mockResolvedValueOnce(jsonResponse([agent]))
      .mockResolvedValueOnce(jsonResponse(agent))
      .mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
      .mockResolvedValueOnce(jsonResponse(agent))
      .mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
      .mockResolvedValueOnce(new Response('zip', { status: 200 }))
      .mockResolvedValueOnce(jsonResponse(agent))
      .mockResolvedValueOnce(jsonResponse([]))
      .mockResolvedValueOnce(jsonResponse({ id: 1, name: 's', profile: 'a1', status: 'running', createdAt: 't', updatedAt: 't', containerStatus: 'up', busy: false, connected: true, keepAlive: false, hasCodeServer: true, hasAcp: true }))
      .mockResolvedValueOnce(jsonResponse({ status: 'stopped' }))
      .mockResolvedValueOnce(jsonResponse({ stopped: 1, skipped: 0, failed: 0 }))
      .mockResolvedValueOnce(
        jsonResponse({ items: [{ id: 'art' }], total: 1, page: 1, pageSize: 10, hasMore: false }),
      )
      .mockResolvedValueOnce(
        jsonResponse({ items: [{ id: 'art' }], total: 1, page: 1, pageSize: 20, hasMore: false }),
      )
      .mockResolvedValueOnce(jsonResponse({ id: 'art', content: 'x' }))
      .mockResolvedValueOnce(jsonResponse([{ artifactId: 'art', revision: 1, sizeBytes: 1, createdAt: 't' }]))
      .mockResolvedValueOnce(jsonResponse({ artifactId: 'art', revision: 1, content: 'old' }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(jsonResponse({ content: 'log', live: true, found: true }))
      .mockResolvedValueOnce(jsonResponse({ preview: null }))
      .mockResolvedValueOnce(jsonResponse({ issues: [] }))
      .mockResolvedValueOnce(jsonResponse({ id: 'i1', sessionId: 'r', body: 'b', status: 'open', createdAt: 't' }))
      .mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
      .mockResolvedValueOnce(jsonResponse({ status: 'ok', ready: true }))
      .mockResolvedValueOnce(jsonResponse({ items: [] }))
      .mockResolvedValueOnce(jsonResponse({ items: [] }))
      .mockResolvedValueOnce(jsonResponse({ username: 'u', expires_at: 't' }))
      .mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
      .mockResolvedValueOnce(jsonResponse({ username: 'u', expires_at: 't' }))

    await expect(api.listAgents()).resolves.toEqual([agent])
    await expect(api.createAgent(agent)).resolves.toEqual(agent)
    await expect(api.saveAgent(agent)).resolves.toEqual({ status: 'ok' })
    await expect(api.renameAgent('a1', 'a2')).resolves.toEqual(agent)
    await expect(api.deleteAgent('a1')).resolves.toEqual({ status: 'ok' })
    await expect(api.exportAgent('a1')).resolves.toBeInstanceOf(Blob)
    await expect(
      api.importAgent(new File(['z'], 'a.zip'), { targetName: 'a1', mode: 'create' }),
    ).resolves.toEqual(agent)

    await expect(api.listSandboxes()).resolves.toEqual([])
    await expect(api.getSandbox(1)).resolves.toMatchObject({ id: 1 })
    await expect(api.stopSandbox(1)).resolves.toEqual({ status: 'stopped' })
    await expect(api.cleanupSandboxes()).resolves.toEqual({ stopped: 1, skipped: 0, failed: 0 })
    expect(api.sandboxTerminalWsUrl(1)).toMatch(/\/sandboxes\/1\/terminal$/)
    expect(api.sandboxIdeUrl(1)).toContain('/sandbox/1/')
    expect(api.sandboxBridgeUrl(1)).toContain('/sandbox-bridge/1/')

    await expect(
      api.listArtifacts({ sessionId: 's', q: 'x', page: 1, pageSize: 10 }),
    ).resolves.toMatchObject({ total: 1 })
    expect(String(fetchMock.mock.calls.at(-1)?.[0])).toMatch(
      /\/artifacts\?sessionId=s&q=x&page=1&pageSize=10$/,
    )
    await expect(
      api.listArtifacts({ sessionId: 's', page: 1, pageSize: 20, groupBy: 'session' }),
    ).resolves.toMatchObject({ total: 1 })
    expect(String(fetchMock.mock.calls.at(-1)?.[0])).toMatch(
      /\/artifacts\?sessionId=s&groupBy=session&page=1&pageSize=20$/,
    )
    await expect(api.artifactContent('art')).resolves.toMatchObject({ id: 'art' })
    await expect(api.artifactVersions('art')).resolves.toMatchObject([{ revision: 1 }])
    await expect(api.artifactVersionContent('art', 1)).resolves.toMatchObject({ content: 'old' })
    expect(api.artifactDownloadUrl('art')).toContain('/api/artifacts/art/download')
    await expect(api.deleteArtifact('art')).resolves.toBeUndefined()

    await expect(api.sandboxLog(1)).resolves.toMatchObject({ live: true })
    await expect(api.sessionPreview('r1')).resolves.toEqual({ preview: null })
    await expect(api.listPreviewIssues('r1')).resolves.toEqual({ issues: [] })
    await expect(api.createPreviewIssue('r1', 'body', '#x', 5173, [])).resolves.toMatchObject({
      id: 'i1',
    })
    await expect(api.deletePreviewIssue('r1', 'i1')).resolves.toEqual({ status: 'ok' })
    await expect(api.health()).resolves.toMatchObject({ ready: true })
    expect(api.sandboxVncWsUrl(3)).toMatch(/\/sandbox-vnc\/3\/ws$/)

    await expect(api.getSettings()).resolves.toEqual({ items: [] })
    await expect(api.updateSettings({ a: 1 })).resolves.toEqual({ items: [] })

    await expect(authApi.login('u', 'p', '/conversations')).resolves.toMatchObject({ username: 'u' })
    await expect(authApi.logout()).resolves.toEqual({ status: 'ok' })
    await expect(authApi.me()).resolves.toMatchObject({ username: 'u' })
  })

  it('blocks mutations when draining and surfaces HTTP errors', async () => {
    vi.mocked(mutationsBlocked).mockReturnValue(true)
    shutdownState.message = 'draining'
    await expect(api.updateInstallation({ name: 'x' })).rejects.toThrow('draining')
    expect(showDrainToast).toHaveBeenCalled()

    vi.mocked(mutationsBlocked).mockReturnValue(false)
    fetchMock.mockResolvedValueOnce(
      jsonResponse({ code: 'server_halting', message: 'bye' }, 503),
    )
    await expect(api.getInstallation()).rejects.toThrow(i18n.global.t('common.shutdown.notAcceptingRequests'))

    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'workspace_failed', message: 'boom' }, 500))
    await expect(api.getInstallation()).rejects.toThrow('boom')


    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'export_failed', message: 'export fail' }, 500))
    await expect(api.exportAgent('a')).rejects.toThrow('export fail')

    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'import_failed', message: 'import fail' }, 400))
    await expect(
      api.importAgent(new File(['z'], 'a.zip'), { targetName: 'a', mode: 'create' }),
    ).rejects.toThrow('import fail')

    vi.mocked(mutationsBlocked).mockReturnValue(true)
    await expect(api.deleteArtifact('x')).rejects.toThrow('draining')

    vi.mocked(mutationsBlocked).mockReturnValue(false)
    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'server_halting', message: 'sd' }, 503))
    await expect(api.deleteArtifact('x')).rejects.toThrow(i18n.global.t('common.shutdown.notAcceptingRequests'))

    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'artifact_missing', message: 'gone' }, 404))
    await expect(api.deleteArtifact('x')).rejects.toThrow('gone')
  })
})

describe('artifacts', () => {
  it('keeps the coded response when a download needs authentication', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'authentication_required', message: 'expired' }, 401))
    const where = window.location
    const navigate = vi.spyOn(where, 'assign').mockImplementation(() => {})
    try {
      await expect(api.packSessionArtifacts('run-1')).rejects.toMatchObject({ status: 401, code: 'authentication_required' })
      expect(navigate).toHaveBeenCalledOnce()
    } finally {
      navigate.mockRestore()
    }
  })

  it('packSessionArtifacts downloads zip with credentials and filename', async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(new Blob(['PK']), {
        status: 200,
        headers: {
          'Content-Type': 'application/zip',
          'Content-Disposition': 'attachment; filename="Demo-artifacts.zip"',
        },
      }),
    )
    const result = await api.packSessionArtifacts('run-1')
    expect(result.filename).toBe('Demo-artifacts.zip')
    expect(result.blob).toBeInstanceOf(Blob)
    const call = fetchMock.mock.calls[0]
    expect(String(call?.[0])).toContain('/conversations/run-1/artifacts/pack')
    expect(call?.[1]).toMatchObject({ credentials: 'include' })
  })
})

describe('getGlobalTokenStats window fallback (g1.2)', () => {
  it('omits window by falling back to all, not 30d', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ window: 'all', empty: true }))
    await api.getGlobalTokenStats({})
    const url = String(fetchMock.mock.calls[0]?.[0])
    expect(url).toMatch(/\/stats\/token\?/)
    expect(new URL(url, 'http://localhost').searchParams.get('window')).toBe('all')
  })

  it('passes an explicit window through', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ window: '30d', empty: true }))
    await api.getGlobalTokenStats({ window: '30d' })
    const url = String(fetchMock.mock.calls[0]?.[0])
    expect(new URL(url, 'http://localhost').searchParams.get('window')).toBe('30d')
  })
})
