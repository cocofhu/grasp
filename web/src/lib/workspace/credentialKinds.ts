import { credentialOrder } from '@/data/codingtools.generated.json'
import { codingToolsById, type CodingToolId } from '@/lib/shared/codingTools'

export type CredentialKindId = CodingToolId | 'github' | 'gitlab' | 'ssh_key'

type CredentialSecretKind = 'apiKey' | 'loginFile' | 'multiline'

type CredentialKind = {
  id: CredentialKindId
  type: 'ai' | 'git' | 'ssh'
  provider: string
  envKey: string
  secret: CredentialSecretKind
  logoProvider?: string
  icon?: 'key'
}

const toolCredentialKinds: CredentialKind[] = (credentialOrder as CodingToolId[]).map(id => {
  const tool = codingToolsById[id]
  return {
    id,
    type: 'ai',
    provider: id,
    envKey: tool.envKey,
    secret: tool.secret === 'loginFile' ? 'loginFile' : 'apiKey',
    logoProvider: tool.logo,
  }
})

export const CREDENTIAL_KINDS: CredentialKind[] = [
  ...toolCredentialKinds,
  { id: 'github', type: 'git', provider: 'github', envKey: 'GITHUB_TOKEN', secret: 'apiKey', logoProvider: 'github' },
  { id: 'gitlab', type: 'git', provider: 'gitlab', envKey: 'GITLAB_TOKEN', secret: 'apiKey', logoProvider: 'gitlab' },
  { id: 'ssh_key', type: 'ssh', provider: 'ssh', envKey: 'GIT_SSH_PRIVATE_KEY', secret: 'multiline', icon: 'key' },
]

type KindItem = {
  id?: string
  name?: string
  provider?: string
  envKey?: string
  type?: string
  purpose?: string
  toolId?: string
  secretKind?: string
}

export function aliasKey(name: string): string {
  return name.trim().toLowerCase()
}

export function kindById(id: string): CredentialKind | undefined {
  return CREDENTIAL_KINDS.find((kind) => kind.id === id)
}

export function kindOfItem(item: KindItem): CredentialKind | undefined {
  if (item.purpose === 'tool_auth') return CREDENTIAL_KINDS.find(kind => kind.type === 'ai' && kind.id === item.toolId)
  if (item.purpose === 'git') return CREDENTIAL_KINDS.find(kind => kind.type === 'git' && kind.provider === item.provider)
  if (item.purpose === 'ssh' && item.secretKind === 'ssh_private_key') return kindById('ssh_key')
  return undefined
}

export function defaultGitCredentialHost(provider: string): string {
  return provider === 'github' ? 'github.com' : provider === 'gitlab' ? 'gitlab.com' : ''
}

/** A Git credential identifies one HTTP(S) origin, never a repository path. */
export function normalizeGitCredentialHost(raw: string): string | null {
  const value = raw.trim()
  if (!value || /[\\\s]/.test(value) || !/^(?:https?:\/\/)?[^/?#]+\/?$/i.test(value)) return null
  try {
    const url = new URL(value.includes('://') ? value : `https://${value}`)
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.pathname !== '/' || url.search || url.hash || url.port === '0') return null
    if (!url.hostname.startsWith('[') && !url.hostname.split('.').every(label => /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/i.test(label))) return null
    return url.origin
  } catch { return null }
}

/** Existing display alias when this kind already uses the name, otherwise empty. */
export function conflictingAlias(items: KindItem[], kind: CredentialKind, alias: string, exceptId = ''): string {
  const want = aliasKey(alias)
  if (!want) return ''
  for (const item of items) {
    if (exceptId && item.id === exceptId) continue
    const itemKind = kindOfItem(item)
    if (!itemKind || itemKind.id !== kind.id) continue
    if (aliasKey(item.name || '') === want) return (item.name || '').trim()
  }
  return ''
}
