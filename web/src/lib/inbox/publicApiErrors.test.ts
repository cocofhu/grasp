// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/lib/shared/i18n'
import { loadLocaleMessages } from '@/lib/shared/loadLocaleMessages'
import { publicAppPreviewClient } from './appPreviewShare'
import { redeemEmbedTicket } from './embedChat'
import { publicGateApi, publicShareErrorText } from './gateShareLink'

afterEach(() => {
  vi.unstubAllGlobals()
  i18n.global.locale.value = 'zh-CN'
})

const signal = new AbortController().signal

describe.each(['en', 'zh-CN'] as const)('public API errors in %s', locale => {
  it.each([
    [410, 'share_link_inactive', 'This share link is no longer active.', '此分享链接已失效。', () => publicAppPreviewClient('token').open(signal)],
    [400, 'invalid_request_body', 'The request body could not be read.', '无法读取请求体', () => publicAppPreviewClient('token').session('', signal)],
    [403, 'share_reply_denied', 'This link does not allow replies.', '当前链接权限不允许回复', () => publicGateApi.reply({ token: 'token', text: 'hello' })],
    [503, 'embed_unavailable', 'The embedded preview service is unavailable.', '嵌入式预览服务暂不可用。', () => redeemEmbedTicket('ticket', 'run', 'node')],
    [503, 'live_unavailable', 'Live variants are unavailable.', 'Live 变体服务暂不可用。', () => publicGateApi.liveSessions('token')],
    [400, 'live_session_ended', 'The Live session has ended.', 'Live 会话已结束', () => publicGateApi.liveDiscardAll('token')],
  ] as const)('renders %s %s through the client', async (status, code, en, zh, request) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({ code, error: 'legacy_code', message: 'diagnostic' }, { status })))
    await expect(request()).rejects.toMatchObject({ code, status, message: locale === 'en' ? en : zh })
  })

  it('reads a completed review from an HTTP 200 reply', async () => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    vi.stubGlobal('fetch', vi.fn(async () => Response.json({ code: 'already_done', error: 'already_done', message: 'diagnostic', status: 'used' })))
    const reply = await publicGateApi.reply({ token: 'token', text: 'hello' })
    expect(reply.status).toBe('used')
    expect(publicShareErrorText(reply, '')).toBe(i18n.global.t('errors.already_done'))
  })
})
