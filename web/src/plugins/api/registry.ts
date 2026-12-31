import type { Component } from 'vue'
import type { ArtifactFeature, ArtifactPreviewRegistration } from './artifact'
import type { ConversationWidget, ConversationWidgetPlacement } from './conversation'
import type { ReferenceFeature, ReferenceSource } from './reference'
import { pageKey, shellTargets, type WebWidget, type ConversationPanel, type WebMenu, type WebPage, type WebPlugin, type WebSession } from './web'

export interface DesktopFeature {
  panel: Component
  status(id: number): Promise<{ mode: string }>
  vncPath(id: number): string
}

export interface FeatureRegistry {
  registerDesktop(feature: DesktopFeature): void
  registerReference(feature: ReferenceFeature): void
  registerArtifacts(feature: ArtifactFeature): void
  registerArtifactPreview(preview: ArtifactPreviewRegistration): void
  registerConversationWidget(placement: ConversationWidgetPlacement, widget: ConversationWidget): void
}

interface Entry {
  owner: string
  plugin: WebPlugin
  sources: ReferenceSource[]
}

function ordered(entries: Map<string, Entry>) {
  const providers = new Map<string, Entry>()
  const builtins = new Set<string>(shellTargets)
  for (const entry of entries.values()) {
    for (const key of entry.plugin.provides ?? []) {
      const previous = providers.get(key)
      if (builtins.has(key)) throw new Error(`Reserved shell target ${key}`)
      if (!key || previous) throw new Error(`Duplicate UI provider ${key}: ${previous?.owner}, ${entry.owner}`)
      providers.set(key, entry)
    }
  }
  const result = new Set<Entry>()
  const visiting = new Set<string>()
  function visit(entry: Entry) {
    if (result.has(entry)) return
    const { owner, plugin } = entry
    if (visiting.has(owner)) throw new Error(`UI cycle: ${[...visiting, owner].join(' -> ')}`)
    visiting.add(owner)
    const required = [
      ...plugin.requires ?? [],
      ...plugin.panels?.map(panel => panel.target) ?? [],
      ...plugin.widgets?.map(widget => widget.target).filter(target => !builtins.has(target)) ?? [],
      ...entry.sources.flatMap(source => source.requires ?? []),
    ]
    for (const key of required) {
      const provider = providers.get(key)
      if (!provider) throw new Error(`plugins/${owner}/web/plugin.ts needs ${key}; available: ${[...providers.keys()].join(', ')}`)
      visit(provider)
    }
    visiting.delete(owner)
    result.add(entry)
  }
  for (const entry of entries.values()) visit(entry)
  return [...result]
}

