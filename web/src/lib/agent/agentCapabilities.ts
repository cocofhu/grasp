import type { AgentCapabilities } from '@/lib/api/apiTypes'

export const TOOL_GROUPS = [
  { key: 'collaboration', tools: ['workspace_create', 'agent_handoff', 'set_preview', 'set_artifact_preview'] },
  { key: 'conversation', tools: ['ask_question', 'ask_form', 'get_history', 'read_reference'] },
  { key: 'artifacts', tools: ['list_artifacts', 'read_artifact', 'write_artifact', 'send_artifact'] },
  { key: 'files', tools: ['upload_file_artifact', 'upload_image_artifact', 'send_file'] },
] as const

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
