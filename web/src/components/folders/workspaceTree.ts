import type { Folder, Space } from '@/lib/api/clients/foldersClient'

// Traverse the stored hierarchy without changing it. In the sidebar a hidden
// parent is transparent, while a removal preview must include hidden children.
function walk(folder: Folder, parent: Space, sidebar: boolean) {
  const children = new Map<string, Space[]>()
  for (const item of folder.spaces) {
    if (!item.parentId) continue
    const entries = children.get(item.parentId) ?? []
    entries.push(item)
    children.set(item.parentId, entries)
  }
  const result: Space[] = []
  const seen = new Set([parent.id])
  const queue = [parent]
  for (const node of queue) {
    for (const item of children.get(node.id) ?? []) {
      if (seen.has(item.id)) continue
      seen.add(item.id)
      if (!sidebar || !item.hidden) result.push(item)
      if (!sidebar || item.hidden) queue.push(item)
    }
  }
  return result
}

export const visibleChildren = (folder: Folder, parent: Space) => walk(folder, parent, true)
export const descendants = (folder: Folder, parent: Space) => walk(folder, parent, false)
