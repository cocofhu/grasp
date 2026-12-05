import errorCodes from '@/data/errorCodes.generated.json'
import { i18n } from '../shared/i18n'

const migratedCodes = new Set<string>(errorCodes)

interface ErrorBody {
  code?: unknown
  message?: unknown
  error?: unknown
  params?: unknown
}

// Lists join in the reader's language, and a nested coded error (a cause the
// server carries as a parameter) is translated like a response body.
export function errorParams(params: unknown, locale: string): Record<string, unknown> {
  if (!params || typeof params !== 'object' || Array.isArray(params)) return {}
  const separator = locale.toLowerCase().startsWith('zh') ? '、' : ', '
  const named: Record<string, unknown> = {}
  for (const [name, value] of Object.entries(params)) {
    if (Array.isArray(value)) named[name] = value.map(String).join(separator)
    else if (isErrorBody(value)) named[name] = apiErrorText(value, String(value.message ?? ''))
    else named[name] = value
  }
  if (typeof named.setting === 'string' && i18n.global.te(`pages.settings.labels.${named.setting}`)) {
    named.setting = i18n.global.t(`pages.settings.labels.${named.setting}`)
  }
  return named
}

function isErrorBody(value: unknown): value is ErrorBody {
  return !!value && typeof value === 'object' && typeof (value as ErrorBody).code === 'string'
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
  // Legacy responses never carry message, and some reuse a migrated code with
  // another meaning (an artifact edit's session_busy), so they keep the older lookup.
  if (message && migratedCodes.has(code)) {
    return translator.t(`errors.${code}`, errorParams(body?.params, translator.locale.value))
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
