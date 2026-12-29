import type { SessionRepo, Conversation } from '@/plugins/api/transport/apiTypes'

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
