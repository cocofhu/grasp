import { describe, expect, it } from 'vitest'
import {
  buildArtifactTreeNodes, describeSelection, resolveArtifactSelection, selectionFromQuery, selectionFromTreeKey,
  selectionScope, selectionToQuery, selectionTreeKey, type ArtifactTree,
} from './artifactTree'

const tree = { count: 2, sessions: [{ id: 's1', title: 'Design' }, { id: 's2', agentName: 'Review' }] } as unknown as ArtifactTree
const labels = { session: 'Chat', all: 'Artifacts' }

describe('artifact sources', () => {
  it('shows the inventory and session names with stable IDs', () => {
    expect(buildArtifactTreeNodes(null, labels)).toEqual([])
    expect(buildArtifactTreeNodes(tree, labels)).toMatchObject([
      { id: 'all', count: 2, label: 'Artifacts' },
      { id: 'session:s1', label: 'Design' },
      { id: 'session:s2', label: 'Review' },
    ])
  })

  it('supports deep links and source switches, dropping stale IDs', () => {
    const session = selectionFromQuery({ session: ['s1', 's2'] })
    expect(resolveArtifactSelection(tree, session)).toEqual(session)
    expect(selectionScope(session)).toEqual({ sessionId: 's1' })
    expect(selectionToQuery(session)).toEqual({ session: 's1' })
    expect(describeSelection(tree, session, labels)).toEqual({ rootLabel: 'Artifacts', childLabel: 'Design' })
    expect(selectionFromTreeKey(selectionTreeKey(session))).toEqual(session)
    expect(selectionFromTreeKey('session:')).toBeNull()
    const all = selectionFromQuery({})
    expect(selectionFromTreeKey(selectionTreeKey(all))).toEqual(all)
    expect(selectionScope(all)).toEqual({})
    expect(selectionToQuery(all)).toEqual({})
    expect(resolveArtifactSelection(tree, selectionFromQuery({session:'unknown'}))).toEqual(all)
    expect(resolveArtifactSelection({ ...tree, count: 0 }, session)).toBeNull()
  })
})
