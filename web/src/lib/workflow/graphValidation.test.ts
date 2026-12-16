import { describe, expect, it } from 'vitest'
import type { WFEdge, WFNode } from '@/lib/shared/types'
import { collectGraphIssues } from '@/components/canvas/composables/useGraphIssues'
import { draftIssue, workflowGraphError } from './graphValidation'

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
  it('rejects reachable success cycles in drafts, canvas issues and launch checks', () => {
    const g = graph({ agent_profile: 'agent', prompt: 'task' })
    g.nodes.push({ ...g.nodes[1]!, id: 'b' })
    g.edges[1]!.target = 'b'
    g.edges.push({ id: 'back', source: 'b', target: 'a' })
    const key = 'pages.workflowEditor.graphErrors.successCycle'
    expect(draftIssue(g)).toBe(key)
    expect(workflowGraphError(g, { t })).toContain(key)
    expect(collectGraphIssues(g, null, t).some((i) => i.message === key)).toBe(true)
    g.edges[2]!.sourceHandle = 'fail'
    g.edges[2]!.kind = 'success'
    expect(draftIssue(g)).toContain('edgeMismatch')
    expect(collectGraphIssues(g, null, t).some((i) => i.message === key)).toBe(false)
    g.edges[2]!.kind = 'rollback'
    g.edges.push({ id: 'end', source: 'b', target: 'out' })
    expect(workflowGraphError(g, { t })).toBe('')
    g.edges.push({ id: 'self', source: 'b', target: 'b' })
    g.edges[0]!.target = 'out'
    expect(draftIssue(g)).toBe('')
  })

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
    g.edges[1]!.target = 'a'
    expect(workflowGraphError(g, { t })).toContain('successMissing')
    g.edges.push({ id: 'pass', source: 'a', sourceHandle: 'pass', target: 'out' })
    expect(workflowGraphError(g, { t })).toBe('')
  })

  it('requires one rollback that leads back to the reviewer, including legacy edges', () => {
    const g = graph({ agent_profile: 'agent', prompt: 'task' })
    g.nodes.push({ ...g.nodes[1]!, id: 'review' }, { ...g.nodes[1]!, id: 'deliver' })
    g.edges[1]!.target = 'review'
    g.edges.push({ id: 'pass', source: 'review', sourceHandle: 'pass', target: 'deliver' },
      { id: 'done', source: 'deliver', target: 'out' })
    const back: WFEdge = { id: 'back', source: 'review', sourceHandle: 'fail', target: 'a' }
    g.edges.push(back)
    expect(workflowGraphError(g, { t })).toBe('')
    for (const target of ['out', 'deliver']) {
      back.target = target
      expect(workflowGraphError(g, { t })).toContain('rollbackTarget')
      expect(collectGraphIssues(g, null, t).some((i) => i.nodeId === 'review' && i.message.includes('rollbackTarget'))).toBe(true)
    }
    back.target = 'a'
    g.edges.push({ id: 'again', source: 'review', target: 'review', kind: 'rollback' })
    expect(workflowGraphError(g, { t })).toContain('duplicateFanOut')
    expect(collectGraphIssues(g, null, t).some((i) => i.message.includes('duplicateFanOut'))).toBe(true)
  })
})
