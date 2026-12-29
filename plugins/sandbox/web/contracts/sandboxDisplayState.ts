import type { Conversation, ConversationStatus } from '@/plugins/api/transport/apiTypes'

export const SANDBOX_WORKSPACE = '/root/workspace'

/** One user-facing sandbox state, merged from the session, sandbox and wake flags. */
export type SandboxDisplayKind =
  | 'preparing'
  | 'running'
  | 'busy'
  | 'paused'
  | 'waking'
  | 'closing'
  | 'closed'
  | 'error'

/** Status dot color: ok = green, pending = amber pulse, idle = gray, err = red. */
export type SandboxTone = 'ok' | 'pending' | 'idle' | 'err'

/** The primary action the info card offers for a state. */
export type SandboxAction = 'wake' | 'restart' | null

export interface SandboxDisplayState {
  kind: SandboxDisplayKind
  tone: SandboxTone
  action: SandboxAction
  /** pulling / creating while preparing. */
  step?: string
}

export interface SandboxDisplayInput {
  status: ConversationStatus | string | undefined
  sandboxStatus?: string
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
  closing: 'pending',
  closed: 'idle',
  error: 'err',
}

function state(kind: SandboxDisplayKind, action: SandboxAction = null, step?: string): SandboxDisplayState {
  return { kind, tone: TONES[kind], action, ...(step ? { step } : {}) }
}

export function sandboxDisplayState(input: SandboxDisplayInput): SandboxDisplayState {
  const sandboxStatus = (input.sandboxStatus || '').trim().toLowerCase()
  switch (input.status) {
    case 'error':
      return state('error', 'restart')
    case 'closed':
      return state('closed', 'restart')
    case 'closing':
      return state('closing')
    case 'running':
      if (sandboxStatus === 'error') return state('error', 'restart')
      if (input.waking) return state('waking')
      if (input.paused) return state('paused', 'wake')
      if (input.busy || input.queued > 0) return state('busy')
      return state('running')
    default:
      return state('preparing', null, sandboxStatus === 'pulling' || sandboxStatus === 'creating' ? sandboxStatus : undefined)
  }
}

/** A finished chat has its own restart action. The project badge still
 * reports the allocation shared by any other chats in the same project. */
export function sandboxStatusBadge(session: Pick<Conversation, 'sandbox' | 'status'>, display: SandboxDisplayState) {
  if (session.status !== 'closed' && session.status !== 'closing') return display
  const sb = session.sandbox
  if (sb?.status === 'error' || sb?.containerStatus === 'error') return state('error')
  if (sb?.status === 'stopped' || sb?.containerStatus === 'stopped' || sb?.containerStatus === 'exited') return state('paused')
  if (sb?.status === 'resuming') return state('waking')
  if (sb?.status === 'creating' || sb?.status === 'pulling') return state('preparing')
  if (sb?.status === 'running' && (!sb.containerStatus || sb.containerStatus === 'running')) return state('running')
  return { kind: 'unknown', tone: 'idle' } as const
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
