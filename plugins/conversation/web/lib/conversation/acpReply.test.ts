import { describe, expect, it } from 'vitest'
import { applyAcp, partsOf, type AcpReply } from './acpReply'

const label = (key: string) => (key === 'read_file' ? '读取文件' : '')
const chunk = (kind: string, text: string, messageId?: string) => ({ op: 'event', data: { type: 'session_update', update: { sessionUpdate: kind, messageId, content: { type: 'text', text } } } })
const update = (u: Record<string, unknown>) => ({ op: 'event', data: { type: 'session_update', update: u } })
const reply = (): AcpReply => ({ text: '', tools: [], plan: [] })
const fold = (turn: AcpReply, ...frames: unknown[]) => frames.forEach((f) => applyAcp(f, turn, label, 'Tool'))

describe('acpReply', () => {
  it('starts a new response after an operation failure even without message IDs', () => {
    const turn = reply()
    fold(turn, chunk('agent_message_chunk', 'Now.'), update({ sessionUpdate: 'tool_call', toolCallId: 't' }),
      { op: 'error', message: 'failed' }, chunk('agent_message_chunk', 'Done'))
    expect(turn.text).toBe('Now.\n\nDone')
    expect(partsOf(turn).map((p) => p.kind)).toEqual(['message', 'tool', 'message'])
  })

  it('only consumes event envelopes for live and saved output', () => {
    const turn = reply()
    const data = { type: 'session_update', update: { sessionUpdate: 'agent_message_chunk', content: [{ text: 'A' }, { parts: [{ text: 'B' }] }] } }
    fold(turn, data, { data }, { op: 'other', data }, { type: 'error_text', text: 'unframed' })
    expect(turn).toEqual(reply())
    fold(turn, { op: 'event', data })
    expect(turn.text).toBe('AB')
  })

  it('folds message, thought and tool frames in arrival order', () => {
    const turn = reply()
    fold(
      turn,
      chunk('agent_thought_chunk', 'think '),
      chunk('agent_thought_chunk', 'more'),
      { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'tool_call', toolCallId: 't1', title: 'run_shell', status: 'in_progress', rawInput: { command: 'ls -la', token: 'x' } } } },
      { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'tool_call_update', toolCallId: 't1', status: 'completed', rawOutput: { stdout: 'ok' } } } },
      chunk('agent_message_chunk', 'Hello'),
      chunk('agent_message_chunk', ' world'),
    )
    expect(turn.text).toBe('Hello world')
    expect(turn.thought).toBe('think more')
    expect(turn.tools).toHaveLength(1)
    expect(turn.tools[0]).toMatchObject({ id: 't1', title: 'Run Shell', status: 'completed', summary: 'ls -la', output: 'ok' })
    expect(turn.tools[0]!.input).toContain('****')
    expect(partsOf(turn).map((p) => p.kind)).toEqual(['thought', 'tool', 'message'])
    expect(partsOf(turn)[0]!.text).toBe('think more')
  })

  it('reads tool output from ACP tool call content and skips non-text blocks', () => {
    const turn = reply()
    fold(
      turn,
      update({ sessionUpdate: 'tool_call', toolCallId: 't', title: 'read_file', kind: 'read' }),
      update({
        sessionUpdate: 'tool_call_update',
        toolCallId: 't',
        status: 'completed',
        content: [{ type: 'content', content: { type: 'text', text: '42 passed' } }, { type: 'content', content: { type: 'image', data: 'binary' } }],
      }),
    )
    expect(turn.tools[0]).toMatchObject({ title: '读取文件', status: 'completed', output: '42 passed' })
  })

  it('separates distinct messages around tools and user steers', () => {
    const turn = reply()
    fold(
      turn,
      chunk('agent_message_chunk', 'Plan:\n', 'plan'),
      update({ sessionUpdate: 'tool_call', toolCallId: 't', title: 'x' }),
      chunk('agent_message_chunk', 'a'),
      update({ sessionUpdate: 'usage_update', used: 1 }),
      chunk('agent_message_chunk', 'b'),
      { op: 'event', data: { type: 'user_steer', text: 'one', createdAt: '2026-10-28T08:01:09.123456789Z' } },
      { op: 'event', data: { type: 'user_steer', text: 'two' } },
      { op: 'event', data: { type: 'user_steer', text: '  ' } },
      chunk('agent_message_chunk', 'done'),
    )
    expect(turn.text).toBe('Plan:\n\nab\n\ndone')
    expect(partsOf(turn)).toEqual([
      { kind: 'message', text: 'Plan:\n' },
      { kind: 'tool', title: 'X', status: 'pending', summary: undefined, input: undefined, output: undefined },
      { kind: 'message', text: 'ab' },
      { kind: 'steer', text: 'one', createdAt: '2026-10-28T08:01:09.123456789Z' },
      { kind: 'steer', text: 'two' },
      { kind: 'message', text: 'done' },
    ])
  })

  it('keeps different messages separate across a tool update', () => {
    const turn = reply()
    fold(
      turn,
      update({ sessionUpdate: 'tool_call', toolCallId: 'a', title: 'x', status: 'in_progress' }),
      chunk('agent_message_chunk', 'Working.', 'progress'),
      update({ sessionUpdate: 'tool_call_update', toolCallId: 'a', status: 'completed' }),
      chunk('agent_message_chunk', 'Done.', 'final'),
    )
    expect(turn.text).toBe('Working.\n\nDone.')
    expect(partsOf(turn).map((p) => p.text ?? p.kind)).toEqual(['tool', 'Working.', 'Done.'])
  })

  it('keeps provider diagnostics and partial output when the turn fails', () => {
    const turn = reply()
    fold(turn, chunk('agent_message_chunk', 'Partial reply'))
    for (const text of ['Quota exhausted', 'Check the selected model']) fold(turn, { op: 'event', data: { type: 'error_text', text } })
    fold(turn, { op: 'event', data: { type: 'prompt_done', stopReason: 'failed' } })
    expect(turn.status).toBe('failed')
    expect(turn.error).toBe('Quota exhausted\nCheck the selected model')
    expect(partsOf(turn)).toEqual([{ kind: 'message', text: 'Partial reply' }])
  })

  it('records context commands, plans and humanized tool titles', () => {
    const turn = reply()
    fold(
      turn,
      { op: 'event', data: { type: 'context_command', command: '/compact' } },
      update({ sessionUpdate: 'plan', entries: [{ content: 'step', status: 'in_progress' }, { title: '' }] }),
      update({ sessionUpdate: 'tool_call', toolCallId: 'a', title: '执行命令' }),
      update({ sessionUpdate: 'tool_call', toolCallId: 'b', title: 'tool_12345678' }),
      {},
      { type: 'other' },
    )
    expect(turn.contextCommand).toBe('compact')
    expect(turn.plan).toEqual([{ content: 'step', status: 'in_progress' }])
    expect(turn.tools.map((t) => t.title)).toEqual(['执行命令', 'Tool'])
    fold(turn, update({ sessionUpdate: 'plan', steps: 'bad' }))
    expect(turn.plan).toEqual([])
  })

  it('keeps command and path tool titles verbatim', () => {
    const turn = reply()
    const call = (id: string, title: string) => update({ sessionUpdate: 'tool_call', toolCallId: id, title, status: 'completed' })
    fold(turn, call('t1', "/bin/bash -lc 'gh pr view 1307 -R cocofhu/grasp'"), call('t2', '/tmp/grasp-1304/web/e2e/console.spec.ts'), call('t3', 'web-search'))
    expect(turn.tools.map((t) => t.title)).toEqual(["/bin/bash -lc 'gh pr view 1307 -R cocofhu/grasp'", '/tmp/grasp-1304/web/e2e/console.spec.ts', 'Web-Search'])
  })
})

