import en from '@/locales/en/common.json'
import zh from '@/locales/zh-CN/common.json'

/** Model routing and effort copy only, for tests that otherwise mount with empty messages. */
export const modelSettingsMessages = {
  'zh-CN': { common: { routing: zh.common.routing, effort: zh.common.effort } },
  en: { common: { routing: en.common.routing, effort: en.common.effort } },
}
