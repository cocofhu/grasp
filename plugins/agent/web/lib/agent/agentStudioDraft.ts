import type { Agent, AgentCapabilities, AgentIcon, MCPServer, ModelBinding } from '@/plugins/api/transport/apiTypes'
import { MODEL_RUNTIME_ENV_KEYS } from '../../contracts/modelRouting'
import { isSecretEnvKey } from './secretEnvKeys'
import { GIT_AUTH_ENV_KEYS } from '../installation/gitCredentials'
import { normalizeCapabilities } from '../../contracts/agentCapabilities'
import {
  ACP_BACKENDS,
  normalizeRegions,
  type BackendId,
} from '@/plugins/api/shared/regionPolicy'

export type KV = { k: string; v: string }
export type DraftMCP = {
  name: string
  transport: 'url' | 'command'
  url: string
  headers: KV[]
  command: string
  args: string
  argsJson?: boolean
  env: KV[]
}
export type DraftFile = { path: string; content: string }
export type AgentStudioDraft = {
  modelBinding?: ModelBinding
  name: string
  credentialBindings?: Record<string, string | null>
  acpBackend: BackendId
  files: DraftFile[]
  mcp: DraftMCP[]
  env: KV[]
  layout: { configRoot: string; workspaceDir: string }
  /** null = not declared; no grants are active. */
  capabilities: AgentCapabilities | null
  /** null or omitted = no identity icon; the name bar shows the initial. */
  icon?: AgentIcon | null
}

export const DEFAULT_CONFIG_ROOT = '/root/.cursor'
const DEFAULT_WORKSPACE_DIR = '/root/workspace'

export const GRASP_TOOL = 'grasp-tool'
export function recToKV(rec?: Record<string, string>): KV[] {
  return Object.entries(rec || {}).map(([k, v]) => ({ k, v }))
}

// Check rows before converting to a record, which drops blank and repeated keys.
export function envRowErrors(rows: KV[]) {
  const errors = new Map<number, string>()
  const keys = new Set<string>()
  rows.forEach(({ k, v }, index) => {
    const key = k.trim()
    if (!key && v) errors.set(index, 'pages.agentStudio.env.missingKey')
    if (!key) return
    if (keys.has(key)) errors.set(index, 'pages.agentStudio.env.duplicateKey')
    else if (isSecretEnvKey(key)) errors.set(index, 'pages.agentStudio.env.secretCredentialsOnly')
    keys.add(key)
  })
  return errors
}

export function kvToRec(kvs: KV[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const { k, v } of kvs) if (k.trim()) out[k.trim()] = v
  return out
}

function normalizeDraftRegions(d: AgentStudioDraft): void {
  d.env = recToKV(normalizeRegions(kvToRec(d.env), d.acpBackend, 'preserve-special').env)
}

function stringMap(value: unknown) {
  return value == null || (typeof value === 'object' && !Array.isArray(value) && Object.values(value).every(item => typeof item === 'string'))
}

export function validMcpServer(m: MCPServer): boolean {
  return typeof m?.name === 'string' && !!m.name.trim()
    && (m.url == null || typeof m.url === 'string') && (m.command == null || typeof m.command === 'string')
    && !!m.url?.trim() !== !!m.command?.trim()
    && (m.args == null || (Array.isArray(m.args) && m.args.every(item => typeof item === 'string')))
    && stringMap(m.env) && stringMap(m.headers)
}

/** Import a single server into the empty dialog without replacing the agent's list. */
export function pastedMcpServer(text: string): DraftMCP | undefined {
  let config
  try { config = JSON.parse(text) } catch { return }
  const servers = config?.mcpServers
  if (!servers || typeof servers !== 'object' || Array.isArray(servers)) return
  const entries = Object.entries(servers)
  if (entries.length !== 1) return
  const [name, value] = entries[0]!
  if (!value || typeof value !== 'object' || Array.isArray(value)) return
  const server = { ...value, name: name.trim() }
  if (!validMcpServer(server)) return
  const allowed = 'url' in value ? ['url', 'headers'] : ['command', 'args', 'env']
  if (Object.keys(value).some(key => !allowed.includes(key))) return
  return apiMcpToDraft(server)
}

export function apiMcpToDraft(m: MCPServer): DraftMCP {
  const args = m.args ?? []
  // A single empty argument and embedded line breaks cannot round-trip
  // through a line-based textarea. Show the literal array in those cases.
  const argsJson = args.some(arg => !arg || /[\r\n]/.test(arg) || arg !== arg.trim())
  return {
    name: m.name,
    transport: m.command ? 'command' : 'url',
    url: m.url ?? '',
    headers: recToKV(m.headers),
    command: m.command ?? '',
    args: argsJson ? JSON.stringify(args, null, 2) : args.join('\n'),
    ...(argsJson ? { argsJson: true } : {}),
    env: recToKV(m.env),
  }
}

