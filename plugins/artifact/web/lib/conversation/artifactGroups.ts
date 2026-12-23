import type { Artifact } from '@/plugins/api/shared/types'

export interface SessionSection {
  sessionId: string
  sessionTitle?: string
  items: Artifact[]
  latestAt: number
}

function sortByCreatedAtDesc(artifacts: Artifact[]): Artifact[] {
  return [...artifacts].sort((x, y) => new Date(y.createdAt).getTime() - new Date(x.createdAt).getTime())
}

/** Short session id for section titles: conversation-388ce786-9f3d-… → #conversation-388ce786. */
export function sessionIdShort(id: string): string {
  return '#' + id.replace(/^((?:[a-z]+-)?[0-9a-f]{8})-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i, '$1')
}

export function sessionSectionTitle(sessionTitle: string | undefined, sessionId: string): string {
  return sessionTitle?.trim() ? sessionTitle : sessionIdShort(sessionId)
}

export function groupBySession(artifacts: Artifact[]): SessionSection[] {
  const list = Array.isArray(artifacts) ? artifacts : []
  const map = new Map<string, SessionSection>()
  for (const a of list) {
    if (!map.has(a.sessionId)) {
      map.set(a.sessionId, { sessionId: a.sessionId, sessionTitle: a.sessionTitle, items: [], latestAt: 0 })
    }
    map.get(a.sessionId)!.items.push(a)
  }
  for (const sec of map.values()) {
    sec.items = sortByCreatedAtDesc(sec.items)
    sec.latestAt = Math.max(...sec.items.map((i) => new Date(i.createdAt).getTime()))
  }
  return [...map.values()].sort((a, b) => b.latestAt - a.latestAt)
}
