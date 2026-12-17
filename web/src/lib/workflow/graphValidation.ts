// Client-side workflow graph checks; mirrors models.Graph.Validate,
// nodereg.ValidateNodeTypes and the run-start capability snapshot.

import type { NodeType, WFEdge, WFNode } from '@/lib/shared/types'
import { capabilityIssueKey, validateCapabilities } from './agentCapabilities'
import { edgeKind, edgeKindsFor, type AgentCapsLookup } from './nodeOutlets'

const NODE_TYPES: NodeType[] = ['input', 'agent', 'output']

export function isKnownNodeType(type: unknown): type is NodeType {
  return NODE_TYPES.includes(type as NodeType)
}

type Translate = (key: string, params?: Record<string, unknown>) => string

type GraphValidationOptions = {
  t: Translate
  /** Loaded Agents by name; when omitted, Agent capability checks are skipped. */
  agents?: AgentCapsLookup
}

function agentEntry(agents: AgentCapsLookup, name: string) {
  return agents instanceof Map ? agents.get(name) : agents[name]
}

type Draft = { nodes: Pick<WFNode, 'id' | 'type'>[]; edges: WFEdge[] }

export function draftIssue(graph: Draft): string {
  if (graph.nodes.some((node) => !isKnownNodeType(node.type)) ||
      graph.edges.some((edge) => !!edge.when || (!!edge.kind && edge.kind !== 'success' && edge.kind !== 'rollback'))) {
    return 'pages.workflowEditor.graphErrors.unsupportedElements'
  }
  const types = new Map(graph.nodes.map((n) => [n.id, n.type]))
  if (graph.edges.some((e) => !edgeKindsFor(types.get(e.source), e.sourceHandle).includes(edgeKind(e)))) {
    return 'pages.workflowEditor.graphErrors.edgeMismatch'
  }
  return hasSuccessCycle(graph) ? 'pages.workflowEditor.graphErrors.successCycle' : ''
}

// Include nodes reached via rollback, but count only success edges when
// removing sources. An unfinished, disconnected draft has no runnable cycle.
function hasSuccessCycle(graph: Draft): boolean {
  const outgoing = new Map<string, WFEdge[]>()
  for (const e of graph.edges) {
    if (!outgoing.has(e.source)) outgoing.set(e.source, [])
    outgoing.get(e.source)!.push(e)
  }
  const reachable = new Set(graph.nodes.filter((n) => n.type === 'input').map((n) => n.id))
  const incoming = new Map<string, number>()
  for (const id of reachable) {
    for (const edge of outgoing.get(id) ?? []) {
      reachable.add(edge.target)
      if (edgeKind(edge) === 'success') incoming.set(edge.target, (incoming.get(edge.target) ?? 0) + 1)
    }
  }
  const ready = [...reachable].filter((id) => !incoming.has(id))
  for (const id of ready) {
    for (const edge of outgoing.get(id) ?? []) {
      if (edgeKind(edge) !== 'success') continue
      const count = incoming.get(edge.target)! - 1
      incoming.set(edge.target, count)
      if (count === 0) ready.push(edge.target)
    }
  }
  return ready.length !== reachable.size
}

export function missingSuccess(graph: Draft, input: string) {
  const reachable = new Set([input])
  for (const id of reachable) {
    const node = graph.nodes.find((n) => n.id === id)
    if (!node || node.type === 'output') continue
    const outgoing = graph.edges.filter((e) => e.source === id)
    if (!outgoing.some((e) => edgeKind(e) === 'success')) return id
    for (const e of outgoing) reachable.add(e.target)
  }
}

// A verdict has one effective success route and one optional rollback,
// including legacy edges without an explicit kind or handle.
export function transitionIssues(graph: Draft) {
  const types = new Map(graph.nodes.map((n) => [n.id, n.type]))
  const next = new Map<string, string>()
  const rollback = new Map<string, string>()
  const issues = new Map<string, 'duplicate' | 'rollback'>()
  for (const e of graph.edges) {
    if (e.when) continue
    const routes = edgeKind(e) === 'rollback' ? rollback : next
    if (routes.has(e.source)) issues.set(e.source, 'duplicate')
    routes.set(e.source, e.target)
  }
  for (const [source, target] of rollback) {
    if (issues.has(source)) continue
    let id: string | undefined = target
    for (let steps = 0; id && id !== source && types.get(id) === 'agent' && steps < types.size; steps++) {
      id = next.get(id)
    }
    if (types.get(source) !== 'agent' || id !== source) issues.set(source, 'rollback')
  }
  return issues
}

/** First problem in the graph as a user-facing message, or '' when valid. */
export function workflowGraphError(
  graph: { nodes: Pick<WFNode, 'id' | 'type' | 'label' | 'config'>[]; edges: WFEdge[] },
  { t, agents }: GraphValidationOptions,
): string {
  const { nodes, edges } = graph
  const issue = draftIssue(graph)
  if (issue) return t(issue)
  const inputs = nodes.filter((n) => n.type === 'input')
  const outputs = nodes.filter((n) => n.type === 'output')
  if (!inputs.length) return t('pages.workflowEditor.graphErrors.missingInput')
  if (inputs.length > 1) return t('pages.workflowEditor.graphErrors.tooManyInputs')
  if (!outputs.length) return t('pages.workflowEditor.graphErrors.missingOutput')
  const incoming = new Set(edges.map((e) => e.target))
  const outgoing = new Set(edges.map((e) => e.source))
  if (incoming.has(inputs[0].id)) return t('pages.workflowEditor.graphErrors.inputHasIncoming')
  if (outputs.some((o) => outgoing.has(o.id))) return t('pages.workflowEditor.graphErrors.outputHasOutgoing')

  for (const n of nodes) {
    if (n.type === 'agent' && !String(n.config?.agent_profile ?? '').trim()) {
      return t('pages.workflowEditor.graphErrors.agentMissingProfile', { label: n.label || n.id })
    }
  }

  const orphan = missingSuccess(graph, inputs[0].id)
  if (orphan) return t('pages.workflowEditor.graphErrors.successMissing', { label: nodes.find((n) => n.id === orphan)?.label || orphan })

  for (const [id, problem] of transitionIssues(graph)) {
    const label = nodes.find((n) => n.id === id)?.label || id
    return problem === 'duplicate'
      ? t('pages.workflowEditor.graphErrors.duplicateFanOut', { label })
      : t('pages.workflowEditor.graphErrors.rollbackTarget', { label })
  }

  if (agents) {
    for (const n of nodes) {
      if (n.type !== 'agent') continue
      const profile = String(n.config?.agent_profile ?? '').trim()
      const agent = agentEntry(agents, profile)
      if (!agent) return t('pages.workflowEditor.graphErrors.agentNotFound', { label: n.label || n.id, name: profile })
      const issue = validateCapabilities(agent.capabilities)
      if (issue?.code === 'missing') return t('pages.workflowEditor.graphErrors.agentNoCapabilities', { name: profile })
      if (issue) {
        return t('pages.workflowEditor.graphErrors.agentInvalidCapabilities', {
          name: profile,
          reason: t(capabilityIssueKey(issue), { value: issue.value ?? '' }),
        })
      }
    }
  }
  return ''
}
