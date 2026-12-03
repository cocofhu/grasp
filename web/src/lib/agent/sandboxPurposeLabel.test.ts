import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import zhCommon from '@/locales/zh-CN/common.json'
import zhPages from '@/locales/zh-CN/pages.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'
import { sandboxPurposeLabelKey, sandboxSourceTextKey } from './sandboxPurposeLabel'

describe('sandboxPurposeLabel', () => {
  it('maps solo to the Solo session and keeps run separate', () => {
    expect(sandboxPurposeLabelKey('solo')).toBe('pages.sandboxes.purpose.solo')
    expect(sandboxPurposeLabelKey('run')).toBe('pages.sandboxes.purpose.run')

    expect(sandboxSourceTextKey('solo')).toBe('pages.sandboxes.source.solo')
    expect(sandboxSourceTextKey('run')).toBeNull()
  })

  it('zh/en labels name the Solo session', () => {
    const zh = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...zhCommon, ...zhPages } },
    })
    const en = createI18n({
      legacy: false,
      locale: 'en',
      messages: { en: { ...enCommon, ...enPages } },
    })

    expect(zh.global.t(sandboxPurposeLabelKey('solo'))).toBe('Solo')
    expect(zh.global.t(sandboxSourceTextKey('solo')!)).toBe('Solo 会话')

    expect(en.global.t(sandboxPurposeLabelKey('solo'))).toBe('Solo')
    expect(en.global.t(sandboxSourceTextKey('solo')!)).toBe('Solo session')
  })
})
