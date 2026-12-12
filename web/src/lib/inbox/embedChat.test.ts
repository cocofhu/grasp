// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  EMBED_PICK_MESSAGE,
  EMBED_THEME_MESSAGE,
  clearAllEmbedSessions,
  clearEmbedSession,
  directPreviewEmbedUrl,
  directPreviewReachableUrl,
  loadEmbedSession,
  parseEmbedPickMessage,
  parseEmbedThemeFromHash,
  parseEmbedLocaleFromHash,
  parseEmbedThemeMessage,
  parseEmbedTicketFromHash,
  previewSessionRequest,
  redeemEmbedTicket,
  saveEmbedSession,
} from './embedChat'
import { i18n } from '@/lib/shared/i18n'
import { loadLocaleMessages } from '@/lib/shared/loadLocaleMessages'

beforeEach(() => {
  sessionStorage.clear()
  localStorage.clear()
})
afterEach(() => {
  i18n.global.locale.value = 'zh-CN'
  vi.unstubAllGlobals()
})

describe('embedChat', () => {
  it('reads the ticket from the fragment', () => {
    expect(parseEmbedTicketFromHash('#ticket=abc')).toBe('abc')
    expect(parseEmbedTicketFromHash('#t=abc')).toBe('')
    expect(parseEmbedTicketFromHash('')).toBe('')
    const t = { ticket: 'a b', runId: 'r', nodeId: 'n', expiresAt: '' }
    expect(directPreviewEmbedUrl('http://10.0.0.5:18080/x#old', t, 'light')).toBe(
      'http://10.0.0.5:18080/x#__grasp_embed&run=r&node=n&ticket=a+b&theme=light',
    )
    expect(directPreviewEmbedUrl('http://10.0.0.5:18080/x', t, 'dark', 'zh-CN')).toBe(
      'http://10.0.0.5:18080/x#__grasp_embed&run=r&node=n&ticket=a+b&theme=dark&lang=zh-CN',
    )
    expect(directPreviewReachableUrl('http://127.0.0.1:18081/', '21.130.250.101')).toBe('http://21.130.250.101:18081/')
    expect(directPreviewReachableUrl('http://127.0.0.1:18081/', 'localhost')).toBe('http://127.0.0.1:18081/')
    expect(directPreviewReachableUrl('http://10.0.0.5:18081/', '21.130.250.101')).toBe('http://10.0.0.5:18081/')
  })

  it('reads the host theme from the fragment and from messages', () => {
    expect(parseEmbedThemeFromHash('#ticket=a&theme=light')).toBe('light')
    expect(parseEmbedThemeFromHash('#theme=dark')).toBe('dark')
    expect(parseEmbedThemeFromHash('#theme=neon')).toBeNull()
    expect(parseEmbedThemeMessage({ type: EMBED_THEME_MESSAGE, theme: 'light' })).toBe('light')
    expect(parseEmbedThemeMessage({ type: EMBED_THEME_MESSAGE, theme: 'x' })).toBeNull()
    expect(parseEmbedThemeMessage({ type: EMBED_PICK_MESSAGE, theme: 'light' })).toBeNull()
    expect(parseEmbedLocaleFromHash('#ticket=a&lang=zh-CN')).toBe('zh-CN')
    expect(parseEmbedLocaleFromHash('#lang=en')).toBe('en')
    expect(parseEmbedLocaleFromHash('#lang=unknown')).toBeNull()
    expect(parseEmbedLocaleFromHash('#ticket=a')).toBeNull()
  })

  it('keeps the drawer token per run/node and drops it once expired', () => {
    const now = Date.parse('2026-09-01T00:00:00Z')
    saveEmbedSession('r', 'n', { kind: 'solo', token: 'gse_x', expiresAt: '2026-09-01T01:00:00Z' })
    expect(loadEmbedSession('r', 'n', now)?.token).toBe('gse_x')
    expect(loadEmbedSession('r', 'other', now)).toBeNull()
    expect(loadEmbedSession('r', 'n', Date.parse('2026-09-01T02:00:00Z'))).toBeNull()
    expect(localStorage.length).toBe(0)

    saveEmbedSession('r', 'n', { kind: 'solo', token: 'gse_y', expiresAt: '2026-09-01T01:00:00Z' })
    clearEmbedSession('r', 'n')
    expect(loadEmbedSession('r', 'n', now)).toBeNull()

    saveEmbedSession('r', 'n', { kind: 'solo', token: 'gse_z', expiresAt: '2026-09-01T01:00:00Z' })
    saveEmbedSession('r2', 'n2', { kind: 'solo', token: 'gse_w', expiresAt: '2026-09-01T01:00:00Z' })
    localStorage.setItem('unrelated', 'keep')
    clearAllEmbedSessions()
    expect(loadEmbedSession('r', 'n', now)).toBeNull()
    expect(loadEmbedSession('r2', 'n2', now)).toBeNull()
    expect(localStorage.getItem('unrelated')).toBe('keep')
  })

  it('redeems with the embed header and rejects a session for another node', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ kind: 'solo', token: 'gse_z', runId: 'r', nodeId: 'n', expiresAt: '2026-09-01T12:00:00Z' })),
    )
    vi.stubGlobal('fetch', fetchMock)
    await expect(redeemEmbedTicket('tk', 'r', 'n')).resolves.toEqual({ kind: 'solo', token: 'gse_z', expiresAt: '2026-09-01T12:00:00Z' })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/embed-api/session')
    expect(init.credentials).toBe('omit')
    expect(init.headers['X-Grasp-Embed']).toBe('1')
    expect(JSON.parse(init.body)).toEqual({ ticket: 'tk' })

    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ kind: 'solo', token: 'gse_z', runId: 'r', nodeId: 'other', expiresAt: '2026-09-01T12:00:00Z' })),
    )
    await expect(redeemEmbedTicket('tk', 'r', 'n')).resolves.toBeNull()
    fetchMock.mockResolvedValueOnce(new Response('{}', { status: 401 }))
    await expect(redeemEmbedTicket('tk', 'r', 'n')).resolves.toBeNull()
    fetchMock.mockResolvedValueOnce(new Response('{}', { status: 502 }))
    await expect(redeemEmbedTicket('tk', 'r', 'n')).rejects.toThrow('502')
  })

  it.each(['share', 'app-preview', 'session', undefined])('rejects stored and redeemed credentials of kind %s', async (kind) => {
    const data = { kind, token: 'retired', expiresAt: '2099-01-01T01:00:00Z', runId: 'r', nodeId: 'n' }
    localStorage.setItem('grasp.embed.r.n', JSON.stringify(data))
    expect(loadEmbedSession('r', 'n')).toBeNull()
    expect(localStorage.getItem('grasp.embed.r.n')).toBeNull()
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(data))))
    await expect(redeemEmbedTicket('tk', 'r', 'n')).resolves.toBeNull()
  })

  it('accepts only well-formed pick messages', () => {
    expect(parseEmbedPickMessage({ type: EMBED_PICK_MESSAGE, payload: { selector: 'a.x', tagName: 'A', outerHTML: '<a>', url: 'http://h/p', extra: 1 } })).toEqual({
      selector: 'a.x',
      tagName: 'A',
      outerHTML: '<a>',
      text: undefined,
      url: 'http://h/p',
    })
    expect(parseEmbedPickMessage({ type: EMBED_PICK_MESSAGE, payload: { selector: ' ' } })).toBeNull()
    expect(parseEmbedPickMessage({ type: 'other', payload: { selector: 'a' } })).toBeNull()
    expect(parseEmbedPickMessage('grasp-embed:pick')).toBeNull()
  })

  it.each([
    ['zh-CN', '每条消息最多引用 8 个'],
    ['en', 'Each message can include up to 8 references.'],
  ] as const)('renders coded drawer errors in %s', async (locale, message) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    const body = { code: 'reference_limit', message: 'a message can include at most 8 references', error: 'a message can include at most 8 references', params: { limit: 8 } }
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status: 400 })))
    await expect(previewSessionRequest('/embed-api/solo/r', 'tk')('/messages')).rejects.toMatchObject({
      status: 400, code: 'reference_limit', params: { limit: 8 }, message,
    })
  })

  it('reads older drawer codes from error and keeps uncoded text', async () => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    const request = previewSessionRequest('/embed-api/solo/r', 'tk')
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'csrf', message: '请求未通过安全校验' }), { status: 403 })))
    await expect(request('/messages')).rejects.toMatchObject({ status: 403, message: i18n.global.t('errors.csrf') })
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: '会话已关闭' }), { status: 500 })))
    await expect(request('/messages')).rejects.toMatchObject({ status: 500, message: '会话已关闭' })
  })
})
