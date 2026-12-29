import type { ConversationTurn } from './acpTurn'
import type { AcpReply } from './acpReply'

type Status = 'running' | 'completed' | 'failed' | 'cancelled' | 'unknown'

/** Read-only projections, scoped to one parent reply. Keys never address a Grasp session. */
export type Subagent = {
  key: string
  id: string
  runId?: string
  name: string
  status: Status
  summary: string
  turns: ConversationTurn[]
  updatedAt?: string
}

function taskKey(owner: string, id: string, runId = '') {
  return JSON.stringify([owner, id, runId])
}

export function bindSubagents(children: Subagent[], owner: string): Subagent[] {
  return children.map(child => {
    const key = taskKey(owner, child.id, child.runId)
    const turns = child.turns.map(turn => ({ ...turn, id: (turn.role === 'user' ? 'u:' : 'a:') + key }))
    return { ...child, key, turns }
  })
}

function identifier(value: unknown): value is string {
  return typeof value === 'string' && !!value && value.length <= 256 && !/[\s\p{Cc}]/u.test(value)
}

function text(value: unknown, limit: number): string {
  return typeof value === 'string' ? value.slice(0, limit) : ''
}

function statusOf(value: unknown): Status | undefined {
  switch (value) {
    case 'running': case 'completed': case 'failed': case 'cancelled': case 'unknown': return value
    default: return undefined
  }
}

function terminal(status: string) {
  return status === 'completed' || status === 'failed' || status === 'cancelled'
}

function message(id: string, role: 'user' | 'agent', createdAt?: string): ConversationTurn {
  return { id, role, text: '', tools: [], steps: [], plan: [], streaming: false, createdAt }
}

type Observation = Record<string, unknown>

function updateTool(reply: ConversationTurn, event: Observation) {
  if (!identifier(event.toolId)) return
  const title = text(event.toolTitle, 257)
  let tool = reply.tools.find(item => item.id === event.toolId)
  if (!tool) {
    if (!title) return
    tool = { id: event.toolId, title, status: 'unknown' }
    // Results are snapshots of the final answer. Late tool details stay above it.
    reply.steps.splice(reply.tools.length, 0, { kind: 'tool', tool: reply.tools.length })
    reply.tools.push(tool)
  }
  const next = statusOf(event.toolStatus)
  if (next && !terminal(tool.status)) tool.status = next
  if (title) tool.title = title
  const output = text(event.toolOutput, 2049)
  if (output) tool.output = output
}

function project(agent: Subagent, event: Observation) {
  const prompt = text(event.prompt, 2049)
  if (prompt && agent.turns[0]?.role !== 'user') {
    agent.turns.unshift({ ...message('u:' + agent.key, 'user', agent.updatedAt), text: prompt })
  }
  const result = text(event.result, 16385)
  const last = agent.turns.at(-1)
  const reply = last?.role === 'agent' ? last : message('a:' + agent.key, 'agent', agent.updatedAt)
  updateTool(reply, event)
  if (result) {
    reply.text = result
    reply.steps[reply.tools.length] = { kind: 'message', text: result }
  }
  if (reply.steps.length && reply !== agent.turns.at(-1)) agent.turns.push(reply)
  reply.streaming = agent.status === 'running'
  agent.summary = (reply.text || prompt || reply.tools.at(-1)?.title || agent.summary).slice(0, 200)
}

// The stream cursor orders updates and filters replayed positions before this
// fold. Wall time is display metadata only, and may drift across workers.
export function applySubagent(parent: AcpReply & { turnId?: string; id?: string }, raw: unknown) {
  if (!raw || typeof raw !== 'object') return
  const event = raw as Observation
  if (event.version !== 1 || !identifier(event.id) || (event.runId !== undefined && !identifier(event.runId))) return
  const owner = parent.turnId || parent.id?.replace(/^(live:|a:reply:)/, '')
  if (!owner) return
  const runId = typeof event.runId === 'string' ? event.runId : ''
  const key = taskKey(owner, event.id, runId)
  const status = statusOf(event.status)
  const rows = parent.subagents ??= []
  let agent = rows.find(row => row.key === key)
  if (!agent) {
    agent = { key, id: event.id, runId, name: '', summary: '', status: 'unknown', turns: [] }
    rows.push(agent)
  }
  if (terminal(agent.status) && status && status !== agent.status) return
  if (status) agent.status = status
  const at = text(event.updatedAt, 40)
  if (at && Number.isFinite(Date.parse(at))) agent.updatedAt = at
  agent.name = text(event.name, 257) || agent.name
  project(agent, event)
}