export function mcpArguments(m: DraftMCP): string[] | undefined {
  if (!m.argsJson) return m.args === '' ? [] : m.args.split('\n')
  try {
    const args: unknown = JSON.parse(m.args)
    if (Array.isArray(args) && args.every(arg => typeof arg === 'string')) return args
  } catch { /* Keep partially edited JSON in the dialog. */ }
}

export function draftMcpToApi(m: DraftMCP): MCPServer {
  if (m.transport === 'command') {
    const args = mcpArguments(m)
    if (!args) throw new Error('Invalid MCP arguments')
    return {
      name: m.name.trim(),
      command: m.command.trim(),
      args,
      env: kvToRec(m.env),
    }
  }
  return { name: m.name.trim(), url: m.url.trim(), headers: kvToRec(m.headers) }
}

export function defaultConfigRootFor(backend: BackendId): string {
  return ACP_BACKENDS.find((b) => b.id === backend)?.configRoot || DEFAULT_CONFIG_ROOT
}

function cloneCapabilities(c: AgentCapabilities): AgentCapabilities {
  return {
    tools: [...(c.tools || [])],
  }
}

export function toDraft(a: Agent): AgentStudioDraft {
  return {
    ...(a.modelBinding ? { modelBinding: JSON.parse(JSON.stringify(a.modelBinding)) as ModelBinding } : {}),
    name: a.name,
    ...(a.credentialBindings ? { credentialBindings: { ...a.credentialBindings } } : {}),
    acpBackend: (a.acpBackend as BackendId) || 'cursor',
    files: (a.files || []).map((f) => ({ path: f.path, content: f.content })),
    mcp: (a.mcp || []).map(apiMcpToDraft),
    env: recToKV(a.env),
    layout: {
      configRoot: a.layout?.configRoot || DEFAULT_CONFIG_ROOT,
      workspaceDir: a.layout?.workspaceDir || DEFAULT_WORKSPACE_DIR,
    },
    capabilities: a.capabilities ? cloneCapabilities(a.capabilities) : null,
    icon: a.icon ? { iconId: a.icon.iconId, color: a.icon.color } : null,
  }
}

export function fromDraftRaw(d: AgentStudioDraft): Agent {
  return {
    ...(d.modelBinding?.configurationId?.trim() ? { modelBinding: JSON.parse(JSON.stringify(d.modelBinding)) as ModelBinding } : {}),
    name: d.name,
    ...(d.credentialBindings !== undefined ? { credentialBindings: Object.fromEntries(Object.entries(d.credentialBindings).filter(([key]) => !GIT_AUTH_ENV_KEYS.has(key) && !isSecretEnvKey(key))) } : {}),
    acpBackend: d.acpBackend || 'cursor',
    files: d.files.filter((f) => f.path.trim()).map((f) => ({ path: f.path.trim(), content: f.content })),
    mcp: d.mcp.filter((m) => m.name.trim()).map(draftMcpToApi),
    env: Object.fromEntries(Object.entries(kvToRec(d.env)).filter(([key]) => !MODEL_RUNTIME_ENV_KEYS.has(key) && !GIT_AUTH_ENV_KEYS.has(key))),
    layout: {
      configRoot: d.layout.configRoot.trim() || DEFAULT_CONFIG_ROOT,
      workspaceDir: d.layout.workspaceDir.trim() || DEFAULT_WORKSPACE_DIR,
    },
    ...(d.capabilities ? { capabilities: normalizeCapabilities(d.capabilities) } : {}),
    ...(d.icon ? { icon: { iconId: d.icon.iconId, color: d.icon.color } } : {}),
  }
}

export function fromDraft(d: AgentStudioDraft): Agent {
  const payload = fromDraftRaw(d)
  payload.env = normalizeRegions(payload.env || {}, d.acpBackend, 'preserve-special').env
  return payload
}

/** Canonical JSON used to compare serialized agent configurations. */
export function draftPayloadJson(d: AgentStudioDraft): string {
  return JSON.stringify(fromDraft(d))
}

/** Load API agent into a studio draft and apply region normalization before snapshotting. */
export function hydrateStudioDraft(a: Agent): AgentStudioDraft {
  const loaded = toDraft(a)
  normalizeDraftRegions(loaded)
  return loaded
}

export function isPlatformPresetName(name: string) {
  return name.trim() === GRASP_TOOL
}
