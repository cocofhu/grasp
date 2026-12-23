// @vitest-environment node
import { expect, it } from 'vitest'
import tailwind from '../../tailwind.config.js'
import { featurePlugins as ui } from './registry.generated'
import { browserEntries, selectedPlugins } from './selection.generated'
import { loadLocaleMessages } from './api/shared/loadLocaleMessages'

it('assembles selected plugins without a browser and resolves every label in both languages', async () => {
  const enabled = selectedPlugins.has('web')
  expect(ui.plugins.map(p => p.owner).sort()).toEqual([...browserEntries.keys()].sort())
  if (!enabled) {
    expect(ui.pages).toEqual([])
    expect(ui.plugins).toEqual([])
    return
  }
  expect(ui.home).toBeTruthy()
  const styles = tailwind.content.filter(path => path.startsWith('../plugins/'))
  expect(styles.sort()).toEqual([...browserEntries.keys()].map(owner => '../plugins/' + owner + '/web/**/*.{vue,ts,js}').sort())
  expect(ui.pages.some(page => page.layout === 'login')).toBe(true)
  for (const language of ['zh-CN', 'en'] as const) {
    const messages = await loadLocaleMessages(language)
    const labels = [
      ...ui.pages.map(page => [page.id, page.titleKey]),
      ...ui.menus.flatMap(menu => [[menu.id, menu.labelKey], [menu.id, menu.groupKey]]),
      ...[...ui.panels, ...ui.toolbarWidgets, ...ui.composerWidgets].map(item => [item.id, item.titleKey]),
    ]
    for (const [id, key] of labels) {
      if (!key) continue
      const label = key.split('.').reduce<unknown>((value, segment) =>
        value && typeof value === 'object' ? (value as Record<string, unknown>)[segment] : undefined, messages)
      expect(label, `${language} ${id} needs ${key}`).toMatch(/\S/)
    }
  }
})

it('removes every artifact contribution together and exposes only the selected reference sources', () => {
  const enabled = browserEntries.has('artifact')
  expect(!!ui.artifacts).toBe(enabled)
  expect(ui.menus.some(menu => menu.to === '/artifacts')).toBe(enabled)
  expect(ui.panels.some(panel => panel.id === 'artifact.panel')).toBe(enabled)
  expect(ui.pages.some(page => page.path === '/artifacts')).toBe(enabled)
  expect(ui.pages.some(page => page.path === '/embed/sessions/:sessionId/artifacts')).toBe(enabled)
  const sources = ui.reference?.sources ?? []
  const parts = browserEntries.get('reference') ?? []
  expect(sources.some(source => source.kind === 'artifact')).toBe(parts.includes('artifact'))
  expect(sources.some(source => source.kind === 'github_issue')).toBe(parts.includes('github'))
  expect(sources.some(source => source.kind === 'conversation')).toBe(parts.includes('conversation'))
})
