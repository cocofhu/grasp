import { bindSubagents, mergeSubagents, subagentsCovered } from './subagents'
import type { MessageReference, QueueSteerMark, Conversation } from '@/plugins/api/transport/apiTypes'
import type { ArtifactAttachment, ClarifyImage, ReactAnnotation } from '@/plugins/api/shared/types'
import type { ConversationTurn } from './acpTurn'

export type ConversationQueueItem = { id: string; sender?: string; clientMessageId?: string; text: string; images: ClarifyImage[]; annotations?: ReactAnnotation[]; references?: MessageReference[]; local?: boolean; steer?: QueueSteerMark }

export type LocalSend = {
  localId: string
  serverId?: string
  receiptId?: string
  images: ClarifyImage[]
  started: boolean
}

// A readable page and a page verified against the subscription are different
// things. Only the first connection has a pre-handshake metadata baseline.
export function subscriptionHistory(initial: boolean, pending: Promise<unknown> | undefined, opening: Conversation | null) {
  return {
    pending,
    fetchNow: !initial && !pending,
    needsRefresh: (current?: Conversation) => !initial || !current ||
      current.updatedAt !== opening?.updatedAt || current.busy !== opening?.busy,
  }
}

export const sendKey = (send: LocalSend) => send.serverId || send.localId

// The subscription head advertises the producer's position, not the viewer's.
// Only a delta for the current message can extend the latter. In-process ACP
// events have neither field and use the session stream's own replay cursor.
export function deltaPosition(live: ConversationTurn | null, frame: { userMsgId?: string; turnSeq?: number }) {
  const { userMsgId, turnSeq } = frame
  if (turnSeq === undefined && userMsgId === undefined) return live?.turnSeq ? 'skip' : 'apply'
  if (!live || !userMsgId || live.turnId !== userMsgId) return 'skip'
  if (turnSeq === undefined || !Number.isSafeInteger(turnSeq) || turnSeq < 1) return 'skip'
  const last = live.turnSeq ?? 0
  if (turnSeq <= last) return 'skip'
  return turnSeq === last + 1 ? 'apply' : 'gap'
}

// Two tabs can submit identical prompts. Only a client ID or the server ID
// in its receipt can establish which local submission owns a row.
export function matchSend(sends: LocalSend[], item: Pick<ConversationQueueItem, 'id' | 'clientMessageId'>) {
  const bound = sends.find(s => s.serverId === item.id)
  if (bound) return bound
  return sends.find(s => !s.serverId && (item.clientMessageId
    ? s.localId === item.clientMessageId
    : s.receiptId === item.id))
}

// Preserve the server's resolved references and the sender's inline preview.
function mergeUser(saved: ConversationTurn, local: ConversationTurn): ConversationTurn {
  return {
    ...saved,
    images: local.images?.some(image => image.data && !image.data.startsWith('blob:')) ? local.images : saved.images ?? local.images,
    references: saved.references ?? local.references,
    annotations: saved.annotations ?? local.annotations,
  }
}

function replyOwner(row: ConversationTurn, previous?: ConversationTurn) {
  if (!row.id.startsWith('a:')) return
  if (row.turnId) return row.turnId
  if (row.id.startsWith('a:reply:')) return row.id.slice('a:reply:'.length)
  if (previous?.role === 'user') return previous.id.slice(2)
}

export function savedReplyFor(turns: ConversationTurn[], id: string) {
  return turns.find(row => replyOwner(row) === id)
}

