// @vitest-environment happy-dom
import { i18n } from '@/plugins/api/shared/i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/plugins/api/composables/useShutdownState', async () => {
  const actual = await vi.importActual<typeof import('@/plugins/api/composables/useShutdownState')>(
    '@/plugins/api/composables/useShutdownState',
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

import { artifactsClient as api } from './artifactsClient'
import { mutationsBlocked, shutdownState } from '@/plugins/api/composables/useShutdownState'

const fetchMock = vi.fn()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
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

describe('artifact client', () => {
  it('lists, reads, versions and deletes artifacts', async () => {
    fetchMock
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
  })

  it('handles drain and missing responses', async () => {
    shutdownState.message = 'draining'
    vi.mocked(mutationsBlocked).mockReturnValue(true)
    await expect(api.deleteArtifact('x')).rejects.toThrow('draining')

    shutdownState.message = ''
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

it('scopes both share operations to the exact session, revision, and recipient', async () => {
  fetchMock.mockResolvedValueOnce(jsonResponse(['to#2']))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
  expect(await api.artifactShares('from#1', 'id?', 2)).toEqual(['to#2'])
  await api.setArtifactShare('from#1', 'id?', 2, 'to#2', true)
  await api.setArtifactShare('from#1', 'id?', 2, 'to#2', false)
  const path = '/api/conversations/from%231/artifacts/id%3F/versions/2/shares'
  expect(fetchMock.mock.calls.map(([url, options]) => [String(url), options.method ?? 'GET'])).toEqual([
    [path, 'GET'], [path + '/to%232', 'PUT'], [path + '/to%232', 'DELETE'],
  ])
})
