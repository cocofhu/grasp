// @vitest-environment happy-dom
import { i18n } from '@/plugins/api/shared/i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../plugins/api/composables/useShutdownState', async () => {
  const actual = await vi.importActual<typeof import('../plugins/api/composables/useShutdownState')>(
    '../plugins/api/composables/useShutdownState',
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

import { getFeatures } from '@/plugins/api/features'
import { withoutReference } from './plugins'
import { api as agentApi } from '@plugins/agent/web/contracts/client'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { api as identityApi } from '@plugins/identity/web/contracts/client'
import { api as projectsApi } from '@plugins/projects/web/contracts/client'
import { api as sandboxApi } from '@plugins/sandbox/web/contracts/client'
import { authApi } from '@plugins/identity/web/contracts/client'
import { apiState } from '@/plugins/api/transport/httpCore'
import { mutationsBlocked, showDrainToast, shutdownState } from '../plugins/api/composables/useShutdownState'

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
    await expect(conversationApi.listNotifications()).resolves.toMatchObject({
      items: [{ sessionId: 'r1', unread: true }],
    })
    const lastCall = () => fetchMock.mock.calls[fetchMock.mock.calls.length - 1]
    expect(String(lastCall()?.[0])).toMatch(/\/notifications$/)

    fetchMock.mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
    await expect(conversationApi.markNotificationRead('r1')).resolves.toEqual({ status: 'ok' })
    const readCall = lastCall()
    expect(String(readCall?.[0])).toMatch(/\/notifications\/read$/)
    expect(readCall?.[1]).toMatchObject({ method: 'POST' })
    expect(JSON.parse(String(readCall?.[1]?.body))).toEqual({ sessionId: 'r1' })

    fetchMock.mockResolvedValueOnce(jsonResponse({ status: 'ok' }))
    await expect(conversationApi.markAllNotificationsRead()).resolves.toEqual({ status: 'ok' })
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

    await projectsApi.listRepositories()
    await projectsApi.getRepository('team/web')
    await projectsApi.listProjects()
    await projectsApi.createProject(project)
    await conversationApi.createConversation(session)

    expect(fetchMock.mock.calls.map(([url, options]) => [url, options?.method || 'GET', options?.body])).toEqual([
      ['/api/repositories', 'GET', undefined],
      ['/api/repositories/team%2Fweb', 'GET', undefined],
      ['/api/projects', 'GET', undefined],
      ['/api/projects', 'POST', JSON.stringify(project)],
      ['/api/conversations', 'POST', JSON.stringify(session)],
    ])
  })

  it('exposes picker requests only through the selected reference plugin', async () => {
    expect(conversationApi).not.toHaveProperty('searchLaunchReferences')
    expect(conversationApi).not.toHaveProperty('searchConversationReferences')
    const reference = getFeatures().reference
    expect(Boolean(reference)).toBe(!withoutReference)
    if (!reference) return

    const scoped = vi.fn().mockResolvedValue({ items: [] })
    const signal = new AbortController().signal
    await reference.client.scoped(scoped)('ignored', { lane: 'conversation', q: 'a b' }, signal)
    expect(scoped).toHaveBeenCalledWith('/references/search?lane=conversation&q=a+b', { signal })
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it.skipIf(withoutReference)('scopes reference searches to the launch repositories or a specific conversation', async () => {
    fetchMock.mockImplementation(() => Promise.resolve(jsonResponse({ lane: 'github', items: [] })))
    const client = getFeatures().reference!.client
    await client.launch({ lane: 'github', q: 'fix', agent: 'coder', repositories: ['web', 'api'] })
    await client.session('s/1', { lane: 'github', q: 'fix', kind: 'github_issue', state: 'open', page: 2 })

    expect(fetchMock.mock.calls.map(([url, options]) => [url, options?.method || 'GET', options?.body])).toEqual([
      ['/api/conversations/references/search?lane=github&q=fix&agent=coder&repositories=web%2Capi', 'GET', undefined],
      ['/api/conversations/s%2F1/references/search?lane=github&q=fix&kind=github_issue&state=open&page=2', 'GET', undefined],
    ])
  })

  it('covers agents, sandboxes, and settings', async () => {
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
      .mockResolvedValueOnce(jsonResponse({ id: 1, name: 's', status: 'running', createdAt: 't', updatedAt: 't', containerStatus: 'up', busy: false, connected: true, keepAlive: false, hasCodeServer: true, hasAcp: true }))
      .mockResolvedValueOnce(jsonResponse({ status: 'stopped' }))
      .mockResolvedValueOnce(jsonResponse({ stopped: 1, skipped: 0, failed: 0 }))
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

    await expect(agentApi.listAgents()).resolves.toEqual([agent])
    await expect(agentApi.createAgent(agent)).resolves.toEqual(agent)
    await expect(agentApi.saveAgent(agent)).resolves.toEqual({ status: 'ok' })
    await expect(agentApi.renameAgent('a1', 'a2')).resolves.toEqual(agent)
    await expect(agentApi.deleteAgent('a1')).resolves.toEqual({ status: 'ok' })
    await expect(agentApi.exportAgent('a1')).resolves.toBeInstanceOf(Blob)
    await expect(
      agentApi.importAgent(new File(['z'], 'a.zip'), { targetName: 'a1', mode: 'create' }),
    ).resolves.toEqual(agent)

    await expect(sandboxApi.listSandboxes()).resolves.toEqual([])
    await expect(sandboxApi.getSandbox(1)).resolves.toMatchObject({ id: 1 })
    await expect(sandboxApi.stopSandbox(1)).resolves.toEqual({ status: 'stopped' })
    await expect(sandboxApi.cleanupSandboxes()).resolves.toEqual({ stopped: 1, skipped: 0, failed: 0 })
    expect(sandboxApi.sandboxTerminalWsUrl(1)).toMatch(/\/sandboxes\/1\/terminal$/)
    expect(sandboxApi.sandboxTerminalWsUrl(1, 'task & 2')).toMatch(/\/sandboxes\/1\/terminal\?sessionId=task%20%26%202$/)
    expect(sandboxApi.sandboxIdeUrl(1)).toContain('/sandbox/1/?folder=/root/workspace')
    expect(sandboxApi.sandboxIdeUrl(1, '/root/workspace/a & b')).toContain('?folder=/root/workspace/a%20%26%20b')

    await expect(sandboxApi.sandboxLog(1)).resolves.toMatchObject({ live: true })
    await expect(conversationApi.sessionPreview('r1')).resolves.toEqual({ preview: null })
    await expect(conversationApi.listPreviewIssues('r1')).resolves.toEqual({ issues: [] })
    await expect(conversationApi.createPreviewIssue('r1', 'body', '#x', 5173, [])).resolves.toMatchObject({
      id: 'i1',
    })
    await expect(conversationApi.deletePreviewIssue('r1', 'i1')).resolves.toEqual({ status: 'ok' })
    await expect(identityApi.health()).resolves.toMatchObject({ ready: true })

    await expect(identityApi.getSettings()).resolves.toEqual({ items: [] })
    await expect(identityApi.updateSettings({ a: 1 })).resolves.toEqual({ items: [] })

    await expect(authApi.login('u', 'p', '/conversations')).resolves.toMatchObject({ username: 'u' })
    await expect(authApi.logout()).resolves.toEqual({ status: 'ok' })
    await expect(authApi.me()).resolves.toMatchObject({ username: 'u' })
  })

  it('blocks mutations when draining and surfaces HTTP errors', async () => {
    vi.mocked(mutationsBlocked).mockReturnValue(true)
    shutdownState.message = 'draining'
    await expect(identityApi.updateInstallation({ name: 'x' })).rejects.toThrow('draining')
    expect(showDrainToast).toHaveBeenCalled()

    vi.mocked(mutationsBlocked).mockReturnValue(false)
    fetchMock.mockResolvedValueOnce(
      jsonResponse({ code: 'server_halting', message: 'bye' }, 503),
    )
    await expect(identityApi.getInstallation()).rejects.toThrow(i18n.global.t('common.shutdown.notAcceptingRequests'))

    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'workspace_failed', message: 'boom' }, 500))
    await expect(identityApi.getInstallation()).rejects.toThrow('boom')


    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'export_failed', message: 'export fail' }, 500))
    await expect(agentApi.exportAgent('a')).rejects.toThrow('export fail')

    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'import_failed', message: 'import fail' }, 400))
    await expect(
      agentApi.importAgent(new File(['z'], 'a.zip'), { targetName: 'a', mode: 'create' }),
    ).rejects.toThrow('import fail')

  })
})

describe('getGlobalTokenStats window fallback (g1.2)', () => {
  it('omits window by falling back to all, not 30d', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ window: 'all', empty: true }))
    await conversationApi.getGlobalTokenStats({})
    const url = String(fetchMock.mock.calls[0]?.[0])
    expect(url).toMatch(/\/stats\/token\?/)
    expect(new URL(url, 'http://localhost').searchParams.get('window')).toBe('all')
  })

  it('passes an explicit window through', async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse({ window: '30d', empty: true }))
    await conversationApi.getGlobalTokenStats({ window: '30d' })
    const url = String(fetchMock.mock.calls[0]?.[0])
    expect(new URL(url, 'http://localhost').searchParams.get('window')).toBe('30d')
  })
})
