import type { MessageReference, QueueSteerMark, SoloSession } from '@/lib/api/apiTypes'
import type { ClarifyImage, ReactAnnotation } from '@/lib/shared/types'
import type { SoloTurn } from './acpTurn'

export type SoloQueueItem = { id: string; clientMessageId?: string; text: string; images: ClarifyImage[]; annotations?: ReactAnnotation[]; references?: MessageReference[]; local?: boolean; awaitingDispatch?: boolean; steer?: QueueSteerMark }

export type LocalSend = {
  localId: string
  serverId?: string
  echoed?: boolean
  accepted?: { userMsgId?: string; sequence: number; admission?: 'queue' | 'scheduler' }
  possibleMatch?: boolean
  text: string
  images: ClarifyImage[]
  references: MessageReference[]
  annotations: ReactAnnotation[]
  started: boolean
}

// A readable page and a page verified against the subscription are different
// things. Only the first connection has a pre-handshake metadata baseline.
export function subscriptionHistory(initial: boolean, pending: Promise<unknown> | undefined, opening: SoloSession | null) {
  return {
    pending,
    fetchNow: !initial && !pending,
    needsRefresh: (current?: SoloSession) => !initial || !current ||
      current.updatedAt !== opening?.updatedAt || current.busy !== opening?.busy,
  }
}

export const sendKey = (send: LocalSend) => send.serverId || send.localId

function samePayload(send: LocalSend, item: SoloQueueItem): boolean {
  const refs = item.references || []
  if (refs.length && (refs.length !== send.references.length || refs.some((ref, i) => ref.target !== send.references[i]!.target))) return false
  const annotations = item.annotations || []
  if (annotations.length !== send.annotations.length || annotations.some((pick, i) => pick.selector !== send.annotations[i]?.selector || pick.url !== send.annotations[i]?.url)) return false
  return send.text === item.text && send.images.length === item.images.length && send.images.every((image, i) => {
    const other = item.images[i]!
    if (image.mimeType !== other.mimeType) return false
    if (image.name && other.name && image.name !== other.name) return false
    if (image.sizeBytes && other.sizeBytes && image.sizeBytes !== other.sizeBytes) return false
    const imageRef = image.ref || (image.data?.startsWith('blob:') ? image.data : '')
    const otherRef = other.ref || (other.data?.startsWith('blob:') ? other.data : '')
    if (imageRef && otherRef) return imageRef === otherRef
    if (!imageRef && !otherRef && image.data && other.data) return image.data === other.data
    // Inline uploads become opaque blob references on the server.
    return true
  })
}

// Text can be repeated by another viewer. Only servers without correlation
// IDs need the content fallback, and a passive read cannot confirm a lost POST.
export function matchSend(sends: LocalSend[], item: SoloQueueItem, source: 'history' | 'snapshot' | 'live', allowContentMatch: boolean) {
  const bound = sends.find(s => s.serverId === item.id || s.localId === item.id)
  if (bound) return bound
  if (item.clientMessageId) return sends.find(s => !s.serverId && s.localId === item.clientMessageId)
  const accepted = sends.find(s => !s.serverId && s.accepted?.userMsgId === item.id)
  if (accepted || !allowContentMatch) return accepted
  const legacy = sends.find(s => !s.serverId && !s.accepted?.userMsgId && samePayload(s, item))
  if (legacy && !legacy.accepted && source !== 'live') {
    legacy.possibleMatch = true
    return
  }
  return legacy
}

// Preserve the server's resolved references and the sender's inline preview.
function mergeUser(saved: SoloTurn, local: SoloTurn): SoloTurn {
  return {
    ...saved,
    images: local.images?.some(image => image.data && !image.data.startsWith('blob:')) ? local.images : saved.images ?? local.images,
    references: saved.references ?? local.references,
    annotations: saved.annotations ?? local.annotations,
  }
}

function savedReplyFor(turns: SoloTurn[], id: string) {
  return turns.find(row => row.id.startsWith('a:') && (row.turnId ? row.turnId === id : row.id === `a:reply:${id}`))
}

