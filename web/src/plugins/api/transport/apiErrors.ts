import errorIds from 'virtual:grasp/error-ids'
import { i18n } from '../shared/i18n'

const codesById = new Map(Object.entries(errorIds).map(([code, id]) => [id, code]))

export interface ErrorBody {
  id?: unknown
  kind?: unknown
  code?: unknown
  message?: unknown
  params?: unknown
}

interface ErrorTranslator {
  t: (key: string, named?: Record<string, unknown>) => string
  te: (key: string) => boolean
  locale: string
}

// Preserve the snake_case codes used by existing UI actions, including when
// only a namespaced identifier is available.
export function errorCode(body: ErrorBody | null | undefined): string | undefined {
  const id = typeof body?.id === 'string' ? body.id : ''
  const code = typeof body?.code === 'string' ? body.code : undefined
  return codesById.get(id) ?? (code && codesById.get(code)) ?? code
}

function kernelCode(kind: unknown) {
  return typeof kind === 'string' ? codesById.get(`Kernel.${kind}`) : undefined
}

function isErrorBody(value: unknown): value is ErrorBody {
  if (!isRecord(value)) return false
  return typeof value.code === 'string' || (typeof value.id === 'string' && value.id.includes('.')) || !!kernelCode(value.kind)
}

// Lists join in the reader's language. Nested causes use the same translator
// and error vocabulary as the response itself.
function errorParams(params: unknown, translator: ErrorTranslator): Record<string, unknown> {
  if (!isRecord(params)) return {}
  const separator = translator.locale.toLowerCase().startsWith('zh') ? '、' : ', '
  const named: Record<string, unknown> = {}
  for (const [name, value] of Object.entries(params)) {
    if (Array.isArray(value)) named[name] = value.map(String).join(separator)
    else if (isErrorBody(value)) named[name] = apiErrorText(value, '', translator)
    else named[name] = value
  }
  if (typeof named.setting === 'string' && translator.te(`pages.settings.labels.${named.setting}`)) {
    named.setting = translator.t(`pages.settings.labels.${named.setting}`)
  }
  return named
}

export function apiErrorText(
  body: ErrorBody | null | undefined,
  fallback: string,
  translator: ErrorTranslator = { t: i18n.global.t, te: i18n.global.te, locale: i18n.global.locale.value },
): string {
  for (const code of [errorCode(body), kernelCode(body?.kind)]) {
    if (!code || !Object.hasOwn(errorIds, code)) continue
    const key = `errors.${code}`
    if (translator.te(key)) return translator.t(key, errorParams(body?.params, translator))
  }
  return typeof body?.message === 'string' && body.message ? body.message : fallback
}

/** Coded failures already carry localized text. Transport failures use the view's fallback. */
export function codedErrorMessage(error: unknown): string {
  return error instanceof Error && isErrorBody(error) ? error.message : ''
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
    code: errorCode(body),
    ...(typeof body.id === 'string' && { id: body.id }),
    ...(typeof body.kind === 'string' && { kind: body.kind }),
    ...(isRecord(body.params) && { params: body.params }),
    ...(isRecord(body.current) && { current: body.current }),
    ...(typeof body.revision === 'number' && { revision: body.revision }),
    ...(typeof body.field === 'string' && body.field && { field: body.field }),
  })
}
