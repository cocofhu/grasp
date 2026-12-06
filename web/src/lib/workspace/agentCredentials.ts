import type { AgentCredentialKind, CredentialItem, CredentialPutBody } from '@/lib/api/api'

/** One form field of an Agent credential kind. Secret fields are write-only. */
export interface AgentCredentialField {
  name: string
  secret: boolean
  required: boolean
  multiline?: boolean
  mono?: boolean
}

export interface AgentCredentialKindSpec {
  id: AgentCredentialKind
  icon: string
  fields: AgentCredentialField[]
}

export const AGENT_CREDENTIAL_KINDS: AgentCredentialKindSpec[] = [
  {
    id: 'login', icon: 'user', fields: [
      { name: 'url', secret: false, required: true, mono: true },
      { name: 'username', secret: false, required: true },
      { name: 'password', secret: true, required: true },
      { name: 'totpSecret', secret: true, required: false, mono: true },
    ],
  },
  {
    id: 'api_key', icon: 'key', fields: [
      { name: 'envKey', secret: false, required: true, mono: true },
      { name: 'value', secret: true, required: true, mono: true },
      { name: 'hosts', secret: false, required: false, mono: true },
    ],
  },
  {
    id: 'file', icon: 'doc', fields: [
      { name: 'path', secret: false, required: true, mono: true },
      { name: 'content', secret: true, required: true, multiline: true, mono: true },
    ],
  },
  {
    id: 'ssh_private_key', icon: 'terminal', fields: [
      { name: 'host', secret: false, required: true, mono: true },
      { name: 'user', secret: false, required: true, mono: true },
      { name: 'port', secret: false, required: false, mono: true },
      { name: 'privateKey', secret: true, required: true, multiline: true, mono: true },
      { name: 'passphrase', secret: true, required: false },
      { name: 'knownHosts', secret: false, required: false, multiline: true, mono: true },
    ],
  },
]

export function agentKindSpec(kind: string | undefined): AgentCredentialKindSpec | undefined {
  return AGENT_CREDENTIAL_KINDS.find((spec) => spec.id === kind)
}

export function isAgentCredential(item: Pick<CredentialItem, 'purpose'>): boolean {
  return item.purpose === 'agent'
}

/** Non-secret field values stored on the credential. */
export function agentPublicFields(item: CredentialItem): Record<string, string> {
  const out: Record<string, string> = {}
  for (const field of agentKindSpec(item.secretKind)?.fields || []) {
    const value = item.metadata?.[field.name]
    if (!field.secret && typeof value === 'string' && value) out[field.name] = value
  }
  return out
}

/** Secret fields that currently hold a value (never the values themselves). */
export function agentSecretFieldsSet(item: CredentialItem): string[] {
  const list = item.metadata?.secretFields
  return Array.isArray(list) ? list.filter((v): v is string => typeof v === 'string') : []
}

/** The field shown as the row's subtitle: login address, env key, path or host. */
export function agentCredentialSummary(item: CredentialItem): string {
  const f = agentPublicFields(item)
  switch (item.secretKind) {
    case 'login': return [f.username, f.url].filter(Boolean).join(' · ')
    case 'api_key': return f.envKey || ''
    case 'file': return f.path || ''
    case 'ssh_private_key': return f.host ? `${f.user ? `${f.user}@` : ''}${f.host}${f.port ? `:${f.port}` : ''}` : ''
  }
  return ''
}

export interface AgentCredentialDraft {
  kind: AgentCredentialKind
  name: string
  note: string
  scope: 'workspace' | 'personal'
  values: Record<string, string>
  /** Optional secrets the user asked to remove. */
  clear: string[]
}

/** Whether every required field has a value; existing secrets count as set. */
export function agentDraftReady(draft: AgentCredentialDraft, existing?: CredentialItem): boolean {
  if (!draft.name.trim()) return false
  const stored = existing ? agentSecretFieldsSet(existing) : []
  return (agentKindSpec(draft.kind)?.fields || []).every((field) => {
    if (!field.required) return true
    if (draft.values[field.name]?.trim()) return true
    return field.secret && stored.includes(field.name)
  })
}

/** Request body for create (no existing) or update. Blank secrets keep the stored value. */
export function agentCredentialBody(draft: AgentCredentialDraft, existing?: CredentialItem): CredentialPutBody {
  const fields: Record<string, string> = {}
  const secrets: Record<string, string> = {}
  for (const field of agentKindSpec(draft.kind)?.fields || []) {
    const value = draft.values[field.name] || ''
    if (field.secret) {
      if (value.trim() && !draft.clear.includes(field.name)) secrets[field.name] = value
    } else {
      fields[field.name] = value
    }
  }
  const body: CredentialPutBody = { purpose: 'agent', secretKind: draft.kind, name: draft.name.trim(), note: draft.note, fields, secrets }
  if (existing) {
    if (draft.clear.length) body.clearSecrets = draft.clear
  } else {
    body.scope = draft.scope
  }
  return body
}
