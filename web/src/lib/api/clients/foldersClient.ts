import { req } from '../httpCore'
import type { components } from '../generated/openapi'

type Schemas = components['schemas']
export type Folder = Schemas['Folder']
export type Space = Schemas['TaskSpace']
export type SpaceRepo = Schemas['SpaceRepository']
export type MergeReview = Schemas['SpaceReview']
export type MergeTarget = Schemas['SpaceReviewInput']
export type SpaceInput = Omit<Schemas['TaskSpaceInput'], 'requestId'>

const enc = encodeURIComponent
const spaces = (folderId: string) => `/folders/${enc(folderId)}/spaces`
const space = (row: Space) => `${spaces(row.folderId)}/${enc(row.id)}`
const post = <T>(path: string, body: object) => req<T>(path, { method: 'POST', body: JSON.stringify(body) })
const patch = <T>(path: string, body: object) => req<T>(path, { method: 'PATCH', body: JSON.stringify(body) })

export const foldersClient = {
  listFolders: () => req<{ folders: Folder[] }>('/folders'),
  createFolder: (input: Schemas['FolderInput']) => post<Folder>('/folders', input),
  createSpace: (folderId: string, input: Schemas['TaskSpaceInput']) => post<Space>(spaces(folderId), input),
  retrySpace: (row: Space, repos: Schemas['TaskSpaceRetryInput']['repos'], exclude?: string[]) =>
    post<Space>(space(row) + '/retry', { repos, exclude }),
  configureSetup: (folderId: string, input: Schemas['FolderSetupInput']) =>
    patch<Folder>(`/folders/${enc(folderId)}/setup`, input),
  retrySetup: (row: Space, projectId: string) => post<Space>(space(row) + '/setup', { projectId }),
  setSpaceVisibility: (row: Space, hidden: boolean) => patch<Space>(space(row) + '/visibility', { hidden }),
  previewSpaceRemoval: (row: Space) => req<Schemas['SpaceRemovalPreview']>(space(row) + '/removal-preview'),
  deleteSpace: (row: Space, options: Schemas['SpaceDeleteInput']) => post<Folder>(space(row) + '/delete', options),
  reviewSpace: (row: Space, target: MergeTarget) => post<MergeReview>(space(row) + '/review', target),
  mergeSpace: (row: Space, { projectId, targetId, headSha, targetSha, branch, targetBranch }: MergeReview) =>
    post<Schemas['SpaceMergeResult']>(space(row) + '/merge', {
      projectId,
      targetId,
      headSha,
      targetSha,
      branch,
      targetBranch,
    }),
  deliveryReceipt: (sessionId: string, clientId: string) =>
    req<Schemas['SessionReceipt']>(`/solo/sessions/${enc(sessionId)}/receipts/${enc(clientId)}`),
}
