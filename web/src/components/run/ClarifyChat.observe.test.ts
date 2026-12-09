// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import commonEn from '@/locales/en/common.json'
import pagesEn from '@/locales/en/pages.json'
import { i18n } from '@/lib/shared/i18n'
import { loadLocaleMessages } from '@/lib/shared/loadLocaleMessages'
import type { ClarifyImage, ClarifyTurn, ReactAnnotation } from '@/lib/shared/types'
import ConfirmFlowDialog from './ConfirmFlowDialog.vue'
import ClarifyChat from './ClarifyChat.vue'
import { LIVE_CARD_HOST, createLiveStore, type LiveCardHost } from '@/lib/inbox/liveVariants'
import { clearDialogues } from '@/lib/chat/dialogueStore'
import { feedDialogue, runningTurn } from '@/test/dialogueKit'
import { withoutReference } from '@/test/plugins'

afterEach(() => clearDialogues())

enableAutoUnmount(afterEach)
afterEach(() => {
  document.body.replaceChildren()
})

function liveHost(state = 'ready'): LiveCardHost {
  const live = createLiveStore()
  live.apply({ sid: 'sid001', state, summary: '页面候选', variants: [{ n: 1, label: '入场' }, { n: 2, label: '聚焦' }] })
  live.setView('sid001', { current: 1, mode: 'inplace' })
  return { store: live.store, interactive: true, command: vi.fn() }
}

beforeAll(async () => {
  // relTime() reads global i18n; load zh-CN so completion footer shows「刚刚」
  const zh = await loadLocaleMessages('zh-CN')
  i18n.global.setLocaleMessage('zh-CN', zh)
  i18n.global.locale.value = 'zh-CN'
})

function mountChat(opts: {
  turns?: ClarifyTurn[] | null
  done?: boolean
  active?: boolean
  coldSession?: boolean
  draft?: string
  reviewMode?: boolean
  confirmError?: string | null
  confirmCanAbort?: boolean
  annotateEnabled?: boolean
  annotations?: ReactAnnotation[]
  attachments?: { data: string; mimeType: string; name?: string }[]
  seedHumanText?: string
  seedHumanImages?: { data: string; mimeType: string; name?: string }[]
  hideFinish?: boolean
  sendLabel?: string
  sendRequest?: (text: string, images: ClarifyImage[], annotations: ReactAnnotation[]) => Promise<boolean>
  liveHost?: LiveCardHost
  observe?: boolean
  stopping?: boolean
  nodeTask?: string
} = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(ClarifyChat, {
    attachTo: document.body,
    props: {
      runId: 'run-1',
      nodeId: 'react-1',
      iteration: 1,
      turns: opts.turns === undefined ? [] : opts.turns,
      done: opts.done ?? false,
      active: opts.active ?? true,
      coldSession: opts.coldSession ?? false,
      draft: opts.draft ?? '',
      reviewMode: opts.reviewMode ?? false,
      confirmError: opts.confirmError ?? null,
      confirmCanAbort: opts.confirmCanAbort ?? false,
      annotateEnabled: opts.annotateEnabled ?? false,
      annotations: opts.annotations ?? [],
      attachments: opts.attachments ?? [],
      seedHumanText: opts.seedHumanText ?? '',
      seedHumanImages: opts.seedHumanImages ?? [],
      hideFinish: opts.hideFinish ?? false,
      sendLabel: opts.sendLabel,
      sendRequest: opts.sendRequest,
      observe: opts.observe ?? false,
      stopping: opts.stopping ?? false,
      nodeTask: opts.nodeTask,
    },
    global: {
      plugins: [i18n],
      provide: opts.liveHost ? { [LIVE_CARD_HOST as symbol]: opts.liveHost } : {},
      stubs: {
        Icon: true,
        ClarifyDemoFrame: true,
        AppModal: {
          props: ['open', 'title', 'width'],
          emits: ['close'],
          template: `
            <div v-if="open" data-testid="clarify-image-preview-modal">
              <div data-testid="clarify-image-preview-title">{{ title }}</div>
              <button type="button" data-testid="clarify-image-preview-close" @click="$emit('close')">×</button>
              <button type="button" data-testid="clarify-image-preview-backdrop" @click="$emit('close')">backdrop</button>
              <slot />
              <slot name="footer" />
            </div>
          `,
        },
      },
    },
  })
}


