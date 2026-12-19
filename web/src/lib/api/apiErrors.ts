import errorCodes from '@/data/errorCodes.generated.json'
import { i18n } from '../shared/i18n'

const registeredCodes = new Set<string>(errorCodes)

interface ErrorBody {
  code?: unknown
  message?: unknown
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
  if (!code || !registeredCodes.has(code)) return message || fallback
  const translator = i18n.global
  return translator.t(`errors.${code}`, errorParams(body?.params, translator.locale.value))
}

/** Coded failures already carry localized text. Transport failures use the view's fallback. */
export function codedErrorMessage(error: unknown): string {
  return error instanceof Error && 'code' in error && typeof error.code === 'string' ? error.message : ''
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

/** Only expose the error contract and the server state needed to resolve a conflict. */
export async function responseError(res: Response, fallback: string) {
  const raw: unknown = await res.json().catch(() => null)
  const body = isRecord(raw) ? raw : {}
  return Object.assign(new Error(apiErrorText(body, fallback)), {
    status: res.status,
    code: typeof body.code === 'string' ? body.code : undefined,
    ...(isRecord(body.params) && { params: body.params }),
    ...(isRecord(body.current) && { current: body.current }),
    ...(typeof body.revision === 'number' && { revision: body.revision }),
    ...(typeof body.field === 'string' && body.field && { field: body.field }),
  })
}
