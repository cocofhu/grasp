import { featureHttp, type ApiSchemas, type ConversationWorkspaceTarget } from '@/plugins/api'

export type WorkspaceChangesTarget = ConversationWorkspaceTarget

export type WorkspaceChangedPath = ApiSchemas['schemas']['WorkspaceChangedPath']

export type WorkspaceChangedRepository = {
  name: string
  directory: string
  branch: string
  baseBranch: string
  baseSha: string
  headSha: string
  unavailable?: boolean
  added: number
  deleted: number
  fileCount: number
  files: WorkspaceChangedPath[]
}

export type WorkspaceChangeSnapshot = {
  id: string
  workspace: string
  capturedAt: string
  repos: WorkspaceChangedRepository[]
}

export type WorkspaceChangesView = {
  status: 'ready' | 'unavailable' | 'pending' | 'no_repositories'
  canRefresh: boolean
  snapshot?: WorkspaceChangeSnapshot
}

export type WorkspaceChangeFile = ApiSchemas['schemas']['WorkspaceChangeFile']

function base({ id }: WorkspaceChangesTarget) {
  return '/conversations/' + encodeURIComponent(id) + '/changes'
}

export const workspaceChangesClient = {
  list: (target: WorkspaceChangesTarget, signal?: AbortSignal) =>
    featureHttp.request<WorkspaceChangesView>(base(target), { signal }),
  refresh: (target: WorkspaceChangesTarget, signal?: AbortSignal) =>
    featureHttp.request<WorkspaceChangesView>(base(target) + '/refresh', { method: 'POST', signal }),
  file: (target: WorkspaceChangesTarget, snapshot: string, file: string, signal?: AbortSignal) =>
    featureHttp.request<WorkspaceChangeFile>(base(target) + '/' + encodeURIComponent(snapshot) + '/files/' + encodeURIComponent(file), { signal }),
}
