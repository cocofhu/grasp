import { errorParams } from '@/lib/api/apiErrors'

type Translate = (key: string, named?: Record<string, unknown>) => string

/** Localizes a typed Conversation / repository API error by its code, else its message. */
export function conversationErrorText(e: unknown, t: Translate, te: (key: string) => boolean, locale = 'zh-CN'): string {
  const err = e as { code?: string; message?: string; params?: Record<string, unknown> } | null
  const key = `errors.${typeof err?.code === 'string' ? err.code : ''}`
  if (err?.code && te(key)) {
    return t(key, errorParams(err.params, locale))
  }
  return String(err?.message || e || '')
}

export function isSandboxLimitError(e: unknown): boolean {
  return (e as { code?: string } | null)?.code === 'sandbox_limit'
}