function sortItems<T extends { id: string; order: number }>(items: T[]) {
  return items.sort((a, b) => a.order - b.order || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
}

function assemble(entries: Entry[]) {
  const widgets = new Map<string, WebWidget[]>()
  const pages = new Map<string, WebPage>()
  const menus: WebMenu[] = []
  const panels: ConversationPanel[] = []
  const previews: ArtifactPreviewRegistration[] = []
  const conversationWidgets: Record<ConversationWidgetPlacement, ConversationWidget[]> = { toolbar: [] }
  let session: WebSession | undefined
  let reference: ReferenceFeature | undefined
  let artifacts: ArtifactFeature | undefined
  let desktop: DesktopFeature | undefined
  const owners = new Map<string, string>()

  for (const { owner, plugin } of entries) {
    const claim = (key: string) => {
      if (owners.has(key)) throw new Error(`Duplicate ${key}: ${owners.get(key)}, ${owner}`)
      owners.set(key, owner)
    }
    for (const widget of plugin.widgets ?? []) {
      if (!widget.id.startsWith(owner + '.')) {
        throw new Error(`Invalid widget ${owner}: ${widget.id}`)
      }
      claim('widget ' + widget.id)
      const items = widgets.get(widget.target) ?? []
      items.push(widget)
      widgets.set(widget.target, items)
    }
    for (const page of plugin.pages ?? []) {
      claim('path ' + pageKey(owner, page))
      claim('name ' + page.name)
      claim('page ' + page.id)
      if (page.home) {
        claim('home page')
        if (page.path.includes(':') || page.layout) throw new Error(`Invalid home page ${page.id}`)
      }
      pages.set(page.id, page)
    }
    const ownsLogin = plugin.pages?.some(page => page.layout === 'login')
    if (ownsLogin && !plugin.session) throw new Error(`Missing Web session provider: ${owner}`)
    if (plugin.session) {
      if (!ownsLogin) throw new Error(`Invalid Web session provider: ${owner}`)
      session = plugin.session
    }
    for (const menu of plugin.menus ?? []) {
      claim('menu ' + menu.id)
      menus.push(menu)
    }
    for (const panel of plugin.panels ?? []) {
      claim('panel ' + panel.id)
      panels.push(panel)
    }
  }
  const navigation = sortItems(menus).map(menu => {
    const page = pages.get(menu.page)
    if (!page || page.path.includes(':')) throw new Error(`plugins/${owners.get('menu ' + menu.id)}/web/plugin.ts: menu ${menu.id} needs a static page ${menu.page}`)
    return { ...menu, to: page.path }
  })
  const registry: FeatureRegistry = {
    registerDesktop(feature) {
      if (desktop) throw new Error('Duplicate desktop plugin')
      desktop = feature
    },
    registerReference(feature) {
      if (reference) throw new Error('Duplicate reference plugin')
      reference = feature
    },
    registerArtifacts(feature) {
      if (artifacts) throw new Error('Duplicate artifact plugin')
      artifacts = feature
    },
    registerArtifactPreview(preview) {
      if (!artifacts) throw new Error('Artifact previews require artifact.preview')
      if (!preview.id || !Number.isFinite(preview.priority ?? 0) ||
          !(preview.extensions?.length || preview.mimeTypes?.length || preview.match)) {
        throw new Error(`Invalid artifact preview ${preview.id}`)
      }
      if (previews.some(other => other.id === preview.id)) throw new Error(`Duplicate artifact preview ${preview.id}`)
      previews.push(preview)
    },
    registerConversationWidget(placement, widget) {
      if (conversationWidgets[placement].some(other => other.id === widget.id)) throw new Error(`Duplicate ${placement} widget ${widget.id}`)
      conversationWidgets[placement].push(widget)
    },
  }
  for (const { plugin, sources } of entries) {
    const before = previews.length
    plugin.register?.(registry, ...sources)
    if (previews.length !== before && !plugin.requires?.includes('artifact.preview')) {
      throw new Error('Artifact previews must declare artifact.preview in requires')
    }
  }
  previews.sort((a, b) => (b.priority ?? 0) - (a.priority ?? 0) || (a.id < b.id ? -1 : 1))
  for (const items of widgets.values()) Object.freeze(sortItems(items))
  return Object.freeze({
    session,
    widgets: (target: string): readonly WebWidget[] => widgets.get(target) ?? [],
    home: [...pages.values()].find(page => page.home)?.path,
    pages: Object.freeze([...pages.values()]),
    menus: Object.freeze(navigation),
    panels: Object.freeze(sortItems(panels)), reference, artifacts, desktop,
    artifactPreviews: Object.freeze(previews),
    toolbarWidgets: Object.freeze(sortItems(conversationWidgets.toolbar)),
    plugins: Object.freeze(entries.map(({ owner, plugin }) => ({ owner, plugin }))),
  })
}

export function createFeatureRegistry() {
  const entries = new Map<string, Entry>()
  return {
    add(owner: string, plugin: WebPlugin, ...sources: ReferenceSource[]) {
      if (entries.has(owner)) throw new Error(`Duplicate Web plugin ${owner}`)
      entries.set(owner, { owner, plugin, sources })
    },
    features: () => assemble(ordered(entries)),
  }
}