describe('message boundaries', () => {
  it.each([undefined, 'reply'])('preserves exact Markdown across tool events (%s)', (id) => {
    for (const [left, right] of [['查看', '结果'], ['`git sta', 'tus`'], ['```go\nfmt.', 'Println()\n```'], ['[link](https://example.', 'org/check)']]) {
      const turn = reply()
      fold(turn, chunk('agent_message_chunk', left!, id),
        update({ sessionUpdate: 'tool_call', toolCallId: 'one', title: 'Read' }),
        update({ sessionUpdate: 'tool_call_update', toolCallId: 'one', status: 'in_progress' }),
        chunk('agent_message_chunk', right!, id))
      expect(turn.text).toBe(left! + right!)
      expect(partsOf(turn)).toMatchObject([{ kind: 'message', text: turn.text }, { kind: 'tool', status: 'in_progress' }])
    }
  })

  it('keeps explicit boundaries even when the same id is reused after a thought, steer or segment', () => {
    const turn = reply()
    const message = (text: string, id = 'b') => chunk('agent_message_chunk', text, id)
    fold(turn, message('one', 'a'), message('two'), chunk('agent_thought_chunk', 'think'), message('three'),
      { op: 'event', data: { type: 'user_steer', text: 'wait' } }, message('four'),
      { op: 'event', data: { type: 'turn_segment' } }, message('five'))
    expect(turn.text).toBe('one\n\ntwo\n\nthree\n\nfour\n\nfive')
  })
})
