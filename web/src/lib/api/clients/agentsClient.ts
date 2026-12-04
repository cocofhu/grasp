import { BASE, req } from '../httpCore'
import { invalidateModelCatalog } from '../modelCatalogEvents'
import type {
  Agent,
  AgentTemplate,
  CliModelsResponse,
  MCPPreset,
  WorkspaceAgentsImportResult,
  TeamBootstrapRequest,
  TeamBootstrapSession,
} from '../apiTypes'

function filenameFromContentDisposition(header: string | null, fallback: string): string {
  if (!header) return fallback
  const star = /filename\*=(?:UTF-8''|utf-8'')([^;]+)/i.exec(header)
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1])
    } catch {
      /* ignore */
    }
  }
  const quoted = /filename="([^"]+)"/i.exec(header)
  if (quoted?.[1]) return quoted[1]
  const plain = /filename=([^;]+)/i.exec(header)
  if (plain?.[1]) return plain[1].trim()
  return fallback
}

export const agentsClient = {
  // agents (reusable, user-defined Agent identities referenced by agent_profile:
  // skill/rules + MCP servers + environment variables)
  listAgents: () => req<Agent[]>('/agents'),
  listMcpPresets: () => req<{ presets: MCPPreset[] }>('/mcp-presets'),
  getAgent: (name: string) => req<Agent>(`/agents/${encodeURIComponent(name)}`),
  bootstrapOnboarding: (
    body: {
      modelConfigurationId: string
      language?: string
      region?: string
      /** Registers this repository with its credential and commit author, bound to the default workflow. */
      repoUrl?: string
      repoBranch?: string
      repoCredentialId?: string
      commitName?: string
      commitEmail?: string
      agents?: { templateId: string; name?: string; modelConfigurationId?: string }[]
    },
  ) =>
    req<{
      agentIds: string[]
      workflowId: string
      published: boolean
    }>(`/workspace/bootstrap-onboarding`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  bootstrapAgentTeam: (body: TeamBootstrapRequest) =>
    req<TeamBootstrapSession>('/agent-teams/bootstrap', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  getAgentTeamBootstrap: (id: string) =>
    req<TeamBootstrapSession>(`/agent-teams/bootstrap/${encodeURIComponent(id)}`),
  retryAgentTeamBootstrap: (id: string) =>
    req<TeamBootstrapSession>(`/agent-teams/bootstrap/${encodeURIComponent(id)}/retry`, {
      method: 'POST',
    }),
  listAgentTeamTemplates: () =>
    req<{ items: AgentTemplate[] }>('/agent-teams/templates'),
  createAgent: (agent: Agent) =>
    req<Agent>('/agents', { method: 'POST', body: JSON.stringify(agent) }),
  saveAgent: (agent: Agent, opts?: { reason?: string }) =>
    req<{ status: string; language?: Agent['language'] }>(`/agents/${encodeURIComponent(agent.name)}`, {
      method: 'PUT',
      body: JSON.stringify({ ...agent, reason: opts?.reason }),
    }),
  renameAgent: (name: string, newName: string) =>
    req<Agent & { updatedWorkflowCount?: number }>(`/agents/${encodeURIComponent(name)}/rename`, {
      method: 'POST',
      body: JSON.stringify({ name: newName }),
    }),
  deleteAgent: (name: string) =>
    req<{ status: string }>(`/agents/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  listAgentWorkspaceRevisions: (name: string) =>
    req<{ revisions: import('../apiTypes').WorkspaceRevision[] }>(
      `/agents/${encodeURIComponent(name)}/workspace/revisions`,
    ),
  getAgentWorkspaceRevisionDiff: (name: string, sha: string) =>
    req<{ sha: string; diff: string }>(
      `/agents/${encodeURIComponent(name)}/workspace/revisions/${encodeURIComponent(sha)}/diff`,
    ),
  restoreAgentWorkspaceRevision: (name: string, sha: string, reason?: string) =>
    req<{ status: string; sha: string; agent: Agent }>(
      `/agents/${encodeURIComponent(name)}/workspace/revisions/${encodeURIComponent(sha)}/restore`,
      { method: 'POST', body: JSON.stringify({ reason: reason || '' }) },
    ),

  exportAgent: async (name: string): Promise<Blob> => {
    const res = await fetch(`${BASE}/agents/${encodeURIComponent(name)}/export`, {
      credentials: 'include',
    })
    if (!res.ok) {
      let msg = `${res.status} export failed`
      try {
        const body = await res.json()
        if (body?.error) msg = body.error
      } catch {
        // non-JSON
      }
      throw new Error(msg)
    }
    return res.blob()
  },
  exportWorkspaceAgents: async (): Promise<{ blob: Blob; filename: string }> => {
    const res = await fetch(`${BASE}/workspace/agents/export`, {
      credentials: 'include',
    })
    if (!res.ok) {
      let msg = `${res.status} export failed`
      try {
        const body = await res.json()
        if (body?.error) msg = body.error
      } catch {
        // non-JSON
      }
      throw new Error(msg)
    }
    const blob = await res.blob()
    const filename = filenameFromContentDisposition(
      res.headers.get('Content-Disposition'),
      'workspace-agents.zip',
    )
    return { blob, filename }
  },
  importWorkspaceAgents: async (
    zipFile: File,
    opts: { mode: 'rename' | 'overwrite' },
  ): Promise<WorkspaceAgentsImportResult> => {
    const fd = new FormData()
    fd.append('file', zipFile)
    fd.append('mode', opts.mode)
    const res = await fetch(`${BASE}/workspace/agents/import`, {
      method: 'POST',
      credentials: 'include',
      body: fd,
    })
    if (!res.ok) {
      let msg = `${res.status} import failed`
      try {
        const body = await res.json()
        if (body?.error) msg = body.error
      } catch {
        // non-JSON
      }
      throw new Error(msg)
    }
    const result = (await res.json()) as WorkspaceAgentsImportResult
    invalidateModelCatalog()
    return result
  },
  /** Shipped model shortlist for a coding CLI backend; empty for OpenCode and unknown ids. */
  cliModels: (backend: string, site = '') =>
    req<CliModelsResponse>(`/acp-backends/${encodeURIComponent(backend)}/models${site ? `?site=${encodeURIComponent(site)}` : ''}`),
  importAgent: async (
    zipFile: File,
    opts: { targetName: string; mode: 'create' | 'overwrite' },
  ): Promise<Agent> => {
    const fd = new FormData()
    fd.append('file', zipFile)
    fd.append('targetName', opts.targetName)
    fd.append('mode', opts.mode)
    const res = await fetch(`${BASE}/agents/import`, {
      method: 'POST',
      credentials: 'include',
      body: fd,
    })
    if (!res.ok) {
      let msg = `${res.status} import failed`
      try {
        const body = await res.json()
        if (body?.error) msg = body.error
      } catch {
        // non-JSON
      }
      throw new Error(msg)
    }
    const result = (await res.json()) as Agent
    invalidateModelCatalog()
    return result
  },
}
