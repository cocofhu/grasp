import type { Component } from 'vue'
import type { AuthMeResponse } from './transport/apiTypes'
import type { ReferenceSource } from './reference'
import type { FeatureRegistry } from './registry'

/** Declarations are evaluated without a DOM. Load the view only on navigation. */
export interface WebPage {
  id: string
  name: string
  path: string
  titleKey: string
  home?: boolean
  layout?: 'settings' | 'login' | 'embed' | 'full'
  load: () => Promise<{ default: Component }>
}

export interface WebMenu {
  id: string
  page: string
  target: 'sidebar' | 'settings'
  labelKey: string
  icon: string
  order: number
  badge?: () => number
  groupKey?: string
  exact?: boolean
}

export interface ConversationPanelProps {
  sessionId: string
  /** Aborted when the panel closes or its session changes. */
  signal: AbortSignal
  /** Authenticated API request cancelled with this panel. */
  request<T>(path: string, init?: Omit<RequestInit, 'signal'>): Promise<T>
}

export interface ConversationPanel {
  id: string
  target: 'conversation.panel'
  titleKey?: string
  icon?: string
  order: number
  component: Component
}

export interface WebScope {
  signal: AbortSignal
  onDispose(cleanup: () => void | Promise<void>): void
}

/** A widget is mounted by its target and shares that target's Vue lifecycle. */
export const shellTargets = ['shell.overlay', 'shell.sidebar', 'shell.status', 'shell.leading', 'shell.trailing'] as const

export interface WebWidget {
  id: string
  target: `${string}.${string}`
  order: number
  component: Component
}

/** Only the owner of the login page can supply the shell's signed-in session. */
export interface WebSession {
  me(): Promise<AuthMeResponse>
  logout(): Promise<unknown>
  readonly productName: string
}

export interface WebPlugin {
  session?: WebSession
  widgets?: readonly WebWidget[]
  onSignOut?(): void | Promise<void>
  pages?: readonly WebPage[]
  menus?: readonly WebMenu[]
  panels?: readonly ConversationPanel[]
  provides?: readonly string[]
  requires?: readonly string[]
  register?(registry: FeatureRegistry, ...sources: ReferenceSource[]): void
  activate?(scope: WebScope): void | Promise<void>
}

export function defineWebPlugin(plugin: WebPlugin): WebPlugin {
  return plugin
}

// Public documents are explicitly approved at the HTTP boundary. A feature
// cannot opt a normal page out of authentication by adding arbitrary metadata.
const embeds = new Map([
  ['chat', 'conversation'], ['image', 'conversation'], ['demo', 'conversation'], ['artifacts', 'artifact'],
])

export function pageKey(owner: string, page: WebPage) {
  const { path, layout } = page
  const diagnostic = `plugins/${owner}/web/plugin.ts: invalid page ${page.id} (${path})`
  if (!page.name || !page.titleKey || !page.id.startsWith(owner + '.') ||
    !/^\/(?:[a-zA-Z0-9_-]+|:[a-zA-Z][a-zA-Z0-9_]*)(?:\/(?:[a-zA-Z0-9_-]+|:[a-zA-Z][a-zA-Z0-9_]*))*$/.test(path)) {
    throw new Error(diagnostic)
  }
  const first = path.split('/')[1]!.toLowerCase()
  if (first.startsWith(':') || /^(api|mcp|assets|fonts|embed-api|preview|_internal|sandbox|sandbox-.+)$/.test(first)) {
    throw new Error(diagnostic)
  }
  if (layout === 'login' || first === 'login' || page.name === 'login') {
    if (owner !== 'identity' || path !== '/login' || layout !== 'login' || page.name !== 'login') throw new Error(diagnostic)
  }
  if (layout === 'embed' || first === 'embed') {
    const kind = /^\/embed\/sessions\/:sessionId\/([a-z]+)$/.exec(path)?.[1]
    if (layout !== 'embed' || !kind || embeds.get(kind) !== owner) throw new Error(diagnostic)
  }
  return path.toLowerCase().replace(/:[^/]+/g, ':')
}

/** A scope belongs to one Vue application, never to a module singleton. */
export async function startWebPlugins(plugins: readonly { owner: string; plugin: WebPlugin }[]) {
  const controller = new AbortController()
  const cleanup: Array<() => void | Promise<void>> = []
  const scope: WebScope = {
    signal: controller.signal,
    onDispose(fn) {
      if (controller.signal.aborted) throw new Error('Web scope is already closed')
      cleanup.push(fn)
    },
  }
  const dispose = async () => {
    if (controller.signal.aborted) return
    controller.abort()
    const errors = []
    for (const fn of cleanup.reverse()) {
      try { await fn() } catch (e) { errors.push(e) }
    }
    if (errors.length) throw errors[0]
  }
  try {
    for (const { owner, plugin } of plugins) {
      try {
        await plugin.activate?.(scope)
      } catch (cause) {
        throw new Error(`plugins/${owner}/web/plugin.ts failed to activate`, { cause })
      }
    }
    return dispose
  } catch (error) {
    await dispose().catch(console.error)
    throw error
  }
}
