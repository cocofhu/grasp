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
  expect(ui.pages.some(page => page.path === '/settings/ssh-keys')).toBe(true)
  for (const target of ['identity.sshKeys', 'sandbox.connect', 'sandbox.connections']) {
    expect(ui.widgets(target).some(item => item.id.startsWith('ssh-gateway.'))).toBe(browserEntries.has('ssh-gateway'))
  }
  expect(!!ui.desktop).toBe(browserEntries.has('desktop-browser'))
  expect(ui.home).toBeTruthy()
  expect(ui.session?.me).toBeTypeOf('function')
  expect(ui.session?.logout).toBeTypeOf('function')
  const styles = tailwind.content.filter(path => path.startsWith('../plugins/'))
  expect(styles.sort()).toEqual([...browserEntries.keys()].map(owner => '../plugins/' + owner + '/web/**/*.{vue,ts,js}').sort())
  expect(ui.pages.some(page => page.layout === 'login')).toBe(true)
  for (const language of ['zh-CN', 'en'] as const) {
    const messages = await loadLocaleMessages(language)
    for (const [owner, keys] of Object.entries({
      artifact: ['pages.artifactPreview.downloadRawTitle', 'pages.artifactList', 'pages.reactArtifactStage', 'errors.artifact_record_not_found'],
      reference: ['common.referenceDrop', 'errors.github_rate_limited'],
      agent: ['common.routing', 'common.effort', 'pages.installation.credentials', 'pages.installation.sharedAgent', 'pages.settingsOverview.modelStatus'],
      'ssh-gateway': ['pages.sshKeys.gatewayOff', 'pages.sshKeys.adminsOnly', 'pages.sshKeys.howTo', 'pages.conversation.sandboxInfo.ide'],
      'desktop-browser': ['pages.appPreview.desktop', 'pages.appPreview.novnc', 'pages.sandboxConsole.tabs.computer'],
      sandbox: ['pages.conversation.sandboxInfo', 'pages.sandboxStage.fixedIdeTitle', 'pages.sandboxStage.terminalMissing'],
      conversation: ['shell.statusMetrics', 'shell.notifications'],
    })) {
      for (const key of keys) {
        const check = expect(messages, language + ' ' + key)
        if (selectedPlugins.has(owner)) check.toHaveProperty(key)
        else check.not.toHaveProperty(key)
      }
    }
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

it('registers embedded pages only with Web, Page Harness and their owner', () => {
  const kinds = ['chat', 'image', 'demo']
  if (selectedPlugins.has('artifact')) kinds.push('artifacts')
  const paths = selectedPlugins.has('web') && selectedPlugins.has('page-harness')
    ? kinds.map(kind => '/embed/sessions/:sessionId/' + kind) : []
  expect(ui.pages.filter(page => page.layout === 'embed').map(page => page.path).sort()).toEqual(paths.sort())
})

it('removes every artifact contribution together and exposes only the selected reference sources', () => {
  const enabled = browserEntries.has('artifact')
  expect(!!ui.artifacts).toBe(enabled)
  expect(ui.menus.some(menu => menu.to === '/artifacts')).toBe(enabled)
  expect(ui.panels.some(panel => panel.id === 'artifact.panel')).toBe(enabled)
  expect(ui.pages.some(page => page.path === '/artifacts')).toBe(enabled)
  const sources = ui.reference?.sources ?? []
  expect(!!ui.reference?.client).toBe(browserEntries.has('reference'))
  expect(!!ui.reference?.hasReferenceDrag).toBe(browserEntries.has('reference'))
  expect(!!ui.reference?.readReferenceDrag).toBe(browserEntries.has('reference'))
  const parts = browserEntries.get('reference') ?? []
  expect(sources.some(source => source.kind === 'artifact')).toBe(parts.includes('artifact'))
  expect(sources.some(source => source.kind === 'github_issue')).toBe(parts.includes('github'))
  expect(sources.some(source => source.kind === 'github_pr')).toBe(parts.includes('github'))
  expect(sources.some(source => source.kind === 'conversation')).toBe(parts.includes('conversation'))
})
