import type { Conversation } from '@/plugins/api/transport/apiTypes'

type ChatGroup = { main: Conversation; sides: Conversation[] }

function earlier(a: Conversation, b: Conversation) {
  const delta = Date.parse(a.createdAt) - Date.parse(b.createdAt)
  return delta ? delta < 0 : a.id < b.id
}

/**
 * A task can span several checkouts. Only a source in the same checkout
 * denotes a side chat. For legacy siblings without a source, retain the first
 * main chat even after it closes, moves down the list or gets renamed.
 */
export function workspaceChats(rows: readonly Conversation[]): ChatGroup[] {
  const spaces = new Map<string, Conversation[]>()
  for (const row of rows) {
    const key = row.projectId && row.spaceId
      ? JSON.stringify([row.projectId, row.spaceId, !!row.workspaceDeleted, !!row.shared])
      : row.id
    const group = spaces.get(key)
    if (group) group.push(row)
    else spaces.set(key, [row])
  }
  return Array.from(spaces.values(), group => {
    const ids = new Set(group.map(row => row.id))
    const candidates = group.filter(row => !row.sourceSessionId || !ids.has(row.sourceSessionId))
    const main = (candidates.length ? candidates : group).reduce((a, b) => earlier(a, b) ? a : b)
    return { main, sides: group.filter(row => row.id !== main.id) }
  })
}

function forChat(row: Conversation, rows: readonly Conversation[]) {
  const group = rows.filter(other => other.id !== row.id && row.spaceId && other.spaceId === row.spaceId && other.projectId === row.projectId)
  return workspaceChats([row, ...group])[0]
}

export function sideParent(row: Conversation, rows: readonly Conversation[]): Conversation | undefined {
  const { main } = forChat(row, rows)
  return main.id !== row.id ? main : undefined
}

export function sideChildren(row: Conversation, rows: readonly Conversation[]): Conversation[] {
  const { main, sides } = forChat(row, rows)
  return main.id === row.id ? sides : []
}
