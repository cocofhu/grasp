import { apiErrorText, errorCode, type ErrorBody } from '@/plugins/api/transport/apiErrors'

type Translate = (key: string, named?: Record<string, unknown>) => string

/** Localizes a typed Conversation / repository API error by its code, else its message. */
export function conversationErrorText(e: unknown, t: Translate, te: (key: string) => boolean, locale = 'zh-CN'): string {
  return apiErrorText(e as ErrorBody | null, String(e || ''), { t, te, locale })
}

export function isSandboxLimitError(e: unknown): boolean {
  return errorCode(e as ErrorBody | null) === 'sandbox_limit'
}
