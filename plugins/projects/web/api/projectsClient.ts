import type { Repository, RepositoryInput } from '@/plugins/api/transport/apiTypes'
import { req } from '@/plugins/api/transport/httpCore'
import type { components } from '@/plugins/api/schemas'

type Schemas = components['schemas']
export type ProjectIcon = Schemas['ProjectIcon']
export type Project = Schemas['Project']
export type Space = Schemas['TaskSpace']
export type SpaceRepo = Schemas['SpaceRepository']
export type MergeReview = Schemas['SpaceReview']
export type MergeTarget = Schemas['SpaceReviewInput']
export type SpaceInput = Omit<Schemas['TaskSpaceInput'], 'requestId'>

const enc = encodeURIComponent
const spaces = (projectId: string) => `/projects/${enc(projectId)}/spaces`
const space = (row: Space) => `${spaces(row.projectId)}/${enc(row.id)}`
const post = <T>(path: string, body: object) => req<T>(path, { method: 'POST', body: JSON.stringify(body) })
const patch = <T>(path: string, body: object) => req<T>(path, { method: 'PATCH', body: JSON.stringify(body) })

export const projectsClient = {
  listRepositories: () => req<Repository[]>('/repositories'),
  getRepository: (id: string) =>
    req<components['schemas']['RepositoryDetail']>(`/repositories/${enc(id)}`),
  createRepository: (body: RepositoryInput) =>
    req<Repository>('/repositories', { method: 'POST', body: JSON.stringify(body) }),
  updateRepository: (id: string, body: RepositoryInput) =>
    req<Repository>(`/repositories/${enc(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteRepository: (id: string) =>
    req<{ ok: boolean }>(`/repositories/${enc(id)}`, { method: 'DELETE' }),

  addRepository: (id: string, input: Schemas['AddProjectRepository']) =>
    post<Project>('/projects/' + enc(id) + '/repositories', input),
  sharedProjects: (signal?: AbortSignal) => req<Project[]>('/projects/shared', { signal }),
  projectPreviews: (id: string, signal: AbortSignal, cursor = 0, spaceId = '') => {
    const query = new URLSearchParams({ cursor: String(cursor), spaceId })
    return req<Schemas['ProjectPreviews']>(`/projects/${enc(id)}/previews?${query}`, { signal })
  },
  setPreviewPolicy: (id: string, input: Schemas['ProjectPreviewPolicy'], signal: AbortSignal) =>
    req<{ ok: boolean }>(`/projects/${enc(id)}/preview-policy`, { method: 'PATCH', body: JSON.stringify(input), signal }),
  members: (id: string, signal?: AbortSignal) => req<Schemas['ProjectRoster']>('/projects/' + enc(id) + '/members', { signal }),
  changeMember: (id: string, input: Schemas['ProjectMemberChange']) => post<{ ok: boolean }>('/projects/' + enc(id) + '/members', input),
  listProjects: () => req<{ projects: Project[] }>('/projects'),
  createProject: (input: Schemas['ProjectInput']) => post<Project>('/projects', input),
  renameProject: (id: string, input: Schemas['ProjectRenameInput']) => patch<Project>('/projects/' + enc(id), input),
  projectCreationProgress: (requestId: string, signal: AbortSignal) =>
    req<{ creation?: Schemas['ProjectCreationProgress'] }>(`/projects?creationRequestId=${enc(requestId)}`, { signal }),
  createSpace: (projectId: string, input: Schemas['TaskSpaceInput']) => post<Space>(spaces(projectId), input),
  renameSpace: (row: Space, input: Schemas['TaskSpaceRenameInput']) => patch<Space>(space(row), input),
  retrySpace: (row: Space, repos: Schemas['TaskSpaceRetryInput']['repos'], exclude?: string[]) =>
    post<Space>(space(row) + '/retry', { repos, exclude }),
  configureSetup: (projectId: string, input: Schemas['ProjectSetupInput']) =>
    patch<Project>(`/projects/${enc(projectId)}/setup`, input),
  retrySetup: (row: Space, repositoryId: string) => post<Space>(space(row) + '/setup', { repositoryId }),
  setProjectIcon: (id: string, icon: ProjectIcon) => patch<Project>('/projects/' + enc(id) + '/icon', icon),
  previewSpaceRemoval: (row: Space) => req<Schemas['SpaceRemovalPreview']>(space(row) + '/removal-preview'),
  deleteSpace: (row: Space, options: Schemas['SpaceDeleteInput']) => post<Project>(space(row) + '/delete', options),
  reviewSpace: (row: Space, target: MergeTarget) => post<MergeReview>(space(row) + '/review', target),
  mergeSpace: (row: Space, { repositoryId, targetId, headSha, targetSha, branch, targetBranch }: MergeReview) =>
    post<Schemas['SpaceMergeResult']>(space(row) + '/merge', {
      repositoryId,
      targetId,
      headSha,
      targetSha,
      branch,
      targetBranch,
    }),
  deliveryReceipt: (sessionId: string, clientId: string) =>
    req<Schemas['SessionReceipt']>(`/conversations/${enc(sessionId)}/receipts/${enc(clientId)}`),
}
