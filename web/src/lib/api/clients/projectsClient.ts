import { req } from '../httpCore'
import type { components } from '../generated/openapi'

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
  listProjects: () => req<{ projects: Project[] }>('/projects'),
  createProject: (input: Schemas['ProjectInput']) => post<Project>('/projects', input),
  createSpace: (projectId: string, input: Schemas['TaskSpaceInput']) => post<Space>(spaces(projectId), input),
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