// Either HTTP or the socket can provide the identity after history has painted
// the same user row. Merge in place in transcript order, including early output.
export function bindTurnIdentity(turns: ConversationTurn[], activeId: string, send: LocalSend) {
  const { localId, serverId } = send
  if (!serverId) return { turns, activeId }
  const user = turns.find(row => row.id === `u:${serverId}`)
  const local = turns.find(row => row.id === `u:${localId}`)
  if (!local && activeId !== localId) return { turns, activeId }
  const live = turns.find(row => row.id === `live:${serverId}`)
  const draft = turns.find(row => row.id === `live:${localId}`)
  let stream = live ?? (draft && { ...draft, id: `live:${serverId}`, turnId: serverId })
  if (stream && draft?.subagents?.length) {
    const early = bindSubagents(draft.subagents, serverId)
    stream = { ...stream, subagentViewId: localId, subagents: live?.subagents ? mergeSubagents(early, live.subagents) : early }
  }
  // A mid-turn file delivery can persist a reply before the first queue
  // acknowledgement. Keep its position, folding it into the same stream.
  const reply = stream && savedReplyFor(turns, serverId)
  const next: ConversationTurn[] = []
  for (const row of turns) {
    if (row === user && local) next.push(mergeUser(row, local))
    else if (row === local) {
      if (!user) next.push({ ...row, id: `u:${serverId}` })
    } else if (row === reply && stream) next.push(mergeReply(stream, row))
    else if (row === live || row === draft) {
      if (!reply && stream && row === (live ?? draft)) next.push(stream)
    } else next.push(row)
  }
  return { turns: next, activeId: activeId === localId ? serverId : activeId }
}

type QueueSnapshot = {
  items: ConversationQueueItem[]
  active: string
  busy: boolean
}

export function mergeQueue(current: ConversationQueueItem[], sends: LocalSend[], { items, active, busy }: QueueSnapshot) {
  const present = new Set(items.map(item => item.id))
  const pending = new Set<string>()
  const missing = new Set<string>()
  for (const send of sends) {
    if (!send.serverId) pending.add(send.localId)
    if (send.started || (busy && !active)) continue
    // An unbound receipt can be missing from a queue snapshot taken before
    // dispatch. Only a keyed turn-state read can settle it.
    const id = send.serverId
    if (id && !present.has(id) && active !== id) missing.add(id)
  }
  return { items: [...items, ...current.filter(item => item.local && pending.has(item.id))], missing }
}

// A terminal delivery or a verified absence can retire an acknowledged
// placeholder after the corresponding history read. Never infer a withdrawal
// from one page of history or from a missing key in a partial response.
export function receiptResolved(row: Conversation, key: string): boolean {
  switch (row.turnStates?.[key]) {
    case 'absent': case 'joined': case 'recorded': case 'succeeded': case 'stopped': case 'failed':
      return true
    default:
      return false
  }
}

// A new operation may deliver the same revision again, even with the same
// caption. Only pre-delivery-ID frames use the original version identity.
export function hasDelivery(files: ArtifactAttachment[] | undefined, file: ArtifactAttachment) {
  return files?.some(other => file.deliveryId || other.deliveryId
    ? other.deliveryId === file.deliveryId
    : other.artifactId === file.artifactId && other.revision === file.revision) ?? false
}

function historyCoversLive(saved: ConversationTurn | undefined, live: ConversationTurn | undefined): boolean {
  if (!saved || saved.role !== 'agent') return false
  if (!live) return true
  if (live.files?.some(file => !hasDelivery(saved.files, file))) return false
  // A committed successful answer can differ from the transient narration.
  // Stopped or failed turns may only store an outcome, so preserve their text.
  if (live.turnSeq && saved.finalized && !saved.status && saved.turnId === live.turnId) return true
  // A stopped turn can persist just an outcome. Do not discard child
  // transcripts already received by this viewer when that happens.
  if (live.subagents?.length && !subagentsCovered(live.subagents, saved.subagents)) return false
  if (live.error && !(saved.error || '').includes(live.error)) return false
  if (live.status && live.status !== saved.status) return false
  return timelineCoversLive(saved, live)
}

