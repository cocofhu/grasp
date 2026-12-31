// @vitest-environment node
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { checkModules, checkLazyReact } from '../../vite-plugins/pluginModules'
import { createFeatureRegistry } from './api/registry'
import { pageKey, startWebPlugins, type WebPage, type WebPlugin } from './api/web'

const page: WebPage = {
  id: 'demo.items', name: 'items', path: '/items/:id', titleKey: 'route.items',
  load: async () => ({ default: {} }),
}
const menu = { page: page.id, id: 'demo.link', labelKey: 'nav.items', icon: 'test', target: 'sidebar', order: 10 } as const

function assemble(...plugins: WebPlugin[]) {
  const registry = createFeatureRegistry()
  plugins.forEach((plugin, index) => registry.add(['demo', 'extra'][index]!, plugin))
  return registry.features()
}

describe('browser registration', () => {
  it('keeps the registry local, with deterministic menus and no eager page loads', () => {
    const registry = createFeatureRegistry()
    const a = { ...page, path: '/items', home: true, load: () => { throw new Error('eager load') } }
    registry.add('demo', { pages: [a], menus: [menu, { ...menu, id: 'demo.first' }] })
    expect(() => registry.add('demo', {})).toThrow(/Duplicate Web plugin demo/)
    const ui = registry.features()
    expect(ui.menus.map(m => m.id)).toEqual(['demo.first', 'demo.link'])
    expect(ui.menus.map(m => m.to)).toEqual(['/items', '/items'])
    expect(ui.home).toBe('/items')
    expect(assemble().menus).toEqual([])
  })

  it.each(['/', '/*', '/:anything', '/preview/a', '/api', '/API/private', '/_internal', '/sandbox/vnc',
    '/assets/app.js', '/mcp', '/items/:id?', '/items//x', '/login', '/embed/sessions/:sessionId/chat'])(
    'rejects a reserved or noncanonical path %s', path => {
      expect(() => pageKey('demo', { ...page, path })).toThrow(/plugins\/demo\/web\/plugin.ts/)
    },
  )

  it('allows public layouts only for the approved owner, name and URL', () => {
    for (const layout of ['login', 'embed'] as const) {
      expect(() => pageKey('demo', { ...page, layout })).toThrow(/invalid page/)
    }
    const url = '/embed/sessions/:sessionId/chat'
    const embed = { ...page, path: url, layout: 'embed' as const, id: 'conversation.chat' }
    expect(pageKey('conversation', embed)).toBe('/embed/sessions/:/chat')
    expect(() => pageKey('demo', { ...embed, id: 'demo.chat' })).toThrow(/invalid page/)
    expect(() => pageKey('demo', { ...page, name: 'login' })).toThrow(/invalid page/)
  })

  it('accepts a shell session only from the identity plugin', () => {
    const session = {
      me: async () => ({ username: 'Ada', expires_at: '' }),
      logout: async () => {},
      productName: 'Acme',
    }
    expect(() => assemble({ session })).toThrow('Invalid Web session provider: demo')
    const login: WebPage = { ...page, id: 'identity.login', path: '/login', name: 'login', layout: 'login' }
    expect(() => assemble({ session, pages: [{ ...login, id: 'demo.login' }] })).toThrow(/invalid page/)
    const missing = createFeatureRegistry()
    missing.add('identity', { pages: [login] })
    expect(() => missing.features()).toThrow('Missing Web session provider: identity')
    const registry = createFeatureRegistry()
    registry.add('identity', { session, pages: [login] })
    expect(registry.features().session).toBe(session)
    expect(assemble().session).toBeUndefined()
  })

  it('rejects conflicting declarations before activation', () => {
    const second = { ...page, path: '/other', name: 'other' }
    expect(() => assemble({ pages: [page, second] })).toThrow(/Duplicate page/)
    expect(() => assemble({ pages: [page, { ...second, name: page.name, id: 'demo.y' }] })).toThrow(/Duplicate name/)
    expect(() => assemble({ pages: [page] }, { pages: [{ ...second, path: '/Items/:other', id: 'extra.x' }] })).toThrow(/Duplicate path .*demo, extra/)
    expect(() => assemble({ pages: [{ ...page, home: true }] })).toThrow(/Invalid home/)
    expect(() => assemble({ menus: [menu, menu] })).toThrow(/Duplicate menu/)
    expect(() => assemble({ menus: [menu] })).toThrow(/needs a static page/)
    expect(() => assemble({ pages: [page], menus: [menu] })).toThrow(/needs a static page/)
    expect(() => assemble({ panels: [{ id: 'p', order: 10, target: 'conversation.panel', component: {} }] })).toThrow(/demo.*needs conversation.panel/)
    expect(() => assemble({ provides: ['x'] }, { provides: ['x'] })).toThrow(/Duplicate UI provider x/)
    expect(() => assemble({ provides: ['x'], requires: ['y'] }, { provides: ['y'], requires: ['x'] })).toThrow(/demo -> extra -> demo/)
  })

  it('orders by dependencies and releases an application once in reverse order', async () => {
    const log: string[] = []
    const ui = assemble(
      { requires: ['ui'], activate({ signal, onDispose }) {
        log.push('consumer')
        onDispose(() => { expect(signal.aborted).toBe(true); log.push('stop consumer') })
      } },
      { provides: ['ui'], activate({ onDispose }) {
        log.push('provider')
        onDispose(async () => { log.push('stop provider') })
      } },
    )
    for (let i = 0; i < 2; i++) {
      const dispose = await startWebPlugins(ui.plugins)
      await dispose()
      await dispose()
      expect(log.splice(0)).toEqual(['provider', 'consumer', 'stop consumer', 'stop provider'])
    }
  })

  it('rolls back a failed activation, including its own cleanup', async () => {
    const stopped: string[] = []
    const ui = assemble(
      { activate({ onDispose }) { onDispose(() => { stopped.push('a') }) } },
      { activate({ onDispose }) { onDispose(() => { stopped.push('b') }); throw new Error('failed') } },
    )
    await expect(startWebPlugins(ui.plugins)).rejects.toMatchObject({
      message: expect.stringContaining('plugins/extra/web/plugin.ts'), cause: expect.objectContaining({ message: 'failed' }),
    })
    expect(stopped).toEqual(['b', 'a'])
  })
})

