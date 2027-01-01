import { responseError } from '@/plugins/api/transport/apiErrors'
import { BASE, req } from '@/plugins/api/transport/httpCore'
import { acceptLanguage } from '@/plugins/api/shared/i18n'
import { invalidateModelCatalog } from '@/plugins/api/transport/modelCatalogEvents'
import type { OnboardingBootstrapBody, OnboardingBootstrapResult } from '../contracts/onboardingWizard'
import type {
  Agent,
  CliModelsResponse,
  MCPPreset,
  InstallationAgentsImportResult,
} from '@/plugins/api/transport/apiTypes'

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
  // AGENTS.md and skills + MCP servers + environment variables)
  listAgents: () => req<Agent[]>('/agents'),
  listMcpPresets: () => req<{ presets: MCPPreset[] }>('/mcp-presets'),
  getAgent: (name: string) => req<Agent>(`/agents/${encodeURIComponent(name)}`),
  bootstrapOnboarding: (body: OnboardingBootstrapBody) =>
    req<OnboardingBootstrapResult>(`/installation/bootstrap-onboarding`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  createAgent: (agent: Agent) =>
    req<Agent>('/agents', { method: 'POST', body: JSON.stringify(agent) }),
  saveAgent: (agent: Agent, opts?: { reason?: string }) =>
    req<{ status: string; revision?: string }>(`/agents/${encodeURIComponent(agent.name)}`, {
      method: 'PUT',
      body: JSON.stringify({ ...agent, reason: opts?.reason }),
    }),
  renameAgent: (name: string, newName: string) =>
    req<Agent>(`/agents/${encodeURIComponent(name)}/rename`, {
      method: 'POST',
      body: JSON.stringify({ name: newName }),
    }),
  deleteAgent: (name: string) =>
    req<{ status: string }>(`/agents/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  listAgentWorkspaceRevisions: (name: string) =>
    req<{ revisions: import('@/plugins/api/transport/apiTypes').WorkspaceRevision[] }>(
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
      headers: acceptLanguage(),
    })
    if (!res.ok) {
      throw await responseError(res, `${res.status} export failed`)
    }
    return res.blob()
  },
  exportInstallationAgents: async (): Promise<{ blob: Blob; filename: string }> => {
    const res = await fetch(`${BASE}/installation/agents/export`, {
      credentials: 'include',
      headers: acceptLanguage(),
    })
    if (!res.ok) {
      throw await responseError(res, `${res.status} export failed`)
    }
    const blob = await res.blob()
    const filename = filenameFromContentDisposition(
      res.headers.get('Content-Disposition'),
      'installation-agents.zip',
    )
    return { blob, filename }
  },
  importInstallationAgents: async (
    zipFile: File,
    opts: { mode: 'rename' | 'overwrite' },
  ): Promise<InstallationAgentsImportResult> => {
    const fd = new FormData()
    fd.append('file', zipFile)
    fd.append('mode', opts.mode)
    const res = await fetch(`${BASE}/installation/agents/import`, {
      method: 'POST',
      credentials: 'include',
      headers: acceptLanguage(),
      body: fd,
    })
    if (!res.ok) {
      throw await responseError(res, `${res.status} import failed`)
    }
    const result = (await res.json()) as InstallationAgentsImportResult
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
      headers: acceptLanguage(),
      body: fd,
    })
    if (!res.ok) {
      throw await responseError(res, `${res.status} import failed`)
    }
    const result = (await res.json()) as Agent
    invalidateModelCatalog()
    return result
  },
}
