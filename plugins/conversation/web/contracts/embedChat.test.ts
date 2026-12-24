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
import { conversationEmbedClient } from '../lib/conversation/conversationEmbedClient'
import { i18n } from '@/plugins/api/shared/i18n'
import { withoutReference } from '@/test/plugins'
import { loadLocaleMessages } from '@/plugins/api/shared/loadLocaleMessages'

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
    const t = { ticket: 'a b', sessionId: 'r', expiresAt: '' }
    expect(directPreviewEmbedUrl('http://10.0.0.5:18080/x#old', t, 'light')).toBe(
      'http://10.0.0.5:18080/x#__grasp_embed&sessionId=r&ticket=a+b&theme=light',
    )
    expect(directPreviewEmbedUrl('http://10.0.0.5:18080/x', t, 'dark', 'zh-CN')).toBe(
      'http://10.0.0.5:18080/x#__grasp_embed&sessionId=r&ticket=a+b&theme=dark&lang=zh-CN',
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

  it('keeps the drawer token per session and drops it once expired', () => {
    const now = Date.parse('2026-09-01T00:00:00Z')
    saveEmbedSession('r', { kind: 'conversation', token: 'gse_x', expiresAt: '2026-09-01T01:00:00Z' })
    expect(loadEmbedSession('r', now)?.token).toBe('gse_x')
    expect(loadEmbedSession('other', now)).toBeNull()
    expect(loadEmbedSession('r', Date.parse('2026-09-01T02:00:00Z'))).toBeNull()
    expect(localStorage.length).toBe(0)

    saveEmbedSession('r', { kind: 'conversation', token: 'gse_y', expiresAt: '2026-09-01T01:00:00Z' })
    clearEmbedSession('r')
    expect(loadEmbedSession('r', now)).toBeNull()

    saveEmbedSession('r', { kind: 'conversation', token: 'gse_z', expiresAt: '2026-09-01T01:00:00Z' })
    saveEmbedSession('r2', { kind: 'conversation', token: 'gse_w', expiresAt: '2026-09-01T01:00:00Z' })
    localStorage.setItem('unrelated', 'keep')
    clearAllEmbedSessions()
    expect(loadEmbedSession('r', now)).toBeNull()
    expect(loadEmbedSession('r2', now)).toBeNull()
    expect(localStorage.getItem('unrelated')).toBe('keep')
  })

  it('redeems with the embed header and rejects a session for another session', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ kind: 'conversation', token: 'gse_z', sessionId: 'r', expiresAt: '2026-09-01T12:00:00Z' })),
    )
    vi.stubGlobal('fetch', fetchMock)
    await expect(redeemEmbedTicket('tk', 'r')).resolves.toEqual({ kind: 'conversation', token: 'gse_z', expiresAt: '2026-09-01T12:00:00Z' })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/embed-api/session')
    expect(init.credentials).toBe('omit')
    expect(init.headers['X-Grasp-Embed']).toBe('1')
    expect(JSON.parse(init.body)).toEqual({ ticket: 'tk' })

    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ kind: 'conversation', token: 'gse_z', sessionId: 'other', expiresAt: '2026-09-01T12:00:00Z' })),
    )
    await expect(redeemEmbedTicket('tk', 'r')).resolves.toBeNull()
    fetchMock.mockResolvedValueOnce(new Response('{}', { status: 401 }))
    await expect(redeemEmbedTicket('tk', 'r')).resolves.toBeNull()
    fetchMock.mockResolvedValueOnce(new Response('{}', { status: 502 }))
    await expect(redeemEmbedTicket('tk', 'r')).rejects.toThrow('502')
  })

  it.each(['share', 'app-preview', 'session', undefined])('rejects stored and redeemed credentials of kind %s', async (kind) => {
    const data = { kind, token: 'retired', expiresAt: '2099-01-01T01:00:00Z', sessionId: 'r' }
    localStorage.setItem('grasp.embed.r', JSON.stringify(data))
    expect(loadEmbedSession('r')).toBeNull()
    expect(localStorage.getItem('grasp.embed.r')).toBeNull()
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(data))))
    await expect(redeemEmbedTicket('tk', 'r')).resolves.toBeNull()
  })

  it('keeps optional reference search inside the embedded conversation', async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ lane: 'conversation', items: [] })))
    vi.stubGlobal('fetch', fetchMock)
    const { scopedSearch } = conversationEmbedClient('s/1', 'tk')
    if (withoutReference) {
      expect(scopedSearch).toBeUndefined()
      return
    }
    const { signal } = new AbortController()
    await scopedSearch!('another-id', { lane: 'conversation', q: 'a&b' }, signal)
    expect(fetchMock).toHaveBeenCalledExactlyOnceWith('/embed-api/conversations/s%2F1/references/search?lane=conversation&q=a%26b', expect.objectContaining({
      signal, credentials: 'omit', headers: expect.objectContaining({ Authorization: 'Bearer tk' }),
    }))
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
    ['zh-CN', '每条消息最多引用 8 个', '请求过于频繁，请稍后再试'],
    ['en', 'Each message can include up to 8 references.', 'Too many requests. Try again shortly.'],
  ] as const)('renders drawer errors with the selected catalogs in %s', async (locale, message, generic) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    const body = { code: 'reference_limit', message: 'a message can include at most 8 references', params: { limit: 8 } }
    const classified = { ...body, id: 'Reference.ReferenceLimit', kind: 'ResourceExhausted' }
    const request = previewSessionRequest('/embed-api/conversations/r', 'tk')
    vi.stubGlobal('fetch', vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify(classified), { status: 400 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(body), { status: 400 })))
    expect(i18n.global.te('errors.reference_limit')).toBe(!withoutReference)
    await expect(request('/messages')).rejects.toMatchObject({
      ...classified, status: 400, message: withoutReference ? generic : message,
    })
    await expect(request('/messages')).rejects.toMatchObject({
      ...body, status: 400, message: withoutReference ? body.message : message,
    })
  })

  it('uses the same coded failures as the main API and ignores malformed responses', async () => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    const request = previewSessionRequest('/embed-api/conversations/r', 'tk')
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 'csrf', message: '请求未通过安全校验' }), { status: 403 })))
    await expect(request('/messages')).rejects.toMatchObject({ status: 403, message: i18n.global.t('errors.csrf') })
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: '会话已关闭' }), { status: 500 })))
    await expect(request('/messages')).rejects.toMatchObject({ status: 500, message: '500' })
  })
})
