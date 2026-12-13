import { describe, expect, it } from 'vitest'
import type { WFEdge, WFNode } from '@/lib/shared/types'
import { workflowGraphError } from './graphValidation'

const t = (key: string, p?: Record<string, unknown>) => (p ? `${key}:${JSON.stringify(p)}` : key)

function graph(agentConfig: Record<string, unknown>) {
  const nodes: WFNode[] = [
    { id: 'in', type: 'input', label: '输入', config: {} },
    { id: 'a', type: 'agent', label: '实现', config: agentConfig },
    { id: 'out', type: 'output', label: '输出', config: {} },
  ]
  const edges: WFEdge[] = [
    { id: 'e1', source: 'in', target: 'a' },
    { id: 'e2', source: 'a', target: 'out' },
  ]
  return { nodes, edges }
}

describe('workflowGraphError', () => {
  it.each(['set_var', 'branch', 'human_gate'] as const)('marks %s for repair', (type) => {
    const legacy = graph({})
    legacy.nodes[1]!.type = type
    expect(workflowGraphError(legacy, { t })).toContain('unsupportedElements')
  })

  it.each([{ when: 'x' }, { kind: 'failure' as const }])('marks old edges for repair', (patch) => {
    const legacy = graph({})
    Object.assign(legacy.edges[0]!, patch)
    expect(workflowGraphError(legacy, { t })).toContain('unsupportedElements')
  })

  it('rejects an Agent node without agent_profile even before Agents are loaded', () => {
    expect(workflowGraphError(graph({ agent_profile: '  ', prompt: 'x' }), { t })).toContain('agentMissingProfile')
    expect(workflowGraphError(graph({ prompt: 'x' }), { t, agents: {} })).toContain('agentMissingProfile')
  })

  it('accepts a profiled Agent when Agent checks are skipped', () => {
    expect(workflowGraphError(graph({ agent_profile: '实现', prompt: 'x' }), { t })).toBe('')
  })

  it('reports an unknown profile when Agents are loaded', () => {
    expect(workflowGraphError(graph({ agent_profile: '实现' }), { t, agents: {} })).toContain('agentNotFound')
  })
})

describe('workflow routing', () => {
  it.each([
    [0, '', 'rollback'],
    [1, 'pass', 'rollback'],
    [1, 'fail', 'success'],
    [1, 'obsolete', 'success'],
  ] as const)('rejects an incompatible connection %i %s %s', (index, sourceHandle, kind) => {
    const g = graph({ agent_profile: 'agent' })
    Object.assign(g.edges[index]!, { sourceHandle, kind })
    expect(workflowGraphError(g, { t })).toContain('edgeMismatch')
  })

  it('requires a reachable success route and preserves an implicit fail rollback', () => {
    const g = graph({ agent_profile: 'agent' })
    g.edges[1]!.sourceHandle = 'fail'
    expect(workflowGraphError(g, { t })).toContain('successMissing')
    g.edges.push({ id: 'pass', source: 'a', sourceHandle: 'pass', target: 'out' })
    expect(workflowGraphError(g, { t })).toBe('')
  })
})
