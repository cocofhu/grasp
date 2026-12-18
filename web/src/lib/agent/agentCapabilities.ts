import type { AgentCapabilities } from '@/lib/api/apiTypes'

export const GRANTABLE_TOOLS = [
  'ask_question',
  'ask_form',
  'set_artifact_preview',
  'set_preview',
  'workspace_create',
  'agent_handoff',
  'read_artifact',
  'write_artifact',
  'list_artifacts',
  'upload_image_artifact',
  'get_history',
  'read_reference',
  'send_file',
  'upload_file_artifact',
  'send_artifact',
] as const

export type GrantableTool = (typeof GRANTABLE_TOOLS)[number]

type CapabilityIssue = { code: 'tool'; value: string }

export function capabilityIssueKey(issue: CapabilityIssue) {
  return `nodes.capabilities.errors.${issue.code}`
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
