import { describe, expect, it } from 'vitest'
import { bindTurnIdentity, reconcileTranscript } from './conversationMessageSync'
import { applyAcp, partsOf } from './acpReply'
import { emptyAgentTurn, turnsFromMessages } from './acpTurn'
import { applySubagent, settleSubagents, subagentsFor } from './subagents'

const label = () => ''
const stamp = '2026-09-12T08:30:00.000Z'
const frame = (update: object) => ({ op: 'event', data: { type: 'session_update', update } })
const child = (fields: object) => frame({ sessionUpdate: 'subagent_update', subagent: { version: 1, id: 'thread', ...fields } })
const chunk = (text: string) => frame({ sessionUpdate: 'agent_message_chunk', content: { text } })

describe('subagent projections', () => {
  it('folds live and historical observations identically without splitting a parent link', () => {
    const live = emptyAgentTurn('live:parent', true)
    const events = [
      chunk('[preview](https://example.'),
      child({ name: 'Check', status: 'running', updatedAt: stamp, prompt: 'Verify assets' }),
      child({ toolId: 'request', toolTitle: 'Fetch', toolStatus: 'running', rawInput: 'private' }),
      child({ toolId: 'request', toolStatus: 'completed', toolOutput: '200 OK' }),
      child({ result: 'partial' }),
      child({ status: 'completed', result: 'final' }),
      child({ status: 'completed', result: 'final' }),
      chunk('org/)'),
    ]
    for (const ev of events) applyAcp(ev, live, label, 'Tool')
    const [saved] = turnsFromMessages([{
      id: 'reply:parent', sessionId: 'session', role: 'assistant', content: '', status: 'ok', events, createdAt: stamp,
    }], label, 'Tool')
    expect(partsOf(live)).toEqual([{ kind: 'message', text: '[preview](https://example.org/)' }])
    expect(live.tools).toEqual([])
    expect(saved!.subagents).toEqual(live.subagents)
    expect(live.subagents).toHaveLength(1)
    const row = live.subagents![0]!
    expect(row).toMatchObject({ name: 'Check', updatedAt: stamp, status: 'completed', summary: 'final' })
    expect(row.turns.map(turn => turn.text)).toEqual(['Verify assets', 'final'])
    expect(partsOf(row.turns[1]!)).toEqual([
      { kind: 'tool', title: 'Fetch', status: 'completed', output: '200 OK' },
      { kind: 'message', text: 'final' },
    ])
    expect(JSON.stringify(live)).not.toContain('private')
  })

  it('keeps repeated runs distinct and preserves known outcomes across stale updates', () => {
    const parent = emptyAgentTurn('live:request', true)
    const observe = (runId: string, status: string, result?: string) =>
      applySubagent(parent, { version: 1, id: 'shared', runId, status, result })
    observe('1', 'completed', 'old')
    observe('2', 'running', 'new')
    observe('1', 'running', 'late')
    observe('1', 'unknown')
    expect(parent.subagents?.map(a => a.status)).toEqual(['completed', 'running'])
    expect(parent.subagents?.[1]?.turns[0]?.streaming).toBe(true)
    settleSubagents(parent)
    expect(parent.subagents?.[1]?.turns[0]?.streaming).toBe(false)
    expect(subagentsFor([parent]).map(a => [a.status, a.summary])).toEqual([['unknown', 'new'], ['completed', 'old']])
    observe('2', 'cancelled')
    expect(parent.subagents?.[1]?.status).toBe('cancelled')
  })

  it('does not manufacture a child from generic tools, unknown versions or malformed identities', () => {
    const parent = emptyAgentTurn('live:parent', true)
    for (const data of [null, {}, { version: 2, id: 'id' }, { version: 1, id: ' ' }, { version: 1, id: 'x', runId: {} }]) {
      applySubagent(parent, data)
    }
    applyAcp(frame({ sessionUpdate: 'tool_call', title: 'Task', toolCallId: 't' }), parent, label, 'Tool')
    expect(parent.subagents).toBeUndefined()
    expect(parent.tools).toHaveLength(1)
    applyAcp(child({ status: 'idle', updatedAt: 'not-a-date', toolId: 'orphan', toolOutput: 'ignored' }), parent, label, 'Tool')
    expect(parent.subagents?.[0]).toMatchObject({ status: 'unknown', turns: [] })
    expect(parent.subagents?.[0]?.updatedAt).toBeUndefined()
  })

  it('retains child-only progress when a failed parent only saves its outcome', () => {
    const live = emptyAgentTurn('live:x', true)
    applyAcp(child({ status: 'running', result: 'Child output' }), live, label, 'Tool')
    const saved = { ...emptyAgentTurn('a:reply:x', false), turnId: 'x', status: 'failed', finalized: true }
    const placeholder = reconcileTranscript([saved], [live], [], 'x', '')
    expect(placeholder.settled).toBe(false)
    expect(placeholder.turns[0]?.streaming).toBe(true)
    live.streaming = false
    settleSubagents(live)
    const [merged] = reconcileTranscript([saved], [live], [], '', '').turns
    expect(merged).toMatchObject({ streaming: false, status: 'failed' })
    expect(merged!.subagents?.[0]).toMatchObject({ status: 'unknown', summary: 'Child output' })
  })

  it('binds an early child observation to the acknowledged parent and its nested turns', () => {
    const draft = emptyAgentTurn('live:local', true)
    const start = child({ runId: 'r', prompt: 'Inspect', toolId: 'tool', toolTitle: 'Read', status: 'running' })
    const end = child({ runId: 'r', result: 'Done', status: 'completed' })
    applyAcp(start, draft, label, 'Tool')
    const [bound] = bindTurnIdentity([draft], 'local', {
      localId: 'local', serverId: 'server', started: true, images: [],
    }).turns
    applyAcp(end, bound!, label, 'Tool')
    const [saved] = turnsFromMessages([{
      id: 'reply:server', turnId: 'server', sessionId: 's', role: 'assistant', status: 'ok', content: '',
      events: [start, end], createdAt: stamp,
    }], label, 'Tool')
    expect(bound!.subagents).toHaveLength(1)
    expect(bound!.subagents).toEqual(saved!.subagents)
    expect(bound!.subagents![0]!.turns.map(turn => turn.text)).toEqual(['Inspect', 'Done'])
  })

  it.each(['saved', 'live', 'truncated'] as const)('recovers the complete child from %s history on interruption', source => {
    const live = { ...emptyAgentTurn('live:x', false), turnId: 'x', text: 'Parent text' }
    const saved = { ...emptyAgentTurn('a:reply:x', false), turnId: 'x', status: 'stopped', finalized: true }
    const full = child({ status: 'completed', result: 'Final answer', toolId: 't', toolTitle: 'Lookup',
      toolStatus: 'completed', toolOutput: 'long output' })
    const partial = child({ status: 'unknown', toolId: 't', toolTitle: 'Lookup', toolStatus: 'running' })
    const shorter = child({ status: 'completed', result: 'Final', toolId: 't', toolTitle: 'Lookup',
      toolStatus: 'completed', toolOutput: 'long' })
    applyAcp(source === 'saved' ? partial : full, live, label, 'Tool')
    applyAcp(source === 'truncated' ? shorter : source === 'live' ? partial : full, saved, label, 'Tool')
    const [reply] = reconcileTranscript([saved], [live], [], '', '').turns
    expect(reply).toMatchObject({ text: 'Parent text', status: 'stopped' })
    const agent = reply!.subagents![0]!
    expect(agent).toMatchObject({ status: 'completed', summary: 'Final answer' })
    expect(partsOf(agent.turns[0]!)).toEqual([
      { kind: 'tool', title: 'Lookup', status: 'completed', output: 'long output' },
      { kind: 'message', text: 'Final answer' },
    ])
  })

  it('keeps a final-only report bare and does not infer success from the parent ending', () => {
    const events = [child({ status: 'running', result: 'Last visible message' })]
    const [parent] = turnsFromMessages([{
      id: 'reply:x', turnId: 'x', sessionId: 's', role: 'assistant', status: 'ok', content: 'Parent', events, createdAt: stamp,
    }], label, 'Tool')
    expect(parent!.text).toBe('Parent')
    const row = parent!.subagents![0]!
    expect(row.status).toBe('unknown')
    expect(row.turns).toHaveLength(1)
    expect(row.turns[0]).toMatchObject({ role: 'agent', text: 'Last visible message', streaming: false })
  })
})
