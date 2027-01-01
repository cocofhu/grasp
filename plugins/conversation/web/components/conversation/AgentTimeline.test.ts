// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import type { AgentPart } from '@/plugins/api/shared/types'
import { applyAcp, partsOf } from '../../lib/conversation/acpReply'
import { emptyAgentTurn, turnsFromMessages } from '../../lib/conversation/acpTurn'
import AgentTimeline from './AgentTimeline.vue'

const parts: AgentPart[] = [
  { kind: 'thought', text: 'plan it' },
  { kind: 'tool', title: 'Shell', status: 'completed', summary: 'ls' },
  { kind: 'tool', title: 'Read', status: 'completed' },
  { kind: 'message', text: 'first **bold**' },
  { kind: 'tool', title: 'Write', status: 'running' },
  { kind: 'message', text: 'second' },
]

function mountTimeline(props: Record<string, unknown>, slots: Record<string, string> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })
  return mount(AgentTimeline, { props: { parts, ...props }, slots, global: { plugins: [i18n], stubs: { Icon: true } } })
}

const order = (w: ReturnType<typeof mountTimeline>) =>
  Array.from(w.find('[data-testid="agent-timeline"]').element.children).map((el) => el.getAttribute('data-testid'))

const startedAt = '2026-10-20T00:00:00.000Z'
const endedAt = '2026-10-20T00:03:34.000Z'