function timelineCoversLive(saved: ConversationTurn, live: ConversationTurn) {
  const text = saved.text.trim()
  const shown = live.text.trim()
  // Only the same turn's finalized reply can fill in a missing prefix.
  if (!text.startsWith(shown) && !(saved.finalized && live.turnId && saved.turnId === live.turnId && text.endsWith(shown))) return false
  const thoughts = (turn: ConversationTurn) => turn.steps.flatMap((step) => step.kind === 'thought' ? [step.text] : []).join('')
  if (!thoughts(saved).startsWith(thoughts(live))) return false
  if (live.plan.length && !saved.plan.length) return false
  return live.tools.every((tool) => saved.tools.some((other) => other.id === tool.id &&
    (!['completed', 'failed'].includes(tool.status) || other.status === tool.status) &&
    (!tool.input || (other.input || '').startsWith(tool.input)) &&
    (!tool.output || (other.output || '').startsWith(tool.output))))
}

// Interrupted turns can persist only an outcome, with none of the streamed
// text. A delivery without a final status never proves completion.
function interrupted(reply: ConversationTurn | undefined, id: string): boolean {
  return !!reply?.finalized && (reply.status === 'stopped' || reply.status === 'failed') &&
    (reply.turnId ? reply.turnId === id : reply.id === `a:reply:${id}`)
}

export function completedStream(saved: ConversationTurn[], live: ConversationTurn | null) {
  if (!live?.turnId) return false
  const reply = savedReplyFor(saved, live.turnId)
  return interrupted(reply, live.turnId) || (!!reply?.finalized && historyCoversLive(reply, live))
}

// A local send can still be waiting behind another viewer. Its provisional
// ID never occurs in history, and an HTTP receipt alone does not prove it ran.
export function streamHistoryId(live: ConversationTurn | null, sends: LocalSend[]): string {
  const id = live?.turnId
  if (!id) return ''
  const local = sends.find(send => send.localId === id)
  if (!local) return id
  return local.started ? local.receiptId ?? '' : ''
}

// A turn_done frame can clear the active ID just before disconnection.
// The sender retains its identity until the saved reply covers the stream.
export function interruptedStreamId(saved: ConversationTurn[], live: ConversationTurn | null, sends: LocalSend[], next: string): string {
  const pending = sends.find(send => send.started && send.serverId && send.serverId !== next)
  if (pending?.serverId) return pending.serverId
  const id = streamHistoryId(live, sends)
  return id !== next && !completedStream(saved, live) ? id : ''
}

function mergeReply(live: ConversationTurn, saved: ConversationTurn): ConversationTurn {
  const result = { ...live }
  // A stopped or failed reply may store less than was streamed. Its outcome
  // still belongs to this turn, even when we keep the longer local timeline.
  if (live.turnId && interrupted(saved, live.turnId)) {
    // Missing child events can keep a live row even when history has a
    // more complete parent. Move its steps and tool indexes together, once
    // the stream has stopped accepting deltas.
    if (!live.streaming && live.subagents?.length && timelineCoversLive(saved, live)) {
      result.text = saved.text
      result.thought = saved.thought
      result.tools = saved.tools
      result.steps = saved.steps
      result.plan = saved.plan
      result.messageId = saved.messageId
      result.messageStep = saved.messageStep
    }
    result.finalized = true
    result.status = saved.status
    if (saved.error) result.error = saved.error
  }
  if (saved.files?.length) {
    // The saved reply has commit order, including earlier deliveries missed
    // while disconnected. A frame newer than the snapshot belongs at the end.
    const pending = live.files?.filter(file => !hasDelivery(saved.files, file)) ?? []
    result.files = [...saved.files, ...pending]
  }
  if (saved.subagents?.length) result.subagents = mergeSubagents(live.subagents, saved.subagents)
  if (saved.questions?.length) result.questions = saved.questions
  if (saved.forms?.length) result.forms = saved.forms
  return result
}

