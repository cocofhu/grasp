import type { LocationQuery } from 'vue-router'
import type { ResourceListItem } from '@/components/ui/ResourceList.vue'
import type { Conversation } from '@/plugins/api/transport/apiTypes'

export type ArtifactTree = { sessions: Conversation[]; count: number }
export type ArtifactSelection = { kind: 'all' } | { kind: 'session'; sessionId: string }
type Labels = { session: string; all: string }
const title = (row: Conversation) => row.title || row.agentName || row.id
export function buildArtifactTreeNodes(tree: ArtifactTree | null, labels: Labels): ResourceListItem[] {
  if (!tree) return []
  return [
    { id: 'all', label: labels.all, count: tree.count, icon: 'artifact' },
    ...tree.sessions.map(row => ({ id: 'session:' + row.id, label: title(row), icon: 'robot' })),
  ]
}

export function selectionFromQuery(query: LocationQuery): ArtifactSelection {
  const id = Array.isArray(query.session) ? query.session[0] : query.session
  return id ? { kind: 'session', sessionId: id } : { kind: 'all' }
}
export function selectionToQuery(sel: ArtifactSelection): Record<string, string> {
  return sel.kind === 'session' ? { session: sel.sessionId } : {}
}
export function selectionTreeKey(sel: ArtifactSelection | null): string {
  return !sel ? '' : sel.kind === 'session' ? 'session:' + sel.sessionId : 'all'
}
export function selectionFromTreeKey(key: string): ArtifactSelection | null {
  if (key === 'all') return { kind: 'all' }
  return key.startsWith('session:') && key.slice(8) ? { kind: 'session', sessionId: key.slice(8) } : null
}
export function resolveArtifactSelection(tree: ArtifactTree | null, wanted: ArtifactSelection | null): ArtifactSelection | null {
  if (!tree?.count) return null
  if (wanted?.kind === 'session' && tree.sessions.some(row => row.id === wanted.sessionId)) return wanted
  return { kind: 'all' }
}
export function selectionScope(sel: ArtifactSelection) {
  return sel.kind === 'session' ? { sessionId: sel.sessionId } : {}
}
export function describeSelection(tree: ArtifactTree | null, sel: ArtifactSelection | null, labels: Labels) {
  if (!tree || !sel) return null
  const selected = sel.kind === 'session' && tree.sessions.find(row => row.id === sel.sessionId)
  return { rootLabel: labels.all, childLabel: selected ? title(selected) : '' }
}