// Either HTTP or the socket can provide the identity after history has painted
// the same user row. Merge in place in transcript order, including early output.
export function bindTurnIdentity(turns: SoloTurn[], activeId: string, send: LocalSend) {
  const { localId, serverId } = send
  if (!serverId) return { turns, activeId }
  const user = turns.find(row => row.id === `u:${serverId}`)
  const local = turns.find(row => row.id === `u:${localId}`)
  if (!local && activeId !== localId) return { turns, activeId }
  const live = turns.find(row => row.id === `live:${serverId}`)
  const draft = turns.find(row => row.id === `live:${localId}`)
  const stream = live ?? (draft && { ...draft, id: `live:${serverId}`, turnId: serverId })
  // A mid-turn file delivery can persist a reply before the first queue
  // acknowledgement. Keep its position, folding it into the same stream.
  const reply = stream && savedReplyFor(turns, serverId)
  const next: SoloTurn[] = []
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
  items: SoloQueueItem[]
  active: string
  busy: boolean
  // Only receipts already returned when the queue was observed can be missing.
  through: number
}

export function mergeQueue(current: SoloQueueItem[], sends: LocalSend[], { items, active, busy, through }: QueueSnapshot) {
  const present = new Set(items.map(item => item.id))
  const pending = new Set<string>()
  const missing = new Set<string>()
  for (const send of sends) {
    if (!send.serverId) pending.add(send.localId)
    if (send.started || (busy && !active)) continue
    const receipt = send.accepted
    // A snapshot cannot retire a receipt that predates dispatch. New servers
    // expose a keyed status read for unbound sends. Keep the old queue
    // watermark only for servers without that contract.
    const id = send.serverId ?? (receipt && !receipt.admission && receipt.sequence <= through ? receipt.userMsgId : undefined)
    if (id && !present.has(id) && active !== id) missing.add(id)
  }
  return { items: [...items, ...current.filter(item => item.local && pending.has(item.id))], missing }
}

// A terminal delivery or a verified absence can retire an acknowledged
// placeholder after the corresponding history read. Never infer a withdrawal
// from one page of history or from a missing key in a partial response.
export function receiptResolved(row: SoloSession, key: string, workflow = false): boolean {
  if (!row.turnStates) {
    // A legacy Solo snapshot cannot see undispatched workflow replies.
    if (workflow && (!row.workflowPendingIds || row.workflowPendingIds.includes(key))) return false
    return row.busy === false && row.waiting === 0
  }
  switch (row.turnStates[key]) {
    case 'absent': case 'joined': case 'recorded': case 'succeeded': case 'stopped': case 'failed':
      return true
    default:
      return false
  }
}

function historyCoversLive(saved: SoloTurn | undefined, live: SoloTurn | undefined): boolean {
  if (!saved || saved.role !== 'agent') return false
  if (!live) return true
  const text = saved.text.trim()
  const shown = live.text.trim()
  // A legacy server can apply an old replay cursor to a new stream. Only
  // the same turn's finalized reply can fill in that missing prefix.
  if (!text.startsWith(shown) && !(saved.finalized && live.turnId && saved.turnId === live.turnId && text.endsWith(shown))) return false
  if (live.error && !(saved.error || '').includes(live.error)) return false
  if (live.status && live.status !== saved.status) return false
  const thoughts = (turn: SoloTurn) => turn.steps.flatMap((step) => step.kind === 'thought' ? [step.text] : []).join('')
  if (!thoughts(saved).startsWith(thoughts(live))) return false
  if (live.plan.length && !saved.plan.length) return false
  if (live.files?.some(file => !saved.files?.some(other => other.artifactId === file.artifactId && other.revision === file.revision))) return false
  return live.tools.every((tool) => saved.tools.some((other) => other.id === tool.id &&
    (!['completed', 'failed'].includes(tool.status) || other.status === tool.status) &&
    (!tool.input || (other.input || '').startsWith(tool.input)) &&
    (!tool.output || (other.output || '').startsWith(tool.output))))
}

// Interrupted turns can persist only an outcome, with none of the streamed
// text. A delivery without a final status never proves completion.
function interrupted(reply: SoloTurn | undefined, id: string): boolean {
  return !!reply?.finalized && (reply.status === 'stopped' || reply.status === 'failed') &&
    (reply.turnId ? reply.turnId === id : reply.id === `a:reply:${id}`)
}

export function completedStream(saved: SoloTurn[], live: SoloTurn | null) {
  if (!live?.turnId) return false
  const reply = savedReplyFor(saved, live.turnId)
  return interrupted(reply, live.turnId) || (!!reply?.finalized && historyCoversLive(reply, live))
}

