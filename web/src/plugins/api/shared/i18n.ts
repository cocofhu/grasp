import { createI18n } from 'vue-i18n'
import type { AppLocale } from './loadLocaleMessages'

export const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN' as AppLocale,
  fallbackLocale: 'zh-CN',
  missingWarn: false,
  fallbackWarn: false,
  messages: {},
})

/** Request headers that ask the server to render its text in the UI language. */
export function acceptLanguage(): { 'Accept-Language': string } {
  return { 'Accept-Language': i18n.global.locale.value }
}
