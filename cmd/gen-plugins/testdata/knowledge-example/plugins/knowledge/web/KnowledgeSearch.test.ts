// @vitest-environment node
import { expect, it } from 'vitest'
import { loadLocaleMessages } from '@/plugins/api/shared/loadLocaleMessages'

it('ships the search form and response labels in both languages', async () => {
  for (const locale of ['zh-CN', 'en'] as const) {
    const messages = await loadLocaleMessages(locale)
    for (const label of ['description', 'title', 'find', 'reply', 'error']) {
      expect(messages).toHaveProperty('pages.knowledge.' + label, expect.stringMatching(/\S/))
    }
  }
})