it('checks emitted modules and lazy chunks for absent plugins, missing entries and disabled parts', () => {
  const path = (file: string) => fileURLToPath(new URL('../../../plugins/' + file, import.meta.url))
  const entry = path('demo/web/plugin.ts')
  const source = path('demo/web/parts/first.ts')
  const selected = new Map([['demo', ['first']]])
  checkModules([entry, source, path('demo/web/editor.tsx'), path('demo/web/card.vue?vue&type=style')], selected)
  expect(() => checkModules([entry], selected)).toThrow(/Missing browser modules: demo\/web\/parts\/first/)
  for (const extra of ['other/web/editor.tsx', 'other/web/card.vue?vue&type=script', 'demo/web/parts/unselected.ts']) {
    expect(() => checkModules([entry, source, path(extra)], selected)).toThrow(/Unselected browser module/)
  }
})

describe('widget ownership', () => {
  const widget = { id: 'demo.menu', target: 'shell.leading', order: 1, component: {} } as const

  it('orders multiple contributions and never leaks them to another product', () => {
    const ui = assemble({ widgets: [widget] }, { widgets: [{ ...widget, id: 'extra.menu', order: 0 }] })
    expect(ui.widgets('shell.leading').map(item => item.id)).toEqual(['extra.menu', 'demo.menu'])
    expect(Object.isFrozen(ui.widgets('shell.leading'))).toBe(true)
    expect(assemble({}).widgets('shell.leading')).toEqual([])
    expect(() => assemble({ widgets: [widget, widget] })).toThrow(/Duplicate widget/)
    expect(() => assemble({}, { widgets: [widget] })).toThrow(/Invalid widget/)
    expect(() => assemble({ provides: ['shell.leading'] })).toThrow(/Reserved shell target/)
  })

  it('requires a selected provider for a plugin-defined target', () => {
    const capacity = { ...widget, target: 'extra.resources' } as const
    expect(() => assemble({ widgets: [capacity] })).toThrow(/needs extra.resources/)
    const ui = assemble({ widgets: [capacity] }, { provides: ['extra.resources'] })
    expect(ui.plugins.map(p => p.owner)).toEqual(['extra', 'demo'])
    expect(ui.widgets('extra.resources')).toEqual([capacity])
  })
})

it('keeps React out of the entry and all of its transitive static chunks', () => {
  const entry = { isEntry: true, imports: ['common'], moduleIds: ['main.ts'] }
  const common = { isEntry: false, imports: ['main'], moduleIds: ['vue.js'] }
  const editor = { isEntry: false, imports: [], moduleIds: ['/app/node_modules/react-dom/client.js'] }
  const chunks = new Map([['main', entry], ['common', common], ['editor', editor]])
  checkLazyReact(chunks)
  common.imports.push('editor')
  expect(() => checkLazyReact(chunks)).toThrow('React is eagerly loaded')
})
