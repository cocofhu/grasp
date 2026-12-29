import type { Conversation, ConversationStatus } from '@/plugins/api/transport/apiTypes'

export const SANDBOX_WORKSPACE = '/root/workspace'

/** The project sandbox can outlive every chat attached to it. */
export type SandboxDisplayKind =
  | 'preparing'
  | 'running'
  | 'busy'
  | 'paused'
  | 'waking'
  | 'saving'
  | 'deleting'
  | 'stopped'
  | 'unknown'
  | 'error'

export type SandboxConnectionState = Exclude<SandboxDisplayKind, 'busy'> | 'closed' | 'closing' | 'chatError' | 'starting'

type SandboxRuntimeKind = Exclude<SandboxDisplayKind, 'busy' | 'paused'>

/** A bound guest whose status prevents opening a new live surface. */
export interface UnavailableSandbox {
  id: number
  kind: Exclude<SandboxRuntimeKind, 'running'>
}

/** Status dot color: ok = green, pending = amber pulse, idle = gray, err = red. */
export type SandboxTone = 'ok' | 'pending' | 'idle' | 'err'

/** The primary action the info card offers for a state. */
export type SandboxAction = 'wake' | 'restart' | null

export interface SandboxDisplayState {
  kind: SandboxDisplayKind
  tone: SandboxTone
  action: SandboxAction
  connection: SandboxConnectionState
  /** pulling / creating while preparing. */
  step?: string
}

export interface SandboxDisplayInput {
  status: ConversationStatus | string | undefined
  sandboxStatus?: string
  containerStatus?: string
  paused: boolean
  waking: boolean
  busy: boolean
  queued: number
}

const TONES: Record<SandboxDisplayKind, SandboxTone> = {
  preparing: 'pending',
  running: 'ok',
  busy: 'ok',
  paused: 'idle',
  waking: 'pending',
  saving: 'pending',
  deleting: 'pending',
  stopped: 'idle',
  unknown: 'idle',
  error: 'err',
}

/** Read the persisted lifecycle and the live guest observation independently of chat status. */
export function sandboxRuntimeKind(status?: string, containerStatus?: string): SandboxRuntimeKind {
  switch (status?.trim().toLowerCase()) {
    case 'pulling':
    case 'creating': return 'preparing'
    case 'saving': return 'saving'
    case 'resuming': return 'waking'
    case 'deleting': return 'deleting'
    case 'stopped': return 'stopped'
    case 'error': return 'error'
    case 'running':
      switch (containerStatus?.trim().toLowerCase()) {
        case undefined:
        case '':
        case 'running': return 'running'
        case 'pending': return 'preparing'
        case 'stopped':
        case 'exited': return 'stopped'
        case 'not_found':
        case 'error': return 'error'
        default: return 'unknown'
      }
    default: return 'unknown'
  }
}

export function sandboxDisplayState(input: SandboxDisplayInput): SandboxDisplayState {
  const status = input.sandboxStatus?.trim().toLowerCase()
  const step = status === 'pulling' || status === 'creating' ? status : undefined
  let kind: SandboxDisplayKind = sandboxRuntimeKind(status, input.containerStatus)
  if (!status && input.status === 'starting') kind = 'preparing'
  const active = input.status === 'running'
  const wakeable = active && input.paused && (kind === 'running' || kind === 'stopped')
  if (wakeable) kind = input.waking ? 'waking' : 'paused'
  if (active && kind === 'running' && (input.busy || input.queued > 0)) kind = 'busy'

  // Restart creates a new chat worker. It cannot repair a running chat's sandbox.
  const restart = input.status === 'closed' || input.status === 'error'
  const action = restart ? 'restart' : kind === 'paused' ? 'wake' : null
  let connection: SandboxConnectionState
  switch (input.status) {
    case 'running': connection = kind === 'busy' ? 'running' : kind; break
    case 'closed': connection = 'closed'; break
    case 'closing': connection = 'closing'; break
    case 'error': connection = 'chatError'; break
    default: connection = 'starting'
  }
  return { kind, tone: TONES[kind], action, connection, ...(step ? { step } : {}) }
}

export function sandboxConnectionAllowed(state: SandboxConnectionState) {
  return state === 'running' || state === 'paused' || state === 'waking'
}

/** The execution grant for a shared chat does not include owner-only sandbox operations. */
export function sandboxManagementAllowed(session: Pick<Conversation, 'shared' | 'userId'> | null | undefined, username?: string): boolean {
  return !!session && (!session.shared || (!!username && session.userId === username))
}

/** Only act on a matching project binding. The project endpoint verifies ownership. */
export function sandboxTarget(session: Conversation | null, readonly: boolean) {
  if (!session || readonly || session.workspaceDeleted || !session.projectId || !session.spaceId) return
  const sb = session.sandbox
  if (sb && sb.id > 0 && sb.id === session.sandboxId) return sb
}

/** Idle policy can change even when all chats are closed or the guest is stopped. */
export function sandboxKeepAliveTarget(session: Conversation | null, readonly: boolean): number | undefined {
  const sb = sandboxTarget(session, readonly)
  if (sb?.recoveryKind === 'snapshot' && !session?.idleReclaimExempt && sb.status !== 'deleting') return sb.id
}

/** How idle reclaim applies to the sandbox right now. */
export type SandboxReclaim = 'countdown' | 'exempt' | 'keepAlive' | 'connected' | 'none'

export interface SandboxLifecycle {
  /** snapshot = E2B (saved and paused when idle), files = Docker/Kubernetes. */
  kind: 'snapshot' | 'files' | 'unknown'
  reclaim: SandboxReclaim
  destroyAt?: Date
  connections: number
  modelActiveAt?: Date
}

function date(value?: string): Date | undefined {
  if (!value) return undefined
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? undefined : d
}

export function sandboxLifecycle(session: Pick<Conversation, 'sandbox' | 'idleReclaimExempt'>): SandboxLifecycle {
  const sb = session.sandbox
  const recovery = sb?.recoveryKind
  const kind = recovery === 'snapshot' || recovery === 'files' ? recovery : session.idleReclaimExempt ? 'files' : 'unknown'
  const connections = sb?.externalSessions || 0
  const destroyAt = date(sb?.destroyAt)
  let reclaim: SandboxReclaim = 'none'
  if (session.idleReclaimExempt || kind === 'files') reclaim = 'exempt'
  else if (sb?.keepAlive) reclaim = 'keepAlive'
  else if (connections > 0) reclaim = 'connected'
  else if (destroyAt) reclaim = 'countdown'
  return { kind, reclaim, connections, ...(destroyAt ? { destroyAt } : {}), ...(date(sb?.modelActiveAt) ? { modelActiveAt: date(sb?.modelActiveAt) } : {}) }
}
