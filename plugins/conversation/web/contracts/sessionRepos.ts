import type { SessionRepo, RepoChoice, Conversation } from '@/plugins/api/transport/apiTypes'

type RepoSource = Pick<Conversation, 'repos'> | null | undefined

export function sessionRepos(session: RepoSource): SessionRepo[] {
  return session?.repos ?? []
}

/** First repository name, or "name +N" when more than one is frozen. */
export function sessionRepoLabel(session: RepoSource): string {
  const repos = sessionRepos(session)
  if (!repos.length) return ''
  if (repos.length === 1) return repos[0]!.name
  return `${repos[0]!.name} +${repos.length - 1}`
}

/** Trigger text: none, one name, or the first name plus the count of the rest. */
export function repoTriggerLabel(ids: string[], nameOf: (id: string) => string, none: string): string {
  if (!ids.length) return none
  const first = nameOf(ids[0]!) || ids[0]!
  if (ids.length === 1) return first
  return `${first} +${ids.length - 1}`
}

/** Create payload. Empty branch overrides are omitted so each repository keeps its default. */
export function conversationCreateChoices(ids: string[], branches: Record<string, string | undefined>): RepoChoice[] {
  return ids
    .map((id) => id.trim())
    .filter(Boolean)
    .map((repositoryId) => {
      const branch = String(branches[repositoryId] || '').trim()
      return branch ? { repositoryId, branch } : { repositoryId }
    })
}