describe('AgentTimeline', () => {
  it('copies the final answer of a folded reply, or every message of an unfolded one', () => {
    const folded = mountTimeline({ completed: true, startedAt, endedAt })
    expect(folded.find('[data-testid="chat-message-meta"] [data-testid="chat-message-copy"]').exists()).toBe(true)
    expect(folded.findComponent({ name: 'ChatCopyButton' }).props('text')).toBe('second')
    const plain = mountTimeline({ completed: true, parts: [{ kind: 'message', text: ' only answer ' }] })
    expect(plain.findComponent({ name: 'ChatCopyButton' }).props('text')).toBe('only answer')
    const live = mountTimeline({ streaming: true })
    expect(live.find('[data-testid="chat-message-copy"]').exists()).toBe(false)
    folded.unmount(); plain.unmount(); live.unmount()
  })

  it('renders steps in arrival order with consecutive tools folded', async () => {
    const w = mountTimeline({ completed: true, startedAt, endedAt })
    expect(order(w)).toEqual(['agent-timeline-elapsed', 'agent-timeline-rule', 'agent-timeline-message', 'chat-message-meta'])
    expect(w.get('[data-testid="agent-timeline-elapsed"]').text()).toContain('用时 3m 34s')
    expect(w.get('[data-testid="agent-timeline-elapsed"]').text()).not.toContain('使用了')
    expect(w.find('[data-testid="agent-timeline-thought"]').exists()).toBe(false)
    expect(w.findAll('[data-testid="agent-timeline-message"]').map((m) => m.text())).toEqual(['second'])
    await w.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    const work = w.get('[data-testid="agent-timeline-work"]')
    expect(Array.from(work.element.children).map((el) => el.getAttribute('data-testid'))).toEqual([
      'agent-timeline-thought', 'agent-tool-group', 'agent-timeline-message', 'agent-tool-group',
    ])
    expect(work.findAll('[data-testid="agent-tool-group"]')[0]!.findAll('[data-testid="agent-tool-row"]').map((r) => r.text())).toEqual(['ls', '读取文件'])
    const msgs = w.findAll('[data-testid="agent-timeline-message"]')
    expect(msgs[0]!.html()).toContain('<strong>bold</strong>')
    expect(msgs.map((m) => m.text())).toEqual(['first bold', 'second'])
    expect(w.find('[data-testid="stream-md"]').exists()).toBe(false)
    expect(w.text()).not.toContain('已完成')
    const thought = work.get('[data-testid="agent-timeline-thought"]')
    expect(thought.element.tagName).toBe('DETAILS')
    expect((thought.element as HTMLDetailsElement).open).toBe(false)
    expect(thought.get('summary').text()).toBe('已思考')
  })

  it('folds a thought to its headline and keeps the live one in a pinned window', async () => {
    const thoughts: AgentPart[] = [
      { kind: 'thought', text: '**Checking merge rules** read mcp_merge.go first\n\nthen the tests' },
      { kind: 'message', text: 'note' },
      { kind: 'thought', text: 'still weighing it' },
    ]
    const w = mountTimeline({ parts: thoughts, streaming: true })
    const [done, live] = w.findAll('[data-testid="agent-timeline-thought"]')
    expect(done!.get('[data-testid="agent-thought-label"]').text()).toBe('Checking merge rules')
    expect(done!.find('[data-testid="agent-thought-preview"]').exists()).toBe(false)
    expect(done!.get('icon-stub.agent-thought-icon').attributes('name')).toBe('brain')
    expect(done!.find('.agent-thought-head').exists()).toBe(false)
    expect(done!.get('.agent-thought-body').text()).toBe('read mcp_merge.go firstthen the tests')
    const plain = live!
    expect(plain.get('[data-testid="agent-thought-label"]').text()).toBe('思考过程')
    expect(done!.get('.agent-thought-body').classes()).not.toContain('agent-thought-body--live')
    expect(live!.get('[data-testid="thought-summary-state"]').attributes('data-state')).toBe('streaming')
    expect(live!.get('[data-testid="thinking-sheen"]').text()).toBe('思考过程')
    expect(live!.find('[data-testid="thinking-lamp"]').exists()).toBe(false)
    expect(live!.find('[data-testid="agent-thought-preview"]').exists()).toBe(false)
    expect(live!.get('.agent-thought-body').classes()).toContain('agent-thought-body--live')

    await w.setProps({ parts: [...thoughts.slice(0, 2), { kind: 'thought', text: '**Answering t' }] })
    expect(w.findAll('[data-testid="agent-thought-label"]')[1]!.text()).toBe('Answering t')
    expect(w.findAll('.agent-thought-body')[1]!.text()).not.toContain('**')
    await w.setProps({ parts: thoughts })

    await w.setProps({ quietThought: true })
    expect(w.findAll('[data-testid="thought-summary-state"]')[1]!.attributes('data-state')).toBe('idle')
    expect(w.find('[data-testid="thinking-sheen"]').exists()).toBe(false)

    await w.setProps({ streaming: false, interrupted: true, quietThought: false })
    expect(w.get('[data-testid="agent-timeline-elapsed-status"]').text()).toBe('已中断')
    w.unmount()
  })

  it('keeps each steer timestamp through live events and history replay, including old untimed events', async () => {
    const times = ['2026-10-20T00:01:08.123456789Z', '2026-10-20T00:02:10Z']
    const events = [
      { op: 'event', data: { type: 'user_steer', text: 'first', createdAt: times[0] } },
      { op: 'event', data: { type: 'user_steer', text: 'legacy' } },
      { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: 'done' } } } },
      { op: 'event', data: { type: 'user_steer', text: 'last', createdAt: times[1] } },
    ]
    const live = emptyAgentTurn('live:one', true)
    for (const event of events) applyAcp(event, live, () => '', 'Tool')
    const w = mountTimeline({ streaming: true, parts: partsOf(live), startedAt })
    const stamps = () => w.findAll('[data-testid="agent-timeline-steer"]').map(row => row.element.querySelector('time')?.dateTime)
    expect(stamps()).toEqual([times[0], undefined, times[1]])
    const [saved] = turnsFromMessages([{ role: 'assistant', sessionId: 's', id: 'one', status: 'ok', content: 'done', events, createdAt: endedAt }], () => '', 'Tool')
    await w.setProps({ streaming: false, completed: true, endedAt, parts: partsOf(saved!) })
    expect(stamps()).toEqual([times[0], undefined, times[1]])
    w.unmount()
  })

  it('shows steers inline while streaming and keeps them outside the fold once settled', () => {
    const steered: AgentPart[] = [
      { kind: 'message', text: 'working' },
      { kind: 'steer', text: 'also add tests' },
      { kind: 'message', text: 'done with tests' },
    ]
    const live = mountTimeline({ parts: steered, streaming: true })
    expect(order(live)).toEqual(['agent-timeline-message', 'agent-timeline-steer', 'agent-timeline-message'])
    expect(live.get('[data-testid="agent-timeline-steer"]').text()).toBe('引导also add tests')

    const settled = mountTimeline({ parts: steered, completed: true, startedAt, endedAt })
    expect(order(settled)).toEqual(['agent-timeline-steer', 'agent-timeline-elapsed', 'agent-timeline-rule', 'agent-timeline-message', 'chat-message-meta'])
    expect(settled.findAll('[data-testid="agent-timeline-message"]').map((m) => m.text())).toEqual(['done with tests'])

    const late = mountTimeline({ parts: [{ kind: 'message', text: 'done' }, { kind: 'steer', text: 'also fix X' }], completed: true, startedAt, endedAt })
    expect(order(late).filter((id) => id !== 'chat-message-meta')).toEqual(['agent-timeline-elapsed', 'agent-timeline-rule', 'agent-timeline-message', 'agent-timeline-steer'])
  })

  it('streams only the last message and keeps the caret on it', () => {
    const w = mountTimeline({ streaming: true, messageTestId: 'm' }, { caret: '<i data-testid="caret" />' })
    const msgs = w.findAll('[data-testid="m"]')
    expect(msgs).toHaveLength(2)
    expect(msgs[0]!.find('[data-testid="caret"]').exists()).toBe(false)
    expect(msgs[1]!.find('[data-testid="caret"]').exists()).toBe(true)
    expect(w.findAll('[data-testid="stream-md"]')).toHaveLength(1)
    expect(msgs[1]!.find('[data-testid="stream-md"]').text()).toContain('second')
    expect(w.findAll('[data-testid="agent-tool-group"]')[1]!.attributes('data-state')).toBe('running')
  })

  it('reveals the message being written gradually and shows it whole once the turn ends', async () => {
    vi.stubEnv('VITEST', '')
    vi.useFakeTimers({ toFake: ['setTimeout', 'requestAnimationFrame', 'cancelAnimationFrame'] })
    try {
      const w = mountTimeline({ streaming: true, parts: [{ kind: 'message', text: 'x' }] })
      const shown = () => w.find('[data-testid="agent-timeline-message"]').text().length
      const text = 'x'.repeat(200)
      await w.setProps({ parts: [{ kind: 'message', text }] })
      await vi.advanceTimersByTimeAsync(100)
      expect(shown()).toBeGreaterThan(1)
      expect(shown()).toBeLessThan(text.length)
      await w.setProps({ streaming: false, completed: true })
      expect(shown()).toBe(text.length)
    } finally {
      vi.useRealTimers()
      vi.unstubAllEnvs()
    }
  })

  it('shows text already written at mount whole and only types out what arrives after', async () => {
    vi.stubEnv('VITEST', '')
    vi.useFakeTimers({ toFake: ['setTimeout', 'requestAnimationFrame', 'cancelAnimationFrame'] })
    try {
      const text = 'x'.repeat(20_000)
      const w = mountTimeline({ streaming: true, parts: [{ kind: 'message', text }] })
      const shown = () => w.find('[data-testid="agent-timeline-message"]').text().length
      await vi.advanceTimersByTimeAsync(20)
      expect(shown()).toBe(text.length)
      await w.setProps({ parts: [{ kind: 'message', text: text + 'y'.repeat(20_000) }] })
      await vi.advanceTimersByTimeAsync(100)
      expect(shown()).toBeGreaterThan(40_000 - 500)
      expect(shown()).toBeLessThan(40_000)
    } finally {
      vi.useRealTimers()
      vi.unstubAllEnvs()
    }
  })

  it('shows a replay batch whole, including a short new step, and types out live chunks after it', async () => {
    vi.stubEnv('VITEST', '')
    vi.useFakeTimers({ toFake: ['setTimeout', 'requestAnimationFrame', 'cancelAnimationFrame'] })
    try {
      const w = mountTimeline({ streaming: true, parts: [{ kind: 'message', text: 'x' }] })
      const shown = () => w.findAll('[data-testid="agent-timeline-message"]').at(-1)!.text().length
      const tail = 'y'.repeat(200)
      await w.setProps({ replayBatches: 1, parts: [{ kind: 'message', text: 'x'.repeat(5000) }, { kind: 'tool', title: 'Run' }, { kind: 'message', text: tail }] })
      await vi.advanceTimersByTimeAsync(20)
      expect(shown()).toBe(tail.length)
      await w.setProps({ parts: [{ kind: 'message', text: 'x'.repeat(5000) }, { kind: 'tool', title: 'Run' }, { kind: 'message', text: tail + 'z'.repeat(200) }] })
      await vi.advanceTimersByTimeAsync(100)
      expect(shown()).toBeGreaterThan(tail.length)
      expect(shown()).toBeLessThan(tail.length + 200)
    } finally {
      vi.useRealTimers()
      vi.unstubAllEnvs()
    }
  })

  it('keeps the thought being written open and closes it when the next step lands', async () => {
    const w = mountTimeline({ streaming: true, parts: [{ kind: 'thought', text: 'hmm' }] })
    const details = () => w.find('[data-testid="agent-timeline-thought"]').element as HTMLDetailsElement
    expect(details().open).toBe(true)
    await w.find('[data-testid="agent-timeline-thought"]').trigger('toggle')
    await w.setProps({ parts: [{ kind: 'thought', text: 'hmm' }, { kind: 'message', text: 'ok' }] })
    expect(details().open).toBe(false)
  })

  it('remembers a reply the user opened', async () => {
    const w = mountTimeline({ completed: true, startedAt, endedAt })
    await w.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(true)
    await w.setProps({
      completed: true,
      startedAt,
      endedAt,
      parts: [...parts, { kind: 'tool', title: 'Grep', status: 'completed' }, { kind: 'message', text: 'third' }],
    })
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(true)
    expect(w.findAll('[data-testid="agent-timeline-message"]').at(-1)!.text()).toBe('third')
    await w.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(false)
    await w.setProps({ completed: true })
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(false)
  })

  it.each(['ordered', 'legacy'])('collapses completed %s process on load and after a new streamed turn', async kind => {
    const reply = kind === 'ordered'
      ? { parts: [{ kind: 'thought', text: 'Recorded thought' }, { kind: 'tool', title: 'Read', status: 'completed' }, { kind: 'message', text: 'Final answer' }] }
      : { parts: [], thought: 'Recorded thought', tools: [{ title: 'Read', status: 'completed' }], text: 'Final answer' }
    const w = mountTimeline({ ...reply, completed: true, startedAt, endedAt })
    const fold = () => w.get('[data-testid="agent-timeline-elapsed"]')
    expect(fold().attributes('aria-expanded')).toBe('false')
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(false)
    expect(w.get('[data-testid="agent-timeline-message"]').text()).toBe('Final answer')
    await fold().trigger('click')
    expect(w.get('[data-testid="agent-timeline-work"]').text()).toContain('Recorded thought')
    await w.get('[data-testid="agent-timeline-thought"] summary').trigger('click')
    expect((w.get('[data-testid="agent-timeline-thought"]').element as HTMLDetailsElement).open).toBe(true)
    await w.setProps({ streaming: true, completed: false })
    expect(w.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(false)
    await w.setProps({ streaming: false, completed: true })
    expect(fold().attributes('aria-expanded')).toBe('false')
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(false)
    expect(w.get('[data-testid="agent-timeline-message"]').text()).toBe('Final answer')
    await fold().trigger('click')
    expect((w.get('[data-testid="agent-timeline-thought"]').element as HTMLDetailsElement).open).toBe(false)
    await w.setProps({ metadata: { durationMs: 500 } })
    expect(fold().attributes('aria-expanded')).toBe('true')
    await fold().trigger('click')
    expect(fold().attributes('aria-expanded')).toBe('false')
    w.unmount()
  })

  // plan coverage: g2.2 — timeline parts render thought and message in full.
  it('renders long thought and message without a truncated suffix (g2.2)', async () => {
    const longThought = `${'思'.repeat(3000)}思考结尾END`
    const longMessage = `${'回'.repeat(3000)}结尾标记END`
    expect(new TextEncoder().encode(longThought).length).toBeGreaterThan(8000)
    expect(new TextEncoder().encode(longMessage).length).toBeGreaterThan(8000)
    const w = mountTimeline({
      completed: true,
      startedAt,
      endedAt,
      parts: [
        { kind: 'thought', text: longThought },
        { kind: 'message', text: longMessage },
      ],
    })
    await w.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    await w.get('[data-testid="agent-timeline-thought"] summary').trigger('click')
    const thought = w.get('[data-testid="agent-timeline-thought"] .agent-thought-body')
    expect(thought.text()).toBe(longThought)
    expect(thought.text()).not.toContain('…(truncated)')
    expect(thought.text()).not.toContain('...(truncated)')
    const message = w.get('[data-testid="agent-timeline-message"]')
    expect(message.text()).toBe(longMessage)
    expect(message.text()).not.toContain('…(truncated)')
    expect(message.text()).not.toContain('...(truncated)')
  })

  it('keeps script text in assistant markdown and still renders bold and code', () => {
    const text = '说明如下：<script>关键步骤</script>\n\n**加粗**\n\n```js\nconst x = 1\n```'
    const w = mountTimeline({
      completed: true,
      parts: [{ kind: 'message', text }],
    })
    const message = w.get('[data-testid="agent-timeline-message"]')
    expect(message.text()).toContain('说明如下：')
    expect(message.text()).toContain('关键步骤')
    expect(message.text()).toContain('<script>')
    expect(message.find('strong').text()).toBe('加粗')
    expect(message.find('code').text()).toContain('const x = 1')
    expect(message.element.querySelector('script')).toBeNull()
  })

  it('shows script text while the assistant message is still streaming', () => {
    const w = mountTimeline({
      streaming: true,
      parts: [{ kind: 'message', text: '说明如下：<script>关键步骤</script>\n\n**加粗**' }],
    })
    const message = w.get('[data-testid="agent-timeline-message"]')
    expect(message.find('[data-testid="stream-md"]').exists()).toBe(true)
    expect(message.text()).toContain('关键步骤')
    expect(message.text()).toContain('加粗')
    expect(message.element.querySelector('script')).toBeNull()
  })

  it('follows expand-all, hides thoughts on request, and draws bare messages', () => {
    const w = mountTimeline({ expanded: true, bare: true, startedAt, endedAt })
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(true)
    expect(w.find('[data-testid="agent-timeline-thought"]').text()).toContain('plan it')
    expect(w.findAll('[data-testid="agent-tool-row"]')).toHaveLength(3)
    expect(w.find('[data-testid="agent-timeline-message"]').classes()).not.toContain('rounded-lg')
    const hidden = mountTimeline({ hideThought: true, expanded: true, startedAt, endedAt })
    expect(hidden.find('[data-testid="agent-timeline-thought"]').exists()).toBe(false)
    expect(hidden.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(true)
  })

  it('keeps a plain elapsed line: no card, no tool count, body once under the rule', () => {
    const w = mountTimeline({ completed: true, startedAt, endedAt })
    const btn = w.get('[data-testid="agent-timeline-elapsed"]')
    expect(btn.element.tagName).toBe('BUTTON')
    expect(btn.attributes('aria-expanded')).toBe('false')
    expect(btn.classes().some((c) => c.startsWith('bg-'))).toBe(false)
    expect(btn.text()).toBe('用时 3m 34s')
    expect(btn.text()).not.toMatch(/使用了|已完成|个工具/)
    const rule = w.get('[data-testid="agent-timeline-rule"]').element
    const msg = w.get('[data-testid="agent-timeline-message"]').element
    expect(rule.compareDocumentPosition(msg) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(w.findAll('[data-testid="agent-timeline-message"]')).toHaveLength(1)
    const bg = getComputedStyle(btn.element).backgroundColor
    expect(bg === 'rgba(0, 0, 0, 0)' || bg === 'transparent' || bg === '').toBe(true)
  })

  it('does not invent a duration or fold a body-only reply', () => {
    const missing = mountTimeline({ completed: true })
    const btn = missing.get('[data-testid="agent-timeline-elapsed"]')
    expect(btn.text()).not.toMatch(/用时|0s|分钟前/)
    expect(missing.find('[data-testid="agent-timeline-rule"]').exists()).toBe(true)
    const bare = mountTimeline({
      completed: true,
      startedAt,
      endedAt,
      parts: [{ kind: 'message', text: '只有正文' }],
    })
    expect(bare.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(false)
    expect(bare.find('[data-testid="agent-timeline-rule"]').exists()).toBe(false)
    expect(bare.get('[data-testid="agent-timeline-message"]').text()).toBe('只有正文')
  })

  it('does not fold while the reply is still streaming', () => {
    const w = mountTimeline({ streaming: true, startedAt, endedAt })
    expect(w.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(false)
    expect(w.find('[data-testid="agent-timeline-rule"]').exists()).toBe(false)
    expect(w.find('[data-testid="agent-timeline-thought"]').exists()).toBe(true)
  })

  it('keeps the last message under the rule when tools follow it, and still counts failures', async () => {
    const w = mountTimeline({
      completed: true,
      startedAt,
      endedAt,
      parts: [
        { kind: 'thought', text: '先写回复' },
        { kind: 'message', text: '第一段' },
        { kind: 'message', text: '收尾回复' },
        { kind: 'tool', title: 'Shell', status: 'failed' },
        { kind: 'tool', title: 'Read', status: 'failed' },
        { kind: 'tool', title: 'Grep', status: 'failed' },
      ],
    })
    expect(order(w)).toEqual(['agent-timeline-elapsed', 'agent-timeline-rule', 'agent-timeline-message', 'chat-message-meta'])
    expect(w.get('[data-testid="agent-timeline-message"]').text()).toBe('收尾回复')
    expect(w.get('[data-testid="agent-timeline-elapsed-failed"]').text()).toBe('3 个失败')
    expect(w.get('[data-testid="agent-timeline-elapsed"]').attributes('aria-label')).toContain('3 个失败')
    await w.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    const work = w.get('[data-testid="agent-timeline-work"]')
    expect(work.text()).toContain('第一段')
    expect(work.text()).toContain('运行命令')
    expect(work.text()).not.toContain('收尾回复')
    const messages = w.findAll('[data-testid="agent-timeline-message"]').map((m) => m.text())
    expect(messages).toEqual(['第一段', '收尾回复'])
    expect(messages.filter((text) => text === '收尾回复')).toHaveLength(1)
  })

  it('shows no reply body when the turn is only tools', () => {
    const w = mountTimeline({
      completed: true,
      startedAt,
      endedAt,
      parts: [
        { kind: 'tool', title: 'Shell', status: 'failed' },
        { kind: 'message', text: '   ' },
        { kind: 'tool', title: 'Read', status: 'completed' },
      ],
    })
    expect(w.find('[data-testid="agent-timeline-message"]').exists()).toBe(false)
    expect(w.find('[data-testid="agent-timeline-rule"]').exists()).toBe(true)
    expect(w.get('[data-testid="agent-timeline-elapsed-failed"]').text()).toBe('1 个失败')
    expect(w.get('[data-testid="agent-timeline-elapsed-time"]').text()).toContain('用时')
  })

  it('folds a finished reply with failed tool calls and says how many failed', async () => {
    const failed = mountTimeline({
      completed: true,
      startedAt,
      endedAt,
      parts: [
        { kind: 'thought', text: '先跑测试' },
        { kind: 'tool', title: 'Read', status: 'completed' },
        { kind: 'tool', title: 'Shell', status: 'failed', output: 'exit 1' },
        { kind: 'message', text: '没做成' },
      ],
    })
    const line = failed.get('[data-testid="agent-timeline-elapsed"]')
    expect(line.find('[data-testid="agent-timeline-elapsed-time"]').exists()).toBe(true)
    expect(line.get('[data-testid="agent-timeline-elapsed-failed"]').text()).toBe('1 个失败')
    expect(line.attributes('aria-label')).toContain('1 个失败')
    expect(failed.find('[data-testid="agent-timeline-work"]').exists()).toBe(false)
    expect(failed.get('[data-testid="agent-timeline-message"]').text()).toBe('没做成')
    await line.trigger('click')
    const group = failed.get('[data-testid="agent-tool-group"]')
    expect(group.get('[data-state="failed"]').text()).toContain('运行命令失败')
    expect(group.get('[data-testid="agent-tool-output"]').text()).toBe('exit 1')
    const ok = mountTimeline({ completed: true, startedAt, endedAt })
    expect(ok.find('[data-testid="agent-timeline-elapsed-failed"]').exists()).toBe(false)
    const stopped = mountTimeline({
      interrupted: true,
      startedAt: '2026-10-20T00:00:00.000Z',
      endedAt: '2026-10-20T00:00:42.000Z',
      parts: [
        { kind: 'thought', text: '半截' },
        { kind: 'message', text: '停在这里' },
      ],
    })
    expect(stopped.get('[data-testid="agent-timeline-elapsed"]').text()).toContain('用时 42s')
    expect(stopped.get('[data-testid="agent-timeline-elapsed"]').text()).toContain('已中断')
    expect(stopped.text()).not.toContain('已完成')
    const sub = mountTimeline({
      completed: true,
      startedAt: '2026-10-20T00:00:00.000Z',
      endedAt: '2026-10-20T00:00:00.400Z',
      parts: [
        { kind: 'tool', title: 'Read', status: 'completed', durationMs: 9_999_000 },
        { kind: 'message', text: '很快' },
      ],
    })
    expect(sub.get('[data-testid="agent-timeline-elapsed"]').text()).toBe('用时 1s')
  })

  it('does not treat a child tool timestamp as completion in the timeline or the statistics panel', async () => {
    const metadata = { isSubagent: true, startedAt, createdAt: '2026-10-20T00:00:07Z' }
    const w = mountTimeline({ completed: true, metadata, parts: [{ kind: 'tool', title: 'Shell', status: 'completed' }] })
    try {
      expect(w.get('[data-testid="agent-timeline-elapsed-process"]').text()).toBe('本轮过程')
      await w.get('[data-testid="chat-message-info"]').trigger('click')
      const info = (key: string) => document.querySelector(`[data-info-row="${key}"] dd`)?.textContent
      expect(info('duration')).toBe('未提供')
      expect(info('time')).toBeUndefined()
      expect(info('started')).toBeTruthy()
      await w.setProps({ metadata: { ...metadata, endedAt } })
      expect(info('duration')).toBe('3m 34s')
      expect(w.get('[data-testid="agent-timeline-elapsed-time"]').text()).toBe('用时 3m 34s')
    } finally {
      w.unmount()
    }
  })

  it('names the fold when the reply has no start/end, instead of a bare chevron', () => {
    const w = mountTimeline({ completed: true })
    const line = w.get('[data-testid="agent-timeline-elapsed"]')
    expect(line.find('[data-testid="agent-timeline-elapsed-time"]').exists()).toBe(false)
    expect(line.get('[data-testid="agent-timeline-elapsed-process"]').text()).toBe('本轮过程')
  })

  it('opens the fold when expand-all is on, ahead of the default collapse', () => {
    const w = mountTimeline({ expanded: true, startedAt, endedAt })
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(true)
    expect(w.get('[data-testid="agent-timeline-elapsed"]').attributes('aria-expanded')).toBe('true')
  })

  it('folds finished thoughts separately from live choices and remembers each nested toggle', async () => {
    const steps: AgentPart[] = [
      { kind: 'thought', text: 'first thought' },
      { kind: 'tool', title: 'Read', status: 'completed' },
      { kind: 'thought', text: 'second thought' },
    ]
    const w = mountTimeline({ streaming: true, parts: steps })
    // Pin an earlier live thought open before finishing the reply.
    const live = w.findAll('[data-testid="agent-timeline-thought"]')[0]!
    ;(live.element as HTMLDetailsElement).open = true
    await live.trigger('toggle')
    await w.setProps({ streaming: false, completed: true, parts: [...steps, { kind: 'message', text: 'final reply' }] })
    const elapsed = w.get('[data-testid="agent-timeline-elapsed"]')
    await elapsed.trigger('click')
    const thoughts = () => w.findAll('[data-testid="agent-timeline-thought"]')
    const openStates = () => thoughts().map((row) => (row.element as HTMLDetailsElement).open)
    expect(openStates()).toEqual([false, false])
    await thoughts()[0]!.get('summary').trigger('click')
    expect(openStates()).toEqual([true, false])
    await thoughts()[1]!.get('summary').trigger('click')
    expect(openStates()).toEqual([true, true])
    await thoughts()[0]!.get('summary').trigger('click')
    expect(openStates()).toEqual([false, true])
    await elapsed.trigger('click')
    await elapsed.trigger('click')
    expect(openStates()).toEqual([false, true])
    expect(w.get('[data-testid="agent-timeline-message"]').text()).toBe('final reply')
  })

  it('resets nested thought choices when expand-all changes', async () => {
    const w = mountTimeline({ expanded: true })
    const thought = () => w.get('[data-testid="agent-timeline-thought"]')
    expect((thought().element as HTMLDetailsElement).open).toBe(true)
    await thought().get('summary').trigger('click')
    expect((thought().element as HTMLDetailsElement).open).toBe(false)
    await w.setProps({ expanded: false })
    expect(w.find('[data-testid="agent-timeline-work"]').exists()).toBe(false)
    await w.setProps({ expanded: true })
    expect((thought().element as HTMLDetailsElement).open).toBe(true)
  })

  // Root cause of "streaming looks finished": earlier thoughts were marked 已完成
  // per segment while the turn was still running.
  it('never marks a thought 已完成 while the turn is still streaming', async () => {
    const midTurn: AgentPart[] = [
      { kind: 'thought', text: 'first thought' },
      { kind: 'message', text: 'first note' },
      { kind: 'tool', title: 'Read', status: 'completed' },
      { kind: 'thought', text: 'second thought' },
      { kind: 'tool', title: 'Grep', status: 'completed' },
    ]
    const w = mountTimeline({ parts: midTurn, streaming: true })
    const states = () => w.findAll('[data-testid="thought-summary-state"]').map((el) => el.attributes('data-state'))
    expect(states()).toEqual(['idle', 'idle'])
    expect(w.text()).not.toContain('已完成')
    await w.setProps({ parts: [...midTurn, { kind: 'thought', text: 'third thought' }] })
    expect(states()).toEqual(['idle', 'idle', 'streaming'])
    // Once the turn ends, main (#843) folds the whole turn into the elapsed line.
    await w.setProps({ streaming: false, completed: true })
    expect(w.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(true)
    expect(states()).toEqual([])
  })
})

it.each(['tool_call', 'tool_call_update'])('keeps a legacy link intact through %s, replay, fold and copy', async (kind) => {
  const chunk = (text: string) => ({ sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } })
  const events = [
    { sessionUpdate: 'tool_call', toolCallId: 'one', title: 'Read', status: 'in_progress' },
    chunk('查看 [任务](https://example.org/c'),
    { sessionUpdate: kind, toolCallId: kind === 'tool_call' ? 'two' : 'one', status: 'completed' },
    chunk('heck) 继续工作。'),
  ].map(update => ({ op: 'event', data: { type: 'session_update', update } }))
  const content = '查看 [任务](https://example.org/check) 继续工作。'
  const live = emptyAgentTurn('live:one', true)
  for (const event of events) applyAcp(event, live, () => '', 'Tool')
  const w = mountTimeline({ streaming: true, parts: partsOf(live) })
  const href = () => w.get('[data-testid="agent-timeline-message"] a').attributes('href')
  await vi.waitFor(() => expect(href()).toBe('https://example.org/check'))
  const [saved] = turnsFromMessages([{ role: 'assistant', sessionId: 's', id: 'one', status: 'ok', content, events, createdAt: endedAt }], () => '', 'Tool')
  await w.setProps({ streaming: false, completed: true, startedAt, endedAt, parts: partsOf(saved!) })
  expect(href()).toBe('https://example.org/check')
  expect(w.findComponent({ name: 'ChatCopyButton' }).props('text')).toBe(content)
  await w.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
  expect(w.findAll('[data-testid="agent-timeline-message"]')).toHaveLength(1)
  expect(w.findAll('[data-testid="agent-tool-row"]')).toHaveLength(kind === 'tool_call' ? 2 : 1)
  expect(href()).toBe('https://example.org/check')
  w.unmount()
})
