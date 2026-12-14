// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/lib/shared/i18n'
import { loadLocaleMessages } from '@/lib/shared/loadLocaleMessages'
import { isClarifyVisitEndedError, req } from './httpCore'

afterEach(() => {
  i18n.global.locale.value = 'zh-CN'
  vi.unstubAllGlobals()
})

function respond(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })))
}

describe('req error mapping', () => {
  it.each([
    ['en', 'Repositories api, web use directory name src. Change the directory name in repository settings.'],
    ['zh-CN', '目录名 src 被仓库 api、web 同时使用，请到仓库配置里修改目录名。'],
  ] as const)('translates a registered code and its parameters in %s', async (locale, message) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    const params = { dir: 'src', repos: ['api', 'web'] }
    respond(400, { code: 'repo_dir_conflict', message: 'fallback', error: 'fallback', params })
    await expect(req('/x')).rejects.toMatchObject({ status: 400, code: 'repo_dir_conflict', message, params })
  })

  it.each([
    ['en', 'The import failed and was rolled back: The ZIP contains an invalid path: ../x'],
    ['zh-CN', '导入失败，已整次回滚：ZIP 包含非法路径：../x'],
  ] as const)('translates a cause carried as a coded parameter in %s', async (locale, message) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    const cause = { code: 'zip_path_invalid', message: 'the ZIP contains an invalid path: ../x', params: { path: '../x' } }
    respond(400, { code: 'import_rolled_back', message: 'fallback', params: { detail: cause } })
    await expect(req('/x')).rejects.toMatchObject({ code: 'import_rolled_back', message })
  })

  it.each([
    ['en', 'Agent inactivity timeout cannot be greater than 120.'],
    ['zh-CN', 'Agent 无活动超时 不能大于 120'],
  ] as const)('names the setting of a range error in %s', async (locale, message) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    respond(400, { code: 'setting_above_max', message: 'fallback', params: { setting: 'agent_idle_timeout_minutes', max: 120 } })
    await expect(req('/x')).rejects.toMatchObject({ code: 'setting_above_max', message })
  })

  it('keeps the legacy copy when another endpoint uses the same code', async () => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    respond(409, { code: 'session_busy', error: 'The artifact is being edited.' })
    await expect(req('/x')).rejects.toMatchObject({ code: 'session_busy', message: 'The artifact is being edited.' })
  })

  it('keeps the server message for a code outside the manifest', async () => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    respond(400, { code: 'unmigrated_code', message: '仓库凭据不可用：expired', error: '仓库凭据不可用：expired' })
    await expect(req('/x')).rejects.toMatchObject({ code: 'unmigrated_code', message: '仓库凭据不可用：expired' })
  })

  it('preserves a shutdown refusal alongside the localized drain message', async () => {
    i18n.global.setLocaleMessage('zh-CN', await loadLocaleMessages('zh-CN'))
    respond(503, { code: 'server_halting', status: 'shutting_down' })
    await expect(req('/solo/sessions/s1/turns', { method: 'POST' })).rejects.toMatchObject({
      status: 503, code: 'server_halting', message: i18n.global.t('common.shutdown.notAcceptingRequests'),
    })
  })

  it('keeps metadata and message for a non-draining 503', async () => {
    respond(503, { code: 'unknown_code', message: 'service is unavailable', error: 'old message' })
    await expect(req('/solo/sessions')).rejects.toMatchObject({ status: 503, code: 'unknown_code', message: 'service is unavailable' })
  })

  it('replaces the operator-facing missing-key error with plain copy', async () => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    const diagnostic = 'server secrets key is missing or invalid'
    respond(412, { code: 'secrets_key_missing', message: diagnostic, error: diagnostic })
    const err = await req('/workspace/credentials', { method: 'POST', body: '{}' }).catch((e) => e)
    expect(err).toMatchObject({ status: 412, code: 'secrets_key_missing' })
    expect(err.message).toBe(i18n.global.t('errors.secrets_key_missing'))
    expect(err.message).not.toBe(diagnostic)
  })

  it.each([{ alias: 'example' }, { params: { alias: 'example' } }])('passes through the credential alias with %j', async (extra) => {
    respond(409, { code: 'alias_taken', message: 'credential alias is taken', ...extra })
    await expect(req('/workspace/credentials', { method: 'POST', body: '{}' })).rejects.toMatchObject({
      status: 409, code: 'alias_taken', alias: 'example',
    })
  })

  it('keeps the server message for other errors', async () => {
    respond(400, { error: 'bad name' })
    await expect(req('/x', { method: 'POST', body: '{}' })).rejects.toThrow('bad name')
  })

  it.each(['en', 'zh-CN'] as const)('keeps an uncoded Solo error in %s', async (locale) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    const message = '会话已关闭'
    respond(500, { error: message })
    await expect(req('/solo/sessions/s-1')).rejects.toMatchObject({ status: 500, message })
  })

  it.each([true, false])('passes clarify_visit_ended autoRetryOnResume=%s through', async (autoRetryOnResume) => {
    respond(409, { error: '运行已结束，这条消息没有发送', code: 'clarify_visit_ended', autoRetryOnResume })
    const err = await req('/runs/r/nodes/n/reply', { method: 'POST', body: '{}' }).catch((e) => e)
    expect(err).toMatchObject({ status: 409, code: 'clarify_visit_ended', autoRetryOnResume })
    expect(err.message).toBe('运行已结束，这条消息没有发送')
    expect(isClarifyVisitEndedError(err)).toBe(true)
  })

  it('leaves autoRetryOnResume off other errors', async () => {
    respond(409, { error: 'busy', code: 'sandbox_busy', runningOpId: 'op-1' })
    const err = await req('/x', { method: 'POST', body: '{}' }).catch((e) => e)
    expect(err).toMatchObject({ code: 'sandbox_busy', runningOpId: 'op-1' })
    expect('autoRetryOnResume' in err).toBe(false)
    expect(isClarifyVisitEndedError(err)).toBe(false)
    expect(isClarifyVisitEndedError(null)).toBe(false)
  })
})
