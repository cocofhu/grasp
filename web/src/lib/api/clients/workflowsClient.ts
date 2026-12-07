import type { RepoChoice } from '../apiTypes'
import type { components } from '../generated/openapi'
import type { Workflow, WorkflowVersion, WorkflowGraph } from '../../shared/types'
import { req } from '../httpCore'

export const workflowsClient = {
  listWorkflows: (params?: { signal?: AbortSignal }) => {
    return req<Workflow[]>('/workflows', params?.signal ? { signal: params.signal } : undefined)
  },
  getWorkflow: (id: string, opts?: { signal?: AbortSignal }) =>
    req<Workflow>(`/workflows/${id}`, opts?.signal ? { signal: opts.signal } : undefined),
  saveWorkflow: (wf: Partial<Workflow>) =>
    req<Workflow>(wf.id ? `/workflows/${wf.id}` : '/workflows', {
      method: wf.id ? 'PUT' : 'POST',
      body: JSON.stringify(wf),
    }),
  createWorkflowFromBaseline: (name: string, repos: RepoChoice[]) =>
    req<Workflow>('/workflows/from-baseline', {
      method: 'POST',
      body: JSON.stringify({ name, repos }),
    }),
  /** Home-visibility only: never sends nodes/edges (plan g1.2). */
  patchWorkflowHomeVisibility: (id: string, showOnHome: boolean) =>
    req<Workflow>(`/workflows/${id}/home-visibility`, {
      method: 'PATCH',
      body: JSON.stringify({ showOnHome }),
    }),
  publishWorkflow: (id: string) => req<Workflow>(`/workflows/${id}/publish`, { method: 'POST' }),
  listAPIKeys: (workflowId: string) =>
    req<components['schemas']['IdentityWorkflowAPIKey'][]>(`/workflows/${workflowId}/api-keys`),
  createAPIKey: (workflowId: string, name: string) =>
    req<components['schemas']['IdentityCreatedWorkflowAPIKey']>(`/workflows/${workflowId}/api-keys`, {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  revokeAPIKey: (workflowId: string, keyId: string) =>
    req<{ status: string }>(`/workflows/${workflowId}/api-keys/${keyId}`, { method: 'DELETE' }),
  deleteWorkflow: (id: string) => req<{ status: string }>(`/workflows/${id}`, { method: 'DELETE' }),
  listWorkflowVersions: (id: string, opts?: { signal?: AbortSignal }) =>
    req<WorkflowVersion[]>(`/workflows/${id}/versions`, opts?.signal ? { signal: opts.signal } : undefined),
  restoreWorkflowVersion: (id: string, version: number) =>
    req<Workflow>(`/workflows/${id}/versions/${version}/restore`, { method: 'POST' }),
  copyPreviewWorkflow: (id: string) =>
    req<{ suggestedName: string; sourceName: string; sourceId: string }>(`/workflows/${id}/copy-preview`),
  copyWorkflow: (id: string, name: string, opts?: { signal?: AbortSignal }) =>
    req<Workflow>(`/workflows/${id}/copy`, {
      method: 'POST',
      body: JSON.stringify({ name }),
      ...(opts?.signal ? { signal: opts.signal } : {}),
    }),
  getWorkflowVersionGraph: (id: string, version: number, opts?: { signal?: AbortSignal }) =>
    req<WorkflowGraph>(
      `/workflows/${id}/versions/${version}/graph`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
  importWorkflow: (json: string) => {
    return req<Workflow>('/workflows/import', { method: 'POST', body: json })
  },
}
