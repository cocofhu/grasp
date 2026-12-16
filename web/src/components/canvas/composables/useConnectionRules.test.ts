import { makeEdge } from './graphOps'
import { describe, expect, it } from 'vitest'
import type { WFEdge, WFNode } from '@/lib/shared/types'
import { checkAddNode, checkConnection, useConnectionRules } from './useConnectionRules'

function graph(edges: WFEdge[] = []) {
  return {
    nodes: [
      { id: 'in', type: 'input', label: 'In', config: {} },
      { id: 'a', type: 'agent', label: 'A', config: {} },
      { id: 'b', type: 'agent', label: 'B', config: {} },
      { id: 'out', type: 'output', label: 'Out', config: {} },
    ] as WFNode[],
    edges,
  }
}

const reason = (r: ReturnType<typeof checkConnection>) => (r.ok ? '' : r.reason)

describe('connection rules', () => {
  it('creates and replaces one rollback on the fail outlet, including old implicit edges', () => {
    const connection = { source: 'a', sourceHandle: 'fail', target: 'b' }
    const edge = makeEdge(graph(), connection)
    expect(edge).toMatchObject({ ...connection, kind: 'rollback', maxAttempts: 3 })
    for (const existing of [edge, { ...connection, id: edge.id }]) {
      expect(checkConnection(graph([existing]), { ...connection, target: 'out' })).toEqual({ ok: true, replaces: edge.id })
    }
  })

  it('accepts a plain connection', () => {
    expect(checkConnection(graph(), { source: 'in', target: 'a' })).toEqual({ ok: true })
  })

  it('rejects missing ends, self loops and unknown nodes', () => {
    expect(reason(checkConnection(graph(), { source: '', target: 'a' }))).toBe('canvas.rules.missingEnd')
    expect(reason(checkConnection(graph(), { source: 'a', target: 'a' }))).toBe('canvas.rules.selfLoop')
    expect(reason(checkConnection(graph(), { source: 'a', target: 'ghost' }))).toBe('canvas.rules.missingEnd')
  })

  it('rejects edges into input and out of output', () => {
    expect(reason(checkConnection(graph(), { source: 'a', target: 'in' }))).toBe('canvas.rules.inputNoIncoming')
    expect(reason(checkConnection(graph(), { source: 'out', target: 'a' }))).toBe('canvas.rules.outputNoOutgoing')
  })

  it('rejects duplicates and replaces the unguarded edge already on the outlet', () => {
    const g = graph([{ id: 'e1', source: 'a', target: 'b' }])
    expect(reason(checkConnection(g, { source: 'a', target: 'b', sourceHandle: null }))).toBe('canvas.rules.duplicate')
    expect(checkConnection(g, { source: 'a', target: 'out' })).toEqual({ ok: true, replaces: 'e1' })
    expect(checkConnection(g, { source: 'a', sourceHandle: 'fail', target: 'out' })).toEqual({ ok: true })
  })

  it('adds alongside guarded or rollback edges instead of replacing them', () => {
    expect(checkConnection(graph([{ id: 'e1', source: 'a', target: 'b', when: 'x > 1' }]), { source: 'a', target: 'out' })).toEqual({ ok: true })
    expect(checkConnection(graph([{ id: 'e1', source: 'a', target: 'b', kind: 'rollback' }]), { source: 'a', target: 'out' })).toEqual({ ok: true })
  })

  it('allows only one input node', () => {
    expect(reason(checkAddNode(graph(), 'input'))).toBe('canvas.rules.singleInput')
    expect(checkAddNode(graph(), 'agent').ok).toBe(true)
    const rules = useConnectionRules(() => ({ nodes: [], edges: [] }))
    expect(rules.canAdd('input').ok).toBe(true)
    expect(rules.check({ source: 'x', target: 'y' }).ok).toBe(false)
  })
})
