import { i18n } from '@/plugins/api/shared/i18n'
import { loadLocaleMessages, type AppLocale } from '@/plugins/api/shared/loadLocaleMessages'

/** Loads the real catalogs into the app i18n, for code that translates through i18n.global. */
export async function loadAppMessages(locale: AppLocale = 'zh-CN'): Promise<void> {
  i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
  i18n.global.locale.value = locale
}
