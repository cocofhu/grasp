import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import en from '../../locales/en.json'
import zh from '../../locales/zh-CN.json'
import { conversationErrorText } from './conversationErrors'

describe('conversation conflict messages', () => {
  const cases = [
    ['workspace_recovering', 'WorkspaceRecovering', '工作区正在恢复，请稍后重试。', 'The workspace is recovering. Try again shortly.'],
    ['queue_recovering', 'QueueRecovering', '消息队列正在恢复，请稍后重试。', 'The message queue is recovering. Try again shortly.'],
    ['session_closing', 'SessionClosing', '会话正在关闭，请稍后重试。', 'The session is closing. Try again shortly.'],
    ['session_reply_pending', 'SessionReplyPending', '会话中还有消息或回复正在处理，请稍后重试。', 'The session is still processing a message or reply. Try again shortly.'],
    ['session_busy', 'SessionBusy', '会话正忙，请稍后重试。', 'The session is busy. Try again shortly.'],
  ] as const

  for (const [locale, messages] of [['zh-CN', zh], ['en', en]] as const) {
    it(`uses codes and namespaced IDs in ${locale} regardless of the server message`, () => {
      const { t, te } = createI18n({ legacy: false, locale, messages: { [locale]: messages } }).global
      for (const [code, name, chinese, english] of cases) {
        const expected = locale === 'zh-CN' ? chinese : english
        const body = { code, message: 'workspace recovery in progress' }
        expect(conversationErrorText(body, t, te, locale)).toBe(expected)
        expect(conversationErrorText({ id: `Conversation.${name}` }, t, te, locale)).toBe(expected)
      }
    })

    it(`honors explicit busy reasons from older peers in ${locale}`, () => {
      const { t, te } = createI18n({ legacy: false, locale, messages: { [locale]: messages } }).global
      const busy = (reason: string) => conversationErrorText({ code: 'session_busy', params: { reason } }, t, te, locale)
      expect(busy('recovery')).toBe(messages.errors.workspace_recovering)
      expect(busy('closing')).toBe(messages.errors.session_closing)
      expect(busy('pending')).toBe(messages.errors.session_reply_pending)
      expect(busy('unknown')).toBe(messages.errors.session_busy)
    })
  }
})
