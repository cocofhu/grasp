import { shallowReactive } from 'vue'

/**
 * What a mounted artifact stage lets the chat beside it do: tool rows offer
 * "查看" for an artifact the call wrote and "打开预览" for set_preview. The
 * chat and the stage are siblings under varying layouts, so stages register
 * here by session id instead of through provide/inject.
 */
export interface StageLinks {
  hasArtifact(name: string): boolean
  openArtifact(name: string): void
  canOpenPreview(): boolean
  openPreview(): void
  /** Opens url in a new tab of the sandbox browser; false when there is none. */
  openUrl?(url: string): boolean
}

const LOOPBACK_HOSTS = new Set(['localhost', '127.0.0.1', '0.0.0.0', '[::1]'])

/** True for an http(s) URL on loopback, which only resolves inside the sandbox. */
export function isLoopbackUrl(href: string): boolean {
  try {
    const u = new URL(href)
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return false
    const host = u.hostname.toLowerCase()
    return LOOPBACK_HOSTS.has(host) || host.endsWith('.localhost') || /^127(\.\d{1,3}){3}$/.test(host)
  } catch {
    return false
  }
}

const stages = shallowReactive(new Map<symbol, { sessionId: string; links: StageLinks }>())

/** Registers a stage for sessionId; returns the unregister function. */
export function registerStageLinks(sessionId: string, links: StageLinks): () => void {
  const key = Symbol(sessionId)
  stages.set(key, { sessionId, links })
  return () => {
    stages.delete(key)
  }
}

/** A tool can open only its own session's most recently mounted stage. */
export function stageLinksFor(sessionId: string): StageLinks | null {
  let found: StageLinks | null = null
  for (const stage of stages.values()) {
    if (stage.sessionId === sessionId) found = stage.links
  }
  return found
}
