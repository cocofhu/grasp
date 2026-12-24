/**
 * Conversation sandbox boot progress, from the states the live session view exposes
 * (the page polls it while the session is `starting`) — nothing here advances
 * on a timer:
 *
 *   sandbox    sandbox status `pulling` / `creating` until the container is up
 *              (live `containerStatus` running)
 *   workspace  container up, sandbox still `creating`: startup.sh clones or
 *              restores the workspace and starts the ACP bridge; the backend
 *              does not split these
 *   agent      sandbox `running` (stamped after ACP connect) until the session
 *              itself turns `running`
 */
import type { Conversation } from '@/plugins/api/transport/apiTypes'

type ConversationBootStepId = 'sandbox' | 'workspace' | 'agent'
type ConversationBootStepState = 'done' | 'running' | 'pending'

const CONVERSATION_BOOT_STEPS: ConversationBootStepId[] = ['sandbox', 'workspace', 'agent']

/** Index of the step in progress; CONVERSATION_BOOT_STEPS.length once the session runs. */
export function conversationBootPhase(session: Pick<Conversation, 'status' | 'sandbox'> | null | undefined): number {
  if (!session) return 0
  if (session.status === 'running') return CONVERSATION_BOOT_STEPS.length
  const sb = session.sandbox
  const status = (sb?.status || '').trim().toLowerCase()
  if (status === 'running') return 2
  const container = sb?.containerStatus?.trim().toLowerCase()
  if (status === 'creating' && (container === 'running' || container === 'up')) return 1
  return 0
}

export function conversationBootStepStates(phase: number): { id: ConversationBootStepId; state: ConversationBootStepState }[] {
  return CONVERSATION_BOOT_STEPS.map((id, i) => ({
    id,
    state: i < phase ? 'done' : i === phase ? 'running' : 'pending',
  }))
}

export function isConversationSandboxPulling(session: Pick<Conversation, 'sandbox'> | null | undefined): boolean {
  return (session?.sandbox?.status || '').trim().toLowerCase() === 'pulling'
}
