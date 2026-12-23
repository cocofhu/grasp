import type { Repository, RepositoryInput } from '@/plugins/api/transport/apiTypes'

export type RepositoryDraft = {
  name: string
  description: string
  repoUrl: string
  defaultBranch: string
  repoDirName: string
  credentialId: string
  commitName: string
  commitEmail: string
}

export function emptyDraft(): RepositoryDraft {
  return {
    name: '',
    description: '',
    repoUrl: '',
    defaultBranch: '',
    repoDirName: '',
    credentialId: '',
    commitName: '',
    commitEmail: '',
  }
}

export function draftFromRepository(repo: Repository): RepositoryDraft {
  return {
    name: repo.name,
    description: repo.description ?? '',
    repoUrl: repo.repoUrl,
    defaultBranch: repo.defaultBranch ?? '',
    repoDirName: repo.repoDirName ?? '',
    credentialId: repo.credentialId ?? '',
    commitName: repo.commitName ?? '',
    commitEmail: repo.commitEmail ?? '',
  }
}

export function inputFromDraft(d: RepositoryDraft): RepositoryInput {
  return {
    name: d.name.trim(),
    description: d.description.trim(),
    repoUrl: d.repoUrl.trim(),
    defaultBranch: d.defaultBranch.trim(),
    repoDirName: d.repoDirName.trim(),
    credentialId: d.credentialId.trim(),
    commitName: d.commitName.trim(),
    commitEmail: d.commitEmail.trim(),
  }
}

/** Default directory name the server derives from the URL. */
export function repoNameFromUrl(url: string): string {
  const s = url.trim().replace(/\/+$/, '').replace(/\.git$/i, '')
  const tail = s.split(/[/:]/).pop() ?? ''
  return /^[A-Za-z0-9._-]+$/.test(tail) ? tail : ''
}

export function isRepoUrl(url: string): boolean {
  const s = url.trim()
  return /^(https?|ssh|git):\/\/\S+$/i.test(s) || /^[\w.-]+@[^:\s]+:\S+$/.test(s)
}

export function draftProblems(d: RepositoryDraft): string[] {
  const out: string[] = []
  if (!d.name.trim()) out.push('name')
  if (!isRepoUrl(d.repoUrl)) out.push('repoUrl')
  if (/[\s|,]/.test(d.defaultBranch.trim())) out.push('branch')
  if (d.repoDirName.trim() && !/^[A-Za-z0-9._-]+$/.test(d.repoDirName.trim())) out.push('repoDir')
  if (!validCommitName(d.commitName)) out.push('commitName')
  if (!validCommitEmail(d.commitEmail)) out.push('commitEmail')
  return out
}

/** Same rules as the server: Git rejects these characters in an author name. */
export function validCommitName(name: string): boolean {
  const s = name.trim()
  return [...s].length <= 120 && !/[<>\r\n\0]/.test(s)
}

export function validCommitEmail(email: string): boolean {
  const s = email.trim()
  return !s || /^[^\s<>@]+@[^\s<>@]+$/.test(s)
}
