import { req } from '../httpCore'
import type { components } from '../generated/openapi'

type Schemas = components['schemas']
export type Folder = Schemas['Folder']
export type Space = Schemas['TaskSpace']
export type SpaceRepo = Schemas['SpaceRepository']
export type RepositoryChoice = Schemas['SpaceRepositoryInput']
export type MergeReview = Schemas['SpaceReview']
export type MergeTarget = Schemas['SpaceReviewInput']
// The server supplies the workspace request ID when claiming a proposal.
export type SpaceInput = Omit<Schemas['TaskSpaceInput'], 'requestId'>
export type HandoffInput = Omit<Schemas['ProposalEdits'], 'workspace'> & { workspace?: SpaceInput }
export type Proposal = Schemas['SessionProposal']

const enc = encodeURIComponent
const spaces = (folderId: string) => `/folders/${enc(folderId)}/spaces`
const space = (row: Space) => `${spaces(row.folderId)}/${enc(row.id)}`
const proposals = (id: string) => `/solo/sessions/${enc(id)}/proposals`
const proposal = (row: Proposal) => `${proposals(row.sessionId)}/${enc(row.id)}`
const post = <T>(path: string, body: object) => req<T>(path, { method: 'POST', body: JSON.stringify(body) })

export const foldersClient = {
  listFolders: () => req<{ folders: Folder[] }>('/folders'),
  createFolder: (input: Schemas['FolderInput']) => post<Folder>('/folders', input),
  createSpace: (folderId: string, input: Schemas['TaskSpaceInput']) => post<Space>(spaces(folderId), input),
  retrySpace: (row: Space, repos: RepositoryChoice[]) => post<Space>(space(row) + '/retry', { repos }),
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
  listProposals: (sessionId: string, signal?: AbortSignal) => req<Proposal[]>(proposals(sessionId), { signal }),
  proposeHandoff: (sessionId: string, input: HandoffInput & { requestId: string }) =>
    post<Proposal>(proposals(sessionId), { ...input, kind: 'agent_handoff' }),
  confirmProposal: (row: Proposal, input: HandoffInput) => post<Proposal>(proposal(row) + '/confirm', input),
  cancelProposal: (row: Proposal) => post<void>(proposal(row) + '/cancel', {}),
  deliveryReceipt: (sessionId: string, clientId: string) =>
    req<Schemas['SessionReceipt']>(`/solo/sessions/${enc(sessionId)}/receipts/${enc(clientId)}`),
}