const takeoverTurns: ClarifyTurn[] = [
  { role: 'human', text: '', at: '2026-10-21T00:00:00Z' },
  { role: 'agent', text: '已确认改动范围：LoginView.vue。\n\n---\n已中断自动执行，本节点转为人工接管（不会再自动执行）。', at: '2026-10-21T00:00:01Z' },
]

describe('ClarifyChat observe mode (auto node, read-only + Stop)', () => {
  beforeEach(() => sessionStorage.clear())

  it.skipIf(withoutReference)('disables input and attach, shows only Stop, hides confirm and hint', () => {
    const wrapper = mountChat({ reviewMode: true, observe: true, turns: [{ role: 'agent', text: '正在实现', at: '2026-10-21T00:00:00Z' }] })
    const input = wrapper.get('[data-testid="clarify-input"]')
    expect((input.element as HTMLTextAreaElement).disabled).toBe(true)
    expect(input.attributes('placeholder')).toBe('自动运行中，停止后可接管对话')
    expect((wrapper.get('[data-testid="clarify-attach-btn"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.find('[data-testid="clarify-observe-stop"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="clarify-confirm-hint"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="clarify-send-icon"]').exists()).toBe(false)
  })

  it.skipIf(withoutReference)('Stop emits takeover once; stopping shows a spinner and blocks repeats', async () => {
    const wrapper = mountChat({ reviewMode: true, observe: true })
    await wrapper.get('[data-testid="clarify-observe-stop"]').trigger('click')
    expect(wrapper.emitted('takeover')).toHaveLength(1)
    await wrapper.setProps({ stopping: true })
    const stop = wrapper.get('[data-testid="clarify-observe-stop"]')
    expect((stop.element as HTMLButtonElement).disabled).toBe(true)
    expect(stop.attributes('aria-busy')).toBe('true')
    expect(wrapper.get('[data-testid="clarify-input"]').attributes('placeholder')).toBe('正在停止…')
    await stop.trigger('click')
    expect(wrapper.emitted('takeover')).toHaveLength(1)
  })

  it('live auto view opens with the node task as the User Message when sent, none when absent', () => {
    const turns: ClarifyTurn[] = [{ role: 'human', text: '', at: '2026-10-21T00:00:00Z' }, { role: 'agent', text: '开始执行', at: '2026-10-21T00:00:01Z' }]
    const withTask = mountChat({ observe: true, reviewMode: true, turns, nodeTask: '运行测试并修复失败用例' })
    const bubble = withTask.get('[data-testid="clarify-node-task"]')
    expect(bubble.text()).toContain('运行测试并修复失败用例')
    expect(withTask.findAll('[data-turn-role]')[0]!.attributes('data-testid')).toBe('clarify-node-task')
    expect(withTask.findAll('[data-turn-role="human"]')).toHaveLength(1)
    const without = mountChat({ observe: true, reviewMode: true, turns })
    expect(without.find('[data-testid="clarify-node-task"]').exists()).toBe(false)
  })

  it('a finished live node stays on screen as done: the existing done footer replaces the read-only composer', () => {
    const wrapper = mountChat({ observe: true, reviewMode: true, done: true, nodeTask: '运行测试', turns: [{ role: 'agent', text: '全部通过', at: '2026-10-21T00:00:00Z' }] })
    expect(wrapper.text()).toContain('交互已完成，进入下一步')
    expect(wrapper.text()).toContain('全部通过')
    expect(wrapper.find('[data-testid="clarify-node-task"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-observe-stop"]').exists()).toBe(false)
  })

  it('hides the blank human turn that opens an auto stream', () => {
    const wrapper = mountChat({ observe: true, turns: [{ role: 'human', text: '', at: '2026-10-21T00:00:00Z' }, { role: 'agent', text: '开始执行', at: '2026-10-21T00:00:01Z' }] })
    expect(wrapper.findAll('[data-turn-role="human"]')).toHaveLength(0)
    expect(wrapper.findAll('[data-testid="chat-message-rail-mark"]')).toHaveLength(0)
    expect(wrapper.text()).toContain('开始执行')
  })
})

describe('ClarifyChat takeover turns (re-review after Stop)', () => {
  beforeEach(() => sessionStorage.clear())

  it.skipIf(withoutReference)('renders narration, the divider and the takeover note with an enabled 确认并流转', async () => {
    const wrapper = mountChat({ reviewMode: true, turns: takeoverTurns })
    await flushPromises()
    expect(wrapper.text()).toContain('已确认改动范围')
    expect(wrapper.text()).toContain('转为人工接管')
    expect(wrapper.find('.clarify-turn hr, [data-turn-role="agent"] hr').exists()).toBe(true)
    const confirm = wrapper.get('[data-testid="clarify-confirm-flow"]')
    expect(confirm.text()).toContain('确认并流转')
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).disabled).toBe(false)
    expect(wrapper.find('[data-testid="clarify-observe-stop"]').exists()).toBe(false)
    await confirm.trigger('click')
    await flushPromises()
    // #868: 确认并流转 asks in an in-app dialog first.
    expect(wrapper.emitted('finish')).toBeUndefined()
    expect(wrapper.findComponent(ConfirmFlowDialog).props('open')).toBe(true)
    // Click the dialog's real 「确认流转」 button (the AppModal stub renders its footer).
    const accept = wrapper.get('[data-testid="confirm-flow-dialog-accept"]')
    expect(accept.text()).toContain('确认流转')
    await accept.trigger('click')
    await flushPromises()
    expect(wrapper.emitted('finish')).toHaveLength(1)
  })

  it.skipIf(withoutReference)('lets the user send a revision on the taken-over node', async () => {
    const wrapper = mountChat({ reviewMode: true, turns: takeoverTurns })
    await wrapper.get('[data-testid="clarify-input"]').setValue('主按钮文案改成「保存」')
    await wrapper.find('[data-testid="clarify-send-icon"], [data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(wrapper.emitted('send')?.[0]?.[0]).toBe('主按钮文案改成「保存」')
  })
})

describe('ClarifyChat takeover opening turn (turns[0].events = auto phase)', () => {
  beforeEach(() => sessionStorage.clear())

  it('continues the auto-phase shared timeline before the takeover narration', async () => {
    const wrapper = mountChat({
      reviewMode: true,
      turns: [{
        role: 'agent',
        text: '已中断自动执行，本节点转为人工接管（不会再自动执行）。',
        at: '2026-10-21T00:00:01Z',
        events: [
          { t: 1, kind: 'thought', text: '先看登录页结构' },
          { t: 2, kind: 'tool_call', title: 'Read LoginView.vue', status: 'completed' },
          { t: 3, kind: 'tool_call', title: 'Edit LoginView.vue', status: 'completed' },
          { t: 4, kind: 'message', text: '表单布局已调整一半' },
        ],
      }],
    })
    const agentRows = wrapper.findAll('[data-turn-role="agent"]')
    expect(agentRows).toHaveLength(2)
    await agentRows[0]!.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    expect(agentRows[0]!.find('[data-testid="agent-timeline-thought"]').exists()).toBe(true)
    expect(agentRows[0]!.find('[data-testid="agent-tool-group"]').exists()).toBe(true)
    expect(agentRows[0]!.get('[data-testid="clarify-agent-message"]').text()).toContain('表单布局已调整一半')
    expect(agentRows[1]!.get('[data-testid="clarify-agent-message"]').text()).toContain('转为人工接管')
    expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(false)
  })

  it('without events the opening turn renders as before (single narration row)', () => {
    const wrapper = mountChat({ reviewMode: true, turns: [{ role: 'agent', text: '已中断自动执行。', at: '2026-10-21T00:00:01Z' }] })
    expect(wrapper.findAll('[data-turn-role="agent"]')).toHaveLength(1)
    expect(wrapper.find('[data-testid="agent-tool-group"]').exists()).toBe(false)
  })

  it('the auto-phase fold row shows its duration (turns[0].startedAt / endedAt) in the existing format', () => {
    const wrapper = mountChat({
      reviewMode: true,
      turns: [{
        role: 'agent',
        text: '已中断自动执行，本节点转为人工接管（不会再自动执行）。',
        at: '2026-10-21T00:01:06Z',
        startedAt: '2026-10-21T00:00:00Z',
        endedAt: '2026-10-21T00:01:05Z',
        events: [{ t: 1, kind: 'timeline', parts: [{ kind: 'thought', text: '想' }, { kind: 'tool', title: 'Bash', status: 'completed' }, { kind: 'message', text: '改了一半' }] }],
      }],
    })
    const rows = wrapper.findAll('[data-turn-role="agent"]')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.get('[data-testid="agent-timeline-elapsed-time"]').text()).toBe('用时 1m 5s')
    expect(rows[1]!.find('[data-testid="agent-timeline-elapsed-time"]').exists()).toBe(false)
  })

  const takeoverOpening = (): ClarifyTurn[] => [{
    role: 'agent',
    text: '已中断自动执行，本节点转为人工接管（不会再自动执行）。',
    at: '2026-10-21T00:01:06Z',
    startedAt: '2026-10-21T00:00:00Z',
    endedAt: '2026-10-21T00:01:05Z',
    events: [{ t: 1, kind: 'timeline', parts: [{ kind: 'tool', title: 'Bash', status: 'completed' }, { kind: 'message', text: '改了一半' }] }],
  }]

  it('task present: the node task is the opening User Message, above the fold row and the takeover note', () => {
    const wrapper = mountChat({ reviewMode: true, turns: takeoverOpening(), nodeTask: '  根据需求实现登录页并补齐单测\n验收：•••  ' })
    const bubble = wrapper.get('[data-testid="clarify-node-task"]')
    expect(bubble.attributes('data-turn-role')).toBe('human')
    const msg = bubble.get('.chat-user-message')
    expect(msg.text()).toContain('根据需求实现登录页并补齐单测')
    expect(msg.text()).toContain('验收：•••')
    expect(msg.classes()).toEqual(expect.arrayContaining(['break-words']))
    expect(msg.find('.chat-prose').exists()).toBe(true)
    const html = wrapper.html()
    const at = (id: string) => html.indexOf(id)
    expect(at('clarify-node-task')).toBeGreaterThan(-1)
    expect(at('clarify-node-task')).toBeLessThan(at('agent-timeline-elapsed'))
    expect(at('clarify-node-task')).toBeLessThan(html.indexOf('已中断自动执行'))
    // First human-role row in the transcript.
    expect(wrapper.findAll('[data-turn-role]')[0]!.attributes('data-testid')).toBe('clarify-node-task')
  })

  it('task absent or blank: no opening User Message (layout as before)', () => {
    for (const nodeTask of [undefined, '', '   ']) {
      const wrapper = mountChat({ reviewMode: true, turns: takeoverOpening(), nodeTask })
      expect(wrapper.find('[data-testid="clarify-node-task"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(true)
      wrapper.unmount()
    }
  })

  it('no duration on the fold row when the span is incomplete', () => {
    const wrapper = mountChat({
      reviewMode: true,
      turns: [{
        role: 'agent', text: '已中断自动执行。', at: '2026-10-21T00:01:06Z', startedAt: '2026-10-21T00:00:00Z',
        events: [{ t: 1, kind: 'timeline', parts: [{ kind: 'tool', title: 'Bash', status: 'completed' }, { kind: 'message', text: '改了一半' }] }],
      }],
    })
    expect(wrapper.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-timeline-elapsed-time"]').exists()).toBe(false)
  })

  it('a slow first manual turn (cold sandbox) keeps the existing busy placeholder, not a blank chat', async () => {
    const opening: ClarifyTurn = { role: 'agent', text: '已中断自动执行。', at: '2026-10-21T00:01:06Z', events: [{ t: 1, kind: 'message', text: '改了一半' }] }
    const wrapper = mountChat({ reviewMode: true, turns: [opening] })
    feedDialogue('run-1', 'react-1', {
      busy: true,
      rows: [
        opening,
        { role: 'human', text: '主按钮改成保存', at: '2026-10-21T00:02:00Z', turnId: 't1' },
        { role: 'agent', text: '', at: '2026-10-21T00:02:00Z', turnId: 't1', streaming: true },
      ],
      turns: [runningTurn('t1', { text: '主按钮改成保存' })],
    })
    await flushPromises()
    // No ACP yet (sandbox still cold-starting): pulse + 思考中… stays up.
    expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').text()).toContain('思考中')
  })
})

describe('ClarifyChat observe mode: one busy indicator', () => {
  beforeEach(() => sessionStorage.clear())

  const thinkingLegacy: ClarifyTurn[] = [
    { role: 'agent', text: '', thought: '先读一下 LoginView.vue', streaming: true, at: new Date().toISOString() },
  ]
  const thinkingParts: ClarifyTurn[] = [
    { role: 'agent', text: '', thought: '先读一下 LoginView.vue', parts: [{ kind: 'thought', text: '先读一下 LoginView.vue' }], streaming: true, at: new Date().toISOString() },
  ]
  const outputting: ClarifyTurn[] = [
    { role: 'agent', text: '已改好', thought: '先读一下', parts: [{ kind: 'thought', text: '先读一下' }, { kind: 'message', text: '已改好' }], streaming: true, at: new Date().toISOString() },
  ]

  function busyCopies(wrapper: ReturnType<typeof mountChat>) {
    return {
      thinking: wrapper.findAll('[data-testid="clarify-busy-status"]').filter((w) => w.text().includes('思考中')).length,
      generating: wrapper.findAll('[data-testid="thought-summary-state"][data-state="streaming"]').length,
      bottomTime: wrapper.findAll('[data-testid="clarify-turn-bottom-time"]').length,
    }
  }

  it.each([['legacy thought', thinkingLegacy], ['timeline parts', thinkingParts]])(
    'observe (%s): only 「思考中…」 until a message arrives',
    (_label, turns) => {
      const wrapper = mountChat({ reviewMode: true, observe: true, turns })
      expect(busyCopies(wrapper)).toEqual({ thinking: 1, generating: 0, bottomTime: 0 })
      expect(wrapper.text()).not.toContain('刚刚')
    },
  )

  it.each([['legacy thought', thinkingLegacy], ['timeline parts', thinkingParts]])(
    'interactive chat (%s) keeps its indicators unchanged',
    (_label, turns) => {
      const wrapper = mountChat({ reviewMode: true, observe: false, turns })
      // No bottom time while the turn is still running (#851); the status sits at the reply's end.
      expect(busyCopies(wrapper)).toEqual({ thinking: 1, generating: 1, bottomTime: 0 })
    },
  )

  it('observe and interactive stay on 思考中… while message text streams', () => {
    const observedChat = mountChat({ reviewMode: true, observe: true, turns: outputting })
    const interactiveChat = mountChat({ reviewMode: true, observe: false, turns: outputting })
    const observed = busyCopies(observedChat)
    const interactive = busyCopies(interactiveChat)
    expect(observed).toEqual(interactive)
    expect(observed.thinking).toBe(1)
    expect(observedChat.get('[data-testid="clarify-busy-status"]').find('[data-testid="thinking-lamp"]').exists()).toBe(true)
    expect(observedChat.get('[data-testid="clarify-agent-message"]').text()).toContain('已改好')
    expect(observedChat.text()).not.toContain('输出中')
    expect(interactiveChat.text()).not.toContain('输出中')
    // Time appears once the turn ends (#851), in both views.
    expect(observed.bottomTime).toBe(0)
  })
})
