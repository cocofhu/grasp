import type { Agent } from '../api/apiTypes'
import type { AgentLanguage, WorkflowGraph } from '../shared/types'

/** An unset Agent language is Chinese, as on the server. */
export function agentLanguage(agent: Pick<Agent, 'language'>): AgentLanguage {
  return agent.language || 'zh-CN'
}

/**
 * Names of the Agents a workflow language overrides: their own workspace files
 * stay in another language. Empty when the workflow follows each Agent.
 */
export function languageOverriddenAgents(graph: Pick<WorkflowGraph, 'nodes' | 'language'>, agents: Agent[]): string[] {
  if (!graph.language) return []
  const byName = new Map(agents.map((agent) => [agent.name, agent]))
  const names = new Set<string>()
  for (const node of graph.nodes) {
    if (node.type !== 'agent') continue
    const agent = byName.get(String(node.config?.agent_profile ?? '').trim())
    if (agent && agentLanguage(agent) !== graph.language) names.add(agent.name)
  }
  return [...names].sort()
}
