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

export function apiErrorText(body: ErrorBody | null | undefined, fallback: string): string {
  const code = typeof body?.code === 'string' ? body.code : undefined
  const message = typeof body?.message === 'string' ? body.message : ''
  const oldError = typeof body?.error === 'string' ? body.error : ''
  const serverText = message || oldError || fallback
  if (!code) return serverText
  const translator = i18n.global
  if (code === 'secrets_key_missing') return translator.t('common.errors.secretsKeyMissing')
  // Responses without a message predate registered codes, and some reuse a
  // code with another meaning (a device login's session_not_found).
  if (message && migratedCodes.has(code)) {
    return translator.t(`errors.${code}`, errorParams(body?.params, translator.locale.value))
  }
  return serverText
}

/** Older servers put the machine code in error alongside a diagnostic message. */
export function apiErrorCode(body: ErrorBody | null | undefined): string | undefined {
  if (typeof body?.code === 'string') return body.code
  return typeof body?.error === 'string' && /^[a-z]+(?:_[a-z0-9]+)+$/.test(body.error) ? body.error : undefined
}

/** Coded failures already carry localized text. Transport failures use the view's fallback. */
export function codedErrorMessage(error: unknown): string {
  return error instanceof Error && 'code' in error && typeof error.code === 'string' ? error.message : ''
}

export async function readErrorBody(res: Response) {
  try {
    return await res.json()
  } catch {
    return null
  }
}

/** The error a failed response throws: its translated text, status and code. */
export async function responseError(res: Response, fallback: string): Promise<Error & { status: number; code?: string }> {
  const body = await readErrorBody(res)
  const code = apiErrorCode(body)
  return Object.assign(new Error(apiErrorText(body, fallback)), { status: res.status, code })
}
