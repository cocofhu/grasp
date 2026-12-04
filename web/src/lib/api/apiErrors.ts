import { i18n } from '../shared/i18n'

interface ErrorBody {
  code?: unknown
  message?: unknown
  error?: unknown
  params?: unknown
}

export function errorParams(params: unknown, locale: string): Record<string, unknown> {
  if (!params || typeof params !== 'object' || Array.isArray(params)) return {}
  const named = { ...params } as Record<string, unknown>
  if (Array.isArray(named.repos)) {
    named.repos = named.repos.map(String).join(locale.toLowerCase().startsWith('zh') ? '、' : ', ')
  }
  return named
}

export function apiErrorText(body: ErrorBody | null | undefined, fallback: string, keepLegacyCode = false): string {
  const code = typeof body?.code === 'string' ? body.code : undefined
  const message = typeof body?.message === 'string' ? body.message : ''
  const oldError = typeof body?.error === 'string' ? body.error : ''
  // A few legacy request callers also read the machine code from Error.message.
  const preferError = keepLegacyCode && (!code || oldError === code)
  const serverText = (preferError && oldError) || message || oldError || fallback
  if (!code) return serverText
  const translator = i18n.global
  if (code === 'secrets_key_missing') return translator.t('common.errors.secretsKeyMissing')
  const key = `errors.${code}`
  // Migrated responses copy message to error. A legacy endpoint may use the
  // same code with different meaning, so its response keeps the older lookup.
  if (message && (!oldError || oldError === message) && translator.te(key)) {
    return translator.t(key, errorParams(body?.params, translator.locale.value))
  }
  const legacy = `common.apiErrors.${code}`
  return translator.locale.value !== 'zh-CN' && translator.te(legacy) ? translator.t(legacy) : serverText
}

export async function readErrorBody(res: Response) {
  try {
    return await res.json()
  } catch {
    return null
  }
}

export async function responseErrorText(res: Response, fallback: string): Promise<string> {
  return apiErrorText(await readErrorBody(res), fallback)
}
