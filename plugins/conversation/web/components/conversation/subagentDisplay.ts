import type { SessionAvatar } from '@/plugins/api/transport/apiTypes'
import type { Subagent } from '../../lib/conversation/subagents'
import { shapes, colors } from '../../lib/conversation/sessionAvatar'

// Stable across list reordering and replay. No avatar mutation or new session.
export function subagentAvatar(agent: Subagent): SessionAvatar {
  let index = 0
  for (const char of agent.id || agent.key) index = (index * 31 + char.charCodeAt(0)) >>> 0
  return { shape: shapes[index % shapes.length]!, color: colors[index % colors.length]! }
}

export const agentStatuses = ['running', 'completed', 'failed', 'cancelled', 'unknown'] as const satisfies readonly Subagent['status'][]

// Label the whole loaded conversation before filtering by turn or status.
// Newest-first input lets an appended task take the next number.
export function displaySubagents(agents: Subagent[], unnamed: string): Subagent[] {
  const counts = new Map<string, number>()
  const seen = new Map<string, number>()
  for (const agent of agents) {
    const name = agent.name.trim() || unnamed
    counts.set(name, (counts.get(name) ?? 0) + 1)
  }
  return agents.map(agent => {
    const name = agent.name.trim() || unnamed
    const count = counts.get(name)!
    if (count === 1 && name === agent.name) return agent
    const n = seen.get(name) ?? count
    seen.set(name, n - 1)
    return { ...agent, name: name + ' · ' + n }
  })
}
