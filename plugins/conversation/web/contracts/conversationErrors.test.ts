// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { expect, it } from 'vitest'
import zh from '../../locales/zh-CN.json'
import en from '../../locales/en.json'
import { conversationErrorText } from './conversationErrors'

it.each([
  ['zh-CN', zh, '正在恢复', '正在关闭', '未完成'],
  ['en', en, 'recovering', 'closing', 'unfinished'],
] as const)('reports recovery and closing separately in %s', (locale, messages, recovery, closing, pending) => {
  const { t, te } = createI18n({ legacy: false, locale, messages: { [locale]: messages } }).global
  function busy(reason: string) {
    return conversationErrorText({ code: 'session_busy', params: { reason } }, t, te, locale)
  }
  expect(busy('recovery')).toContain(recovery)
  expect(busy('closing')).toContain(closing)
  expect(conversationErrorText({ code: 'session_busy', message: 'session is closing' }, t, te, locale)).toContain(closing)
  expect(busy('pending')).toContain(pending)
  expect(busy('unknown')).toBe(messages.errors.session_busy)
  expect(conversationErrorText({ code: 'session_busy', message: 'workspace recovery in progress' }, t, te, locale)).toContain(recovery)
})
