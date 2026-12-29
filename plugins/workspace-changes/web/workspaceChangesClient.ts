import { featureHttp, type ApiSchemas, type ConversationWorkspaceTarget } from '@/plugins/api'

export type WorkspaceChangesTarget = ConversationWorkspaceTarget

export type WorkspaceChangedPath = ApiSchemas['schemas']['WorkspaceChangedPath']

export type WorkspaceChangedRepository = ApiSchemas['schemas']['WorkspaceChangedRepository']
export type WorkspaceChangeSnapshot = ApiSchemas['schemas']['WorkspaceChangeSnapshot']
export type WorkspaceChangesView = ApiSchemas['schemas']['WorkspaceChangesView']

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
