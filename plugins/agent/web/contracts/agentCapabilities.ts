import type { AgentCapabilities } from '@/plugins/api/transport/apiTypes'

import { TOOL_GROUPS } from '@/plugins/api/product'

export { TOOL_GROUPS }
export type GrantableTool = (typeof TOOL_GROUPS)[number]['tools'][number]
export const GRANTABLE_TOOLS = TOOL_GROUPS.flatMap<GrantableTool>(group => group.tools)

type CapabilityIssue = { code: 'tool'; value: string }

export function capabilityIssueKey(issue: CapabilityIssue) {
  return `agentCapabilities.errors.${issue.code}`
}

export function validateCapabilities(caps: AgentCapabilities | null | undefined): CapabilityIssue | null {
  for (const value of caps?.tools || []) {
    if (!GRANTABLE_TOOLS.includes(value as GrantableTool)) return { code: 'tool', value }
  }
  return null
}

// Keep unknown grants visible to validation. Do not turn an empty set into defaults.
export function normalizeCapabilities(caps: AgentCapabilities): AgentCapabilities {
  const tools = [...new Set(caps.tools ?? [])].sort()
  return tools.length ? { tools } : {}
}
