import { i18n } from './i18n'

/** Node-id prefixes the audit names: the 6 node types plus the default template's role ids. */
const AUDIT_STAGES = ['input', 'output', 'set_var', 'branch', 'agent', 'human_gate', 'clarify', 'implement', 'test_review', 'deliver']

/** Longest prefix first so a type never shadows a longer one sharing its head. */
const AUDIT_NODE_TYPES = [...AUDIT_STAGES].sort((a, b) => b.length - a.length)

/** Audit events no node owns. */
export function auditSystemLabel(): string {
  return i18n.global.t('pages.audit.system')
}

type AuditNodeName = {
  title: string
  type: string
  short: string
  fullId: string
}

export function matchAuditNodeType(nodeId: string): string {
  const id = nodeId.trim()
  if (!id) return ''
  for (const t of AUDIT_NODE_TYPES) {
    if (id === t || id.startsWith(`${t}_`)) return t
  }
  return ''
}

export function formatAuditNodeName(nodeId?: string | null): AuditNodeName {
  const id = (nodeId || '').trim()
  if (!id) {
    return { title: auditSystemLabel(), type: 'system', short: '', fullId: '' }
  }
  const type = matchAuditNodeType(id)
  if (!type) {
    return { title: id, type: 'unknown', short: '', fullId: id }
  }
  const stage = i18n.global.t(`pages.audit.stages.${type}`)
  const suffix = id === type ? '' : id.slice(type.length).replace(/^_/, '')
  if (!suffix) {
    return { title: stage, type, short: '', fullId: id }
  }
  // Typical instance tails are 4 chars (Research · 2wn4). Show the full suffix
  // when shorter or slightly longer (Gate · vis01); only clip runaway ids.
  const short = suffix.length <= 12 ? suffix : suffix.slice(-4)
  return { title: `${stage} · ${short}`, type, short, fullId: id }
}

export function formatAuditNodeTitle(nodeId?: string | null): string {
  return formatAuditNodeName(nodeId).title
}
