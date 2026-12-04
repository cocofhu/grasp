import { errorParams } from '@/lib/api/apiErrors'

type Translate = (key: string, named?: Record<string, unknown>) => string

/** Localizes a typed Solo / project API error by its code, else its message. */
export function soloErrorText(e: unknown, t: Translate, te: (key: string) => boolean, locale = 'zh-CN'): string {
  const err = e as { code?: string; message?: string; params?: Record<string, unknown> } | null
  const code = typeof err?.code === 'string' ? err.code : ''
  const shared = `errors.${code}`
  const key = te(shared) ? shared : `pages.solo.errors.${code}`
  if (code && te(key)) {
    return t(key, errorParams(err?.params, locale))
  }
  return String(err?.message || e || '')
}

export function isSandboxLimitError(e: unknown): boolean {
  return (e as { code?: string } | null)?.code === 'sandbox_limit'
}
