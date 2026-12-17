import { applyAcp, type AcpReply, type ReplyStep, type ToolLabeler } from '@/lib/run/acpReply'
import type { ArtifactAttachment, ChatMessageMetadata, ClarifyImage, ReactAnnotation, ReactForm, ReactQuestion } from '@/lib/shared/types'
import type { MessageReference, SoloMessage } from '@/lib/api/apiTypes'
import { readCompaction, type CompactState } from '@/lib/chat/chatCommands'

export type SoloTurn = ChatMessageMetadata & AcpReply & {
  files?: ArtifactAttachment[]
  id: string
  turnId?: string
  role: 'user' | 'agent' | 'system'
  steps: ReplyStep[]
  streaming: boolean
  /** A saved agent reply with an explicit outcome, unlike a mid-turn delivery. */
  finalized?: boolean
  /** Agent turn: bumped each time a batch of replayed frames is applied. */
  replayBatches?: number
  images?: ClarifyImage[]
  annotations?: ReactAnnotation[]
  /** User turn: contexts explicitly picked with @. */
  references?: MessageReference[]
  /** Agent turn: what it asked the user through ask_question / ask_form. */
  questions?: ReactQuestion[]
  forms?: ReactForm[]
  /** User turn: failed | stopped when its reply did not complete. */
  status?: string
  startedAt?: string
  endedAt?: string
  createdAt?: string
}

export function emptyAgentTurn(id: string, streaming: boolean, startedAt?: string): SoloTurn {
  const turnId = id.startsWith('live:') && id !== 'live:pending' ? id.slice(5) : undefined
  return { id, turnId, role: 'agent', text: '', tools: [], steps: [], plan: [], streaming, startedAt }
}

/** Only a successful reply consumes the latest context command. A queued send
 * or an empty optimistic reply doesn't mean the next turn has started. */
export function compactStates(turns: readonly SoloTurn[]) {
  const states = new Map<string, CompactState>()
  let pending: string | undefined
  let legacy = false
  for (const turn of turns) {
    if (turn.contextCommand) {
      if (pending && legacy) states.set(pending, 'superseded')
      legacy = !turn.compaction
      const state = turn.compaction?.state ?? 'pending'
      if (turn.contextCommand === 'compact') states.set(turn.id, state)
      pending = turn.contextCommand === 'compact' && state === 'pending' ? turn.id : undefined
    } else if (pending && turn.role === 'agent' && !turn.status && !turn.error) {
      if (turn.finalized) {
        states.set(pending, legacy ? 'applied' : 'pending')
        pending = undefined
      } else if (turn.id.startsWith('live:') && (turn.execution || turn.steps.length)) {
        // The stream closes before the saved outcome arrives. Keep the current label until then.
        states.set(pending, 'active')
      }
    }
  }
  return states
}

function addMs(iso: string, ms?: number): string | undefined {
  const t = Date.parse(iso)
  if (!Number.isFinite(t) || !ms) return undefined
  return new Date(t - ms).toISOString()
}

/** Replies saved before #1475 kept at most this many frames and lost the rest. The server folds
 * them on read and flags them with eventsTruncated; an unfolded copy still has exactly this many. */
const LEGACY_EVENT_CAP = 6000

/** What full says after the text shown, with its own leading whitespace, comparing without whitespace; null when shown is not where full starts. */
export function textAfter(shown: string, full: string): string | null {
  let i = 0
  for (let j = 0; j < shown.length; j++) {
    if (/\s/.test(shown[j]!)) continue
    while (i < full.length && /\s/.test(full[i]!)) i++
    if (full[i] !== shown[j]) return null
    i++
  }
  const rest = full.slice(i)
  return rest.trim() ? rest.trimEnd() : ''
}

/** Rebuilds the transcript from persisted messages. */
export function turnsFromMessages(messages: SoloMessage[], label: ToolLabeler, toolFallback: string): SoloTurn[] {
  const out: SoloTurn[] = []
  for (const m of messages) {
    if (m.role === 'user') {
      out.push({
        id: `u:${m.id}`,
        role: 'user',
        text: m.content,
        tools: [],
        steps: [],
        plan: [],
        streaming: false,
        images: m.images?.length ? m.images : undefined,
        annotations: m.annotations,
        references: m.references?.length ? m.references : undefined,
        status: m.status || undefined,
        createdAt: m.createdAt,
      })
    } else if (m.role === 'system') {
      const contextCommand = m.status === 'context_new' ? 'new' : m.status === 'context_compact' ? 'compact' : undefined
      const compaction = contextCommand === 'compact' ? readCompaction(m.events?.[0], m.id) : undefined
      out.push({ id: `s:${m.id}`, role: 'system', text: m.content, contextCommand, compaction, tools: [], steps: [], plan: [], streaming: false, createdAt: m.createdAt })
    } else {
      const turn = emptyAgentTurn(`a:${m.id}`, false, m.execution?.startedAt || addMs(m.createdAt, m.durationMs))
      turn.turnId = m.turnId
      turn.endedAt = m.createdAt
      turn.createdAt = m.createdAt
      turn.files = m.files
      if (m.questions?.length) turn.questions = m.questions
      if (m.forms?.length) turn.forms = m.forms
      turn.execution = m.execution
      turn.usage = m.usage
      turn.usageByModel = m.usageByModel
      turn.durationMs = m.durationMs
      for (const ev of m.events ?? []) applyAcp(ev, turn, label, toolFallback)
      if (!turn.steps.length && m.content) {
        turn.text = m.content
        turn.steps.push({ kind: 'message', text: m.content })
      } else if (m.content && (m.eventsTruncated || m.events?.length === LEGACY_EVENT_CAP)) {
        // The saved content keeps the whole reply; show what the cut timeline lost.
        const rest = textAfter(turn.text, m.content)
        if (rest) {
          const last = turn.steps[turn.steps.length - 1]
          if (last?.kind === 'message') last.text = last.text.replace(/\s+$/, '') + rest
          else turn.steps.push({ kind: 'message', text: rest.trimStart() })
          turn.text = m.content
        }
      }
      if (m.status === 'ok' || m.status === 'failed' || m.status === 'stopped') turn.finalized = true
      if (m.status && m.status !== 'ok') turn.status = m.status
      if (m.error) turn.error = m.error
      out.push(turn)
    }
  }
  return out
}
