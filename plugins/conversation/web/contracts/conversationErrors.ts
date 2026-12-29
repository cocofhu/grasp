import { apiErrorText, errorCode, type ErrorBody } from '@/plugins/api/transport/apiErrors'

type Translate = (key: string, named?: Record<string, unknown>) => string

/** Localizes a typed Conversation / repository API error by its code, else its message. */
export function conversationErrorText(e: unknown, t: Translate, te: (key: string) => boolean, locale = 'zh-CN'): string {
  const body = e as ErrorBody | null
  if (errorCode(body) === 'session_busy') {
    const reason = (body?.params as { reason?: unknown } | undefined)?.reason
    if (reason === 'recovery' || (!reason && body?.message === 'workspace recovery in progress')) return t('errors.session_recovering')
    if (reason === 'closing' || (!reason && body?.message === 'session is closing')) return t('pages.conversation.busyClosing')
    if (reason === 'pending') return t('pages.conversation.busyPending')
  }
  return apiErrorText(body, String(e || ''), { t, te, locale })
}

export function isSharingChanged(e: unknown): boolean {
  const body = e as ErrorBody | null
  return errorCode(body) === 'request_conflict' && (body?.params as { reason?: string })?.reason === 'projectSharingChanged'
}

export function isSandboxLimitError(e: unknown): boolean {
  return errorCode(e as ErrorBody | null) === 'sandbox_limit'
}
