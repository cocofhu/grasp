// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/plugins/api/shared/i18n'
import { loadLocaleMessages } from '@/plugins/api/shared/loadLocaleMessages'
import { loadAppMessages } from '@/test/appMessages'
import { apiErrorText, codedErrorMessage } from './apiErrors'
import { req } from './httpCore'

afterEach(() => {
  i18n.global.locale.value = 'zh-CN'
  vi.unstubAllGlobals()
})

function respond(status: number, body: unknown) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })))
}

describe('req error mapping', () => {
  it.each([
    ['en', 'The Conversation was not found.'],
    ['zh-CN', '会话不存在'],
  ] as const)('uses the plugin ID before the generic kind in %s and preserves the wire code', async (locale, message) => {
    await loadAppMessages(locale)
    const body = { id: 'Conversation.SessionNotFound', kind: 'NotFound', code: 'session_not_found' }
    respond(404, { ...body, message: 'fallback' })
    await expect(req('/x')).rejects.toMatchObject({ ...body, message })
    respond(404, { id: body.id, kind: body.kind })
    await expect(req('/x')).rejects.toMatchObject({ ...body, message })
    expect(apiErrorText({ code: body.id }, '')).toBe(message)
  })

  it('keeps the legacy translation when a new ID is not in this product', async () => {
    await loadAppMessages('en')
    const body = { id: 'Other.Missing', kind: 'NotFound', code: 'session_not_found', message: 'fallback' }
    expect(apiErrorText(body, '')).toBe('The Conversation was not found.')
  })

  it.each([
    ['en', 'The requested resource was not found.'],
    ['zh-CN', '找不到请求的资源。'],
  ] as const)('falls back to the kernel translation for an unknown plugin in %s', async (locale, message) => {
    await loadAppMessages(locale)
    const body = { id: 'Other.Missing', kind: 'NotFound', code: 'other_missing' }
    respond(404, { ...body, message: 'fallback' })
    const error = await req('/x').catch(e => e)
    expect(error).toMatchObject({ ...body, message })
    expect(codedErrorMessage(error)).toBe(message)
    expect(apiErrorText({ id: 'Kernel.NotFound' }, '')).toBe(message)
  })

  it('translates nested IDs, preserves parameters, and ignores malformed metadata', async () => {
    await loadAppMessages('en')
    const detail = { id: 'Agent.ZIPPathInvalid', params: { path: '../x' } }
    const body = { id: 'Agent.ImportRolledBack', params: { detail } }
    expect(apiErrorText(body, '')).toBe('The import failed and was rolled back: The ZIP contains an invalid path: ../x')
    expect(apiErrorText({ id: 'Unknown.Error', kind: 'Other', message: 'server' }, 'fallback')).toBe('server')
    expect(apiErrorText({ id: 'Unknown.Error', kind: 'Other', code: 'constructor' }, 'fallback')).toBe('fallback')
    respond(400, { id: {}, kind: [], message: 'server' })
    const error = await req('/x').catch(e => e)
    expect(error.message).toBe('server')
    expect(error).not.toHaveProperty('id')
    expect(error).not.toHaveProperty('kind')
  })

  it.each([
    ['en', 'Repositories api, web use directory name src. Change the directory name in repository settings.'],
    ['zh-CN', '目录名 src 被仓库 api、web 同时使用，请到仓库配置里修改目录名。'],
  ] as const)('translates a registered code and its parameters in %s', async (locale, message) => {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
    i18n.global.locale.value = locale
    const params = { dir: 'src', repos: ['api', 'web'] }
    respond(400, { code: 'repo_dir_conflict', message: 'fallback', params })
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

  it('ignores non-contract error, status and alias fields', async () => {
    respond(503, { error: 'server_halting', status: 'shutting_down', alias: 'unexpected' })
    const failure = await req('/x').catch(error => error)
    expect(failure).toMatchObject({ status: 503, message: '503 /x', code: undefined })
    expect(failure).not.toHaveProperty('alias')
  })

  it('keeps typed conflict details and ignores malformed metadata', async () => {
    const conflict = { code: 'conflict', message: 'Reload before saving', current: { id: 'c' }, revision: 4, field: 'name' }
    respond(409, conflict)
    await expect(req('/x')).rejects.toMatchObject(conflict)
    respond(409, { ...conflict, current: [], revision: '4', field: false, params: [] })
    const failure = await req('/x').catch(error => error)
    for (const key of ['current', 'revision', 'field', 'params']) expect(failure).not.toHaveProperty(key)
  })

  it('keeps the server message for a code outside the manifest', async () => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    respond(400, { code: 'unknown_code', message: '仓库凭据不可用：expired' })
    await expect(req('/x')).rejects.toMatchObject({ code: 'unknown_code', message: '仓库凭据不可用：expired' })
  })

  it('preserves a shutdown refusal alongside the localized drain message', async () => {
    i18n.global.setLocaleMessage('zh-CN', await loadLocaleMessages('zh-CN'))
    respond(503, { code: 'server_halting', message: 'Server is stopping' })
    await expect(req('/conversations/s1/turns', { method: 'POST' })).rejects.toMatchObject({
      status: 503, code: 'server_halting', message: i18n.global.t('common.shutdown.notAcceptingRequests'),
    })
  })

  it('keeps metadata and message for a non-draining 503', async () => {
    respond(503, { code: 'unknown_code', message: 'service is unavailable' })
    await expect(req('/conversations')).rejects.toMatchObject({ status: 503, code: 'unknown_code', message: 'service is unavailable' })
  })

  it('replaces the operator-facing missing-key error with plain copy', async () => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    const diagnostic = 'server secrets key is missing or invalid'
    respond(412, { code: 'secrets_key_missing', message: diagnostic })
    const err = await req('/installation/credentials', { method: 'POST', body: '{}' }).catch((e) => e)
    expect(err).toMatchObject({ status: 412, code: 'secrets_key_missing' })
    expect(err.message).toBe(i18n.global.t('errors.secrets_key_missing'))
    expect(err.message).not.toBe(diagnostic)
  })

  it('exposes a credential conflict through its parameters', async () => {
    respond(409, { code: 'alias_taken', message: 'credential alias is taken', params: { alias: 'example' } })
    await expect(req('/installation/credentials', { method: 'POST', body: '{}' })).rejects.toMatchObject({
      status: 409, code: 'alias_taken', params: { alias: 'example' },
    })
  })

  it.each([
    ['/opencode/providers', 'opencode_catalog_unavailable'],
    ['/opencode/providers/official/models', 'opencode_catalog_unavailable'],
    ['/acp-backends/opencode/models', 'model_catalog_unavailable'],
    ['/installation/model-connections/account/models', 'model_discovery_failed'],
    ['/sandboxes/1/log', 'sandbox_log_unavailable'],
  ])('rejects an upstream failure for %s with a localized message', async (path, code) => {
    i18n.global.setLocaleMessage('en', await loadLocaleMessages('en'))
    i18n.global.locale.value = 'en'
    respond(502, { code, message: 'upstream failed' })
    await expect(req(path)).rejects.toMatchObject({ status: 502, code, message: i18n.global.t(`errors.${code}`) })
  })

  it('keeps the session busy error code', async () => {
    respond(409, { code: 'sandbox_busy', message: 'session has unfinished turns' })
    await expect(req('/x', { method: 'POST', body: '{}' })).rejects.toMatchObject({ status: 409, code: 'sandbox_busy' })
  })
})