// Use saved order first, then the order of active and optimistic turns.
// Replace a saved reply only with its own retained live stream.
function mergeTranscript(saved: ConversationTurn[], visible: ConversationTurn[], retained: Set<string>, replies: Map<string, ConversationTurn>): ConversationTurn[] {
  const existing = new Map(visible.map(row => [row.id, row]))
  const merged: ConversationTurn[] = []
  const remaining = new Set(retained)
  for (let i = 0; i < saved.length; i++) {
    const row = saved[i]!
    const owner = replyOwner(row, saved[i - 1])
    if (owner && retained.has(owner)) {
      const live = existing.get(`live:${owner}`)
      if (live) {
        if (remaining.delete(owner)) {
          const user = existing.get(`u:${owner}`)
          if (user) merged.push(user)
        }
        merged.push(mergeReply(live, row))
        continue
      }
    }
    // A finalized row replaces its live counterpart, including on later
    // page refreshes. Only inherit the view identity of this exact reply.
    const previous = owner && (existing.get(`live:${owner}`) ?? existing.get(row.id))
    if (previous && previous.subagentViewId) {
      merged.push({ ...row, subagentViewId: previous.subagentViewId })
      continue
    }
    const key = row.id.slice(2)
    if (row.role !== 'user' || !remaining.delete(key)) {
      merged.push(row)
      continue
    }
    const local = existing.get(row.id)
    merged.push(local ? mergeUser(row, local) : row)
    const live = existing.get(`live:${key}`)
    if (live && !replies.has(key)) merged.push(live)
  }
  for (const row of visible) {
    if (row.role === 'user' && remaining.has(row.id.slice(2))) merged.push(row)
    if (row.id.startsWith('live:') && remaining.has(row.id.slice(5))) merged.push(row)
  }
  return merged
}

// The optimistic reply is a rendering aid, not evidence of execution. A saved
// answer can retire it before the socket opens. Numbered streams can also
// settle from an explicit final answer while the socket is catching up.
export function reconcileTranscript(saved: ConversationTurn[], visible: ConversationTurn[], sends: LocalSend[], active: string, confirmedActive: string) {
  const replies = new Map<string, ConversationTurn>()
  const commands = new Set<string>()
  for (let i = 0; i < saved.length; i++) {
    const row = saved[i]!
    if (row.contextCommand && row.compaction?.state !== 'running') commands.add(row.id.slice(2))
    const owner = replyOwner(row, saved[i - 1])
    if (owner) replies.set(owner, row)
  }
  const live = new Map(visible.filter(row => row.id.startsWith('live:')).map(row => [row.id.slice(5), row]))
  const current = live.get(active)
  const reply = replies.get(active)
  const placeholder = active !== confirmedActive && !current?.steps.length && !current?.text && !current?.tools.length &&
    !current?.plan.length && !current?.subagents?.length && !current?.error && !current?.status &&
    (!current?.files?.length || historyCoversLive(reply, current))
  const deliveryOnly = reply?.files?.length && !reply.text && !reply.finalized
  const committed = current?.turnSeq && reply?.finalized && !reply.status && reply.turnId === active && historyCoversLive(reply, current)
  const settled = commands.has(active) || !!committed || (placeholder && !!reply && !deliveryOnly)
  const retained = new Set<string>()
  if (active && !settled) retained.add(active)
  // A viewer may have joined mid-turn and have no local send of its own.
  for (const [id, stream] of live) {
    const savedReply = replies.get(id)
    if (interrupted(savedReply, id) && !historyCoversLive(savedReply, stream)) retained.add(id)
  }
  const pending = sends.filter(send => {
    const id = sendKey(send)
    // Keep the displayed output independently of a settled submission.
    if (commands.has(id) || (id !== active && interrupted(replies.get(id), id))) return false
    if (!retained.has(id) && historyCoversLive(replies.get(id), live.get(id))) return false
    retained.add(id)
    return true
  })
  return { turns: mergeTranscript(saved, visible, retained, replies), pending, settled }
}