/** End of a parent turn alone is not proof the child succeeded. */
export function settleSubagents(parent: AcpReply) {
  for (const agent of parent.subagents ?? []) {
    if (agent.status !== 'running') continue
    agent.status = 'unknown'
    const last = agent.turns.at(-1)
    if (last) last.streaming = false
  }
}

export function subagentsFor(turns: readonly Pick<ConversationTurn, 'subagents'>[]): Subagent[] {
  return turns.flatMap(turn => turn.subagents ?? []).reverse()
}

// Interrupted replies can have a complete child report but no parent text,
// or the reverse. Compare evidence by child/run and tool ID, never by count.
export function subagentsCovered(live: Subagent[], saved: Subagent[] = []) {
  const byKey = new Map(saved.map(agent => [agent.key, agent]))
  return live.every(row => {
    const copy = byKey.get(row.key)
    if (!copy || (terminal(row.status) && copy.status !== row.status)) return false
    return row.turns.every(turn => {
      const other = copy.turns.find(item => item.id === turn.id)
      if (!other || other.text.length < turn.text.length) return false
      return turn.tools.every(tool => other.tools.some(t => t.id === tool.id &&
        (!terminal(tool.status) || t.status === tool.status) && (t.output?.length ?? 0) >= (tool.output?.length ?? 0)))
    })
  })
}

function mergeChild(current: Subagent, saved: Subagent): Subagent {
  const preferSaved = terminal(saved.status) || current.status === 'unknown'
  const [newer, earlier] = preferSaved ? [saved, current] : [current, saved]
  const next = { ...newer, name: newer.name || earlier.name, turns: [] as ConversationTurn[] }
  const prompt = newer.turns.find(t => t.role === 'user') ?? earlier.turns.find(t => t.role === 'user')
  if (prompt) next.turns.push(prompt)
  const first = earlier.turns.find(t => t.role === 'agent')
  const last = newer.turns.find(t => t.role === 'agent')
  const tools = new Map(first?.tools.map(tool => [tool.id, tool]))
  for (const tool of last?.tools ?? []) {
    const prev = tools.get(tool.id)
    if (prev && terminal(prev.status) && !terminal(tool.status)) continue
    const longer = prev?.status === tool.status && prev.output?.startsWith(tool.output || '')
    tools.set(tool.id, { ...tool, output: longer ? prev.output : tool.output || prev?.output })
  }
  const result = last?.text || ''
  const keepLonger = first?.text.startsWith(result) && earlier.status === newer.status
  const answer = (keepLonger || !result ? first?.text : result) || ''
  if (tools.size || answer) {
    const reply = message('a:' + next.key, 'agent', last?.createdAt || first?.createdAt)
    reply.tools = [...tools.values()]
    reply.steps = reply.tools.map((_, tool) => ({ kind: 'tool', tool }))
    reply.text = answer
    if (answer) reply.steps.push({ kind: 'message', text: answer })
    reply.streaming = next.status === 'running'
    next.turns.push(reply)
    next.summary = (answer || reply.tools.at(-1)?.title || next.summary).slice(0, 200)
  }
  return next
}

export function mergeSubagents(live: Subagent[] = [], saved: Subagent[]) {
  const rows = new Map(saved.map(agent => [agent.key, agent]))
  for (const current of live) {
    const other = rows.get(current.key)
    rows.set(current.key, other ? mergeChild(current, other) : current)
  }
  return [...rows.values()]
}