// A local send can still be waiting behind another viewer. Its provisional
// ID never occurs in history, and an HTTP receipt alone does not prove it ran.
export function streamHistoryId(live: SoloTurn | null, sends: LocalSend[]): string {
  const id = live?.turnId
  if (!id) return ''
  const local = sends.find(send => send.localId === id)
  if (!local) return id
  return local.started ? local.accepted?.userMsgId ?? '' : ''
}

// A turn_done frame can clear the active ID just before disconnection.
// The sender retains its identity until the saved reply covers the stream.
export function interruptedStreamId(saved: SoloTurn[], live: SoloTurn | null, sends: LocalSend[], next: string): string {
  const pending = sends.find(send => send.started && send.serverId && send.serverId !== next)
  if (pending?.serverId) return pending.serverId
  const id = streamHistoryId(live, sends)
  return id !== next && !completedStream(saved, live) ? id : ''
}

function mergeReply(live: SoloTurn, saved: SoloTurn): SoloTurn {
  const result = { ...live }
  // A stopped or failed reply may store less than was streamed. Its outcome
  // still belongs to this turn, even when we keep the longer local timeline.
  if (live.turnId && interrupted(saved, live.turnId)) {
    result.finalized = true
    result.status = saved.status
    if (saved.error) result.error = saved.error
  }
  if (saved.files?.length) {
    const files = [...(live.files ?? [])]
    for (const file of saved.files) {
      if (!files.some(other => other.artifactId === file.artifactId && other.revision === file.revision)) files.push(file)
    }
    result.files = files
  }
  if (saved.questions?.length) result.questions = saved.questions
  if (saved.forms?.length) result.forms = saved.forms
  return result
}

// Use saved order first, then the order of active and optimistic turns.
// Replace a saved reply only with its own retained live stream.
function mergeTranscript(saved: SoloTurn[], visible: SoloTurn[], retained: Set<string>): SoloTurn[] {
  const existing = new Map(visible.map(row => [row.id, row]))
  const merged: SoloTurn[] = []
  const remaining = new Set(retained)
  for (let i = 0; i < saved.length; i++) {
    const row = saved[i]!
    const key = row.id.slice(2)
    if (row.role !== 'user' || !remaining.delete(key)) {
      merged.push(row)
      continue
    }
    const local = existing.get(row.id)
    merged.push(local ? mergeUser(row, local) : row)
    const live = existing.get(`live:${key}`)
    if (!live) continue
    const reply = saved[i + 1]
    if (reply?.role === 'agent') {
      merged.push(mergeReply(live, reply))
      i++
    } else merged.push(live)
  }
  for (const row of visible) {
    if (row.role === 'user' && remaining.has(row.id.slice(2))) merged.push(row)
    if (row.id.startsWith('live:') && remaining.has(row.id.slice(5))) merged.push(row)
  }
  return merged
}

// The optimistic reply is a rendering aid, not evidence of execution. A saved
// answer can retire it before the socket opens. Real streams keep their live
// row through the last frame even if the server has persisted the answer.
export function reconcileTranscript(saved: SoloTurn[], visible: SoloTurn[], sends: LocalSend[], active: string, confirmedActive: string) {
  const replies = new Map<string, SoloTurn | undefined>()
  const commands = new Set<string>()
  for (let i = 0; i < saved.length; i++) {
    const row = saved[i]!
    if (row.contextCommand) commands.add(row.id.slice(2))
    if (row.role === 'user') replies.set(row.id.slice(2), saved[i + 1])
  }
  const live = new Map(visible.filter(row => row.id.startsWith('live:')).map(row => [row.id.slice(5), row]))
  const current = live.get(active)
  const reply = replies.get(active)
  const placeholder = active !== confirmedActive && !current?.steps.length && !current?.text && !current?.tools.length &&
    !current?.plan.length && !current?.error && !current?.status &&
    (!current?.files?.length || historyCoversLive(reply, current))
  const deliveryOnly = reply?.files?.length && !reply.text && !reply.finalized
  const settled = commands.has(active) || (placeholder && reply?.role === 'agent' && !deliveryOnly)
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
  return { turns: mergeTranscript(saved, visible, retained), pending, settled }
}
