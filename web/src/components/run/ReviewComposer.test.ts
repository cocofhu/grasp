// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, afterEach } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import ReviewComposer from './ReviewComposer.vue'
import { clearDialogues } from '@/lib/chat/dialogueStore'
import { feedDialogue, runningTurn } from '@/test/dialogueKit'
import { withoutReference } from '@/test/plugins'

afterEach(() => clearDialogues())

function gateGlobals() {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return {
    plugins: [i18n],
    stubs: { Icon: true, ParagraphInput: true, AnnotationChip: true, ClarifyChat: true },
  }
}

function mountGate(opts: {
  thinking?: boolean
  streamText?: string
  streamThought?: string
  interrupted?: boolean
  streamCompletedAt?: string | null
} = {}) {
  return mount(ReviewComposer, {
    props: {
      mode: 'gate',
      thinking: opts.thinking ?? false,
      streamText: opts.streamText ?? '',
      streamThought: opts.streamThought ?? '',
      interrupted: opts.interrupted ?? false,
      streamCompletedAt: opts.streamCompletedAt ?? null,
      canReject: true,
      canPass: true,
    },
    global: gateGlobals(),
  })
}

/** Clarify mode with real ClarifyChat — for pass-through applyAcpEvents contract. */
function mountClarify(extra: Record<string, unknown> = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(ReviewComposer, {
    props: {
      mode: 'clarify',
      runId: 'run-1',
      nodeId: 'react-1',
      iteration: 1,
      turns: [],
      done: false,
      active: true,
      ...extra,
    },
    global: {
      plugins: [i18n],
      stubs: { Icon: true, ParagraphInput: true, AnnotationChip: true, ClarifyDemoFrame: true },
    },
  })
}

describe('ReviewComposer gate busy status (C-tier)', () => {
  it('thinking with empty stream shows 思考中… placeholder (no air bubble)', async () => {
    const wrapper = mountGate({ thinking: true })
    await flushPromises()
    const placeholder = wrapper.find('[data-testid="gate-busy-placeholder"]')
    expect(wrapper.find('[data-testid="gate-react-stream"]').exists()).toBe(true)
    expect(placeholder.exists()).toBe(true)
    expect(placeholder.text()).toContain('思考中')
    expect(placeholder.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
    expect(placeholder.find('[data-testid="inbox-motion-pulse"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('thought is visible and default-open', async () => {
    const wrapper = mountGate({
      thinking: true,
      streamThought: '旁路思考过程',
    })
    await flushPromises()
    const thought = wrapper.find('[data-testid="gate-react-thought"]')
    expect(thought.exists()).toBe(true)
    expect(thought.attributes('open')).toBeDefined()
    expect(thought.text()).toContain('旁路思考过程')
    expect(wrapper.find('[data-testid="thought-summary-state"]').attributes('data-state')).toBe(
      'streaming',
    )
    expect(wrapper.find('[data-testid="thought-summary-state"]').text()).toContain('生成中')
    expect(wrapper.find('[data-testid="gate-busy-status"]').text()).toContain('思考中')
    wrapper.unmount()
  })

  // plan coverage: g2.1 — GateReactStreamPanel renders full Thought, no secondary truncate
  it('renders full long thought without truncated suffix (g2.1)', async () => {
    const longThought = `${'思'.repeat(2000)}结尾标记END`
    expect(new TextEncoder().encode(longThought).length).toBeGreaterThan(4000)
    const wrapper = mountGate({
      thinking: true,
      streamThought: longThought,
    })
    await flushPromises()
    const thoughtBody = wrapper.find('[data-testid="gate-react-thought"] .whitespace-pre-wrap')
    expect(thoughtBody.exists()).toBe(true)
    expect(thoughtBody.text()).toBe(longThought)
    expect(thoughtBody.text()).toContain('结尾标记END')
    expect(thoughtBody.text()).not.toContain('…(truncated)')
    expect(thoughtBody.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)
    expect(thoughtBody.classes()).toContain('break-words')
    wrapper.unmount()
  })

  it('message streaming stays on 思考中…, collapses thought, shows caret', async () => {
    const wrapper = mountGate({
      thinking: true,
      streamThought: '旁路思考',
      streamText: '旁路正文流',
    })
    await flushPromises()
    const status = wrapper.find('[data-testid="gate-busy-status"]')
    expect(status.text()).toContain('思考中')
    expect(status.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
    expect(status.text()).not.toContain('输出中')
    expect(wrapper.find('[data-testid="gate-react-thought"]').text()).toContain('旁路思考')
    expect(wrapper.find('[data-testid="gate-react-thought"]').attributes('open')).toBeUndefined()
    // Message streaming — summary stays generating (not done).
    expect(wrapper.find('[data-testid="thought-summary-state"]').attributes('data-state')).toBe(
      'streaming',
    )
    expect(wrapper.find('[data-testid="thought-summary-state"]').text()).toContain('生成中')
    expect(wrapper.find('[data-testid="gate-stream-caret"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="gate-react-stream"]').text()).toContain('旁路正文流')
    wrapper.unmount()
  })

  it('thinking with neither text nor thought still shows placeholder (tool-dense safe)', async () => {
    const wrapper = mountGate({ thinking: true, streamText: '', streamThought: '' })
    await flushPromises()
    expect(wrapper.find('[data-testid="gate-busy-placeholder"]').exists()).toBe(true)
    expect(wrapper.text()).not.toMatch(/正在调用工具|读文件/)
    wrapper.unmount()
  })

  it('completed footnote shows without caret; interrupted never shows 已完成', async () => {
    const done = mountGate({
      thinking: false,
      streamThought: '思考',
      streamText: '正文',
      streamCompletedAt: new Date().toISOString(),
    })
    await flushPromises()
    expect(done.find('[data-testid="gate-turn-completed"]').exists()).toBe(true)
    expect(done.find('[data-testid="gate-turn-completed"]').text()).toContain('已完成')
    expect(done.find('[data-testid="gate-stream-caret"]').exists()).toBe(false)
    expect(done.find('[data-testid="thought-summary-state"]').attributes('data-state')).toBe('done')
    expect(done.find('[data-testid="thought-summary-state"]').text()).toContain('已完成')
    done.unmount()

    const bad = mountGate({
      thinking: false,
      streamThought: '半截思考',
      streamText: '半截',
      interrupted: true,
      streamCompletedAt: null,
    })
    await flushPromises()
    expect(bad.find('[data-testid="gate-turn-completed"]').exists()).toBe(false)
    expect(bad.text()).toContain('interrupted')
    expect(bad.find('[data-testid="thought-summary-state"]').attributes('data-state')).toBe(
      'interrupted',
    )
    expect(bad.find('[data-testid="thought-summary-state"]').text()).toContain('已中断')
    expect(bad.find('[data-testid="thought-summary-state"]').text()).not.toContain('已完成')
    bad.unmount()
  })

  // g2.1: failure body + interrupted shares cancel UI; never Done/已完成.
  it('revise failure stream text + interrupted never shows 已完成/Done', async () => {
    const fail = mountGate({
      thinking: false,
      streamThought: '半截思考',
      streamText: '(复审修改失败:acp chat idle timeout after 10m0s)',
      interrupted: true,
      streamCompletedAt: null,
    })
    await flushPromises()
    expect(fail.text()).toContain('复审修改失败')
    expect(fail.find('[data-testid="gate-turn-completed"]').exists()).toBe(false)
    expect(fail.text()).not.toMatch(/\bDone\b/)
    expect(fail.find('[data-testid="thought-summary-state"]').attributes('data-state')).toBe(
      'interrupted',
    )
    expect(fail.find('[data-testid="thought-summary-state"]').text()).toContain('已中断')
    expect(fail.find('[data-testid="thought-summary-state"]').text()).not.toContain('已完成')
    fail.unmount()
  })

  it('idle (not thinking, no completed) hides stream panel', async () => {
    const wrapper = mountGate({
      thinking: false,
      streamText: '残留',
      streamThought: '残留思考',
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="gate-react-stream"]').exists()).toBe(false)
    wrapper.unmount()
  })
})

describe('ReviewComposer nested ClarifyChat delivery', () => {
  it('reports no chat in gate mode and the nested ClarifyChat in clarify mode', async () => {
    const gate = mountGate({ thinking: true })
    await flushPromises()
    expect((gate.vm as any).isChatReady?.()).toBe(false)
    gate.unmount()
    const clarify = mountClarify()
    await flushPromises()
    expect((clarify.vm as any).isChatReady?.()).toBe(true)
    clarify.unmount()
  })

  it('exposes isSessionBusy from nested ClarifyChat (g1.3)', async () => {
    const wrapper = mountClarify()
    await flushPromises()
    const vm = wrapper.vm as any
    expect(typeof vm.isSessionBusy).toBe('function')
    expect(vm.isSessionBusy()).toBe(false)
    feedDialogue('run-1', 'react-1', {
      busy: true,
      rows: [
        { role: 'human', text: '还是有很多直角按钮和面板啊', at: '1', turnId: 't1' },
        { role: 'agent', text: '', at: '2', turnId: 't1', streaming: true },
      ],
      turns: [runningTurn('t1', { text: '还是有很多直角按钮和面板啊' })],
    })
    await flushPromises()
    expect(vm.isSessionBusy()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(true)
    wrapper.unmount()
  })
})

describe('ReviewComposer gate review semantics (send + confirm)', () => {
  it('shows 发送 + 确认并流转, not 打回/通过', async () => {
    const wrapper = mountGate()
    await flushPromises()
    expect(wrapper.find('[data-testid="review-composer-send"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="review-composer-pass"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="review-composer-send"]').attributes('aria-label')).toBe('发送')
    expect(wrapper.find('[data-testid="review-composer-send"]').text()).not.toContain('发送')
    expect(wrapper.find('[data-testid="review-composer-pass"]').text()).toContain('确认并流转')
    expect(wrapper.text()).not.toContain('打回修改')
    expect(wrapper.text()).not.toContain('通过并流转')
    wrapper.unmount()
  })

  it('gate toolbar swaps a faded send icon for a stop icon while busy', async () => {
    const idle = mountGate()
    await flushPromises()
    const send = idle.get('[data-testid="review-composer-send"]')
    expect((send.element as HTMLButtonElement).disabled).toBe(true)
    expect(send.findComponent({ name: 'Icon' }).props('name')).toBe('chat-send')
    expect(idle.find('[data-testid="gate-react-cancel"]').exists()).toBe(false)
    expect(idle.find('[data-testid="paragraph-input-attach"]').exists()).toBe(true)
    expect(idle.get('[data-testid="composer-shell-footer"]').find('[data-testid="review-composer-pass"]').exists()).toBe(
      true,
    )
    idle.unmount()

    const busy = mountGate({ thinking: true })
    await flushPromises()
    expect(busy.find('[data-testid="review-composer-send"]').exists()).toBe(false)
    const stop = busy.get('[data-testid="gate-react-cancel"]')
    expect(stop.attributes('aria-label')).toBe('Cancel')
    expect(stop.attributes('title')).toBe('Cancel')
    expect(stop.text()).not.toContain('Cancel')
    expect(stop.findComponent({ name: 'Icon' }).props('name')).toBe('chat-stop')
    await stop.trigger('click')
    expect(busy.emitted('cancel')).toBeTruthy()
    busy.unmount()

    const withDraft = mount(ReviewComposer, {
      props: { mode: 'gate', thinking: true, canReject: true, canPass: true, draft: '改一下' },
      global: gateGlobals(),
    })
    await flushPromises()
    expect(withDraft.find('[data-testid="gate-react-cancel"]').exists()).toBe(true)
    const draftSend = withDraft.get('[data-testid="review-composer-send"]')
    expect(draftSend.attributes('aria-label')).toBe('发送')
    expect((draftSend.element as HTMLButtonElement).disabled).toBe(false)
    withDraft.unmount()

    const allowEmpty = mount(ReviewComposer, {
      props: {
        mode: 'gate',
        thinking: true,
        canReject: true,
        canPass: true,
        rejectAllowEmpty: true,
        draft: '',
      },
      global: gateGlobals(),
    })
    await flushPromises()
    expect(allowEmpty.find('[data-testid="gate-react-cancel"]').exists()).toBe(true)
    expect((allowEmpty.get('[data-testid="review-composer-send"]').element as HTMLButtonElement).disabled).toBe(false)
    allowEmpty.unmount()

    const textOnly = mount(ReviewComposer, {
      props: { mode: 'gate', canReject: true, canPass: true, textOnly: true },
      global: gateGlobals(),
    })
    await flushPromises()
    expect(textOnly.find('[data-testid="paragraph-input-attach"]').exists()).toBe(false)
    expect(textOnly.find('[data-testid="review-composer-send"]').exists()).toBe(true)
    textOnly.unmount()
  })

  it('cold session unmounts input/send and omits cold note/hint; confirm remains', async () => {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const wrapper = mount(ReviewComposer, {
      props: {
        mode: 'gate',
        canReject: false,
        canPass: true,
        coldSession: true,
      },
      global: {
        plugins: [i18n],
        stubs: { Icon: true, ParagraphInput: true, AnnotationChip: true, ClarifyChat: true },
      },
    })
    await flushPromises()
    // plan g4.2: cold silent — no note/hint, no ParagraphInput/send (incl. disabled)
    expect(wrapper.find('[data-testid="review-composer-send"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="review-composer-pass"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="review-composer-pass"]').text()).toContain('确认并流转')
    expect(wrapper.find('[data-testid="review-composer-cold-note"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="review-composer-footer-hint"]').exists()).toBe(false)
    expect(wrapper.findComponent({ name: 'ParagraphInput' }).exists()).toBe(false)
    expect(wrapper.text()).not.toMatch(/ReAct|热会话|就地改|恢复热会话|无法继续就地改码/)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('hot session keeps send and has no cold note', async () => {
    const wrapper = mountGate()
    await flushPromises()
    // plan g4.2: hot path — send present, no cold note
    expect(wrapper.find('[data-testid="review-composer-send"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="review-composer-pass"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="review-composer-cold-note"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="review-composer-footer-hint"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="review-composer-footer-hint"]').classes().join(' ')).toContain(
      '[overflow-wrap:anywhere]',
    )
    // g2.1 walkthrough: gate action row already flex-wrap; send/confirm min-w-0 so they
    // wrap instead of colliding with ParagraphInput (buttons stay below input).
    expect(wrapper.findComponent({ name: 'ParagraphInput' }).exists()).toBe(true)
    const send = wrapper.find('[data-testid="review-composer-send"]')
    expect(send.classes().join(' ')).not.toMatch(/\bflex-1\b/)
    expect(wrapper.get('[data-testid="composer-shell-box"]').find('[data-testid="review-composer-send"]').exists()).toBe(
      true,
    )
    expect(wrapper.get('[data-testid="composer-shell-footer"]').find('[data-testid="review-composer-pass"]').exists()).toBe(
      true,
    )
    expect(wrapper.get('[data-testid="review-composer-pass"]').classes().join(' ')).toContain('h-9')
    wrapper.unmount()
  })

  it('emits send/finish only (no reject/pass dual-channel)', async () => {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const w = mount(ReviewComposer, {
      props: {
        mode: 'gate',
        canReject: true,
        canPass: true,
        rejectAllowEmpty: true,
        draft: '',
      },
      global: {
        plugins: [i18n],
        stubs: { Icon: true, ParagraphInput: true, AnnotationChip: true, ClarifyChat: true },
      },
    })
    await flushPromises()
    await w.find('[data-testid="review-composer-send"]').trigger('click')
    expect(w.emitted('send')).toBeTruthy()
    expect(w.emitted('reject')).toBeFalsy()
    await w.find('[data-testid="review-composer-pass"]').trigger('click')
    expect(w.emitted('finish')).toBeTruthy()
    expect(w.emitted('pass')).toBeFalsy()
    w.unmount()
  })
})

describe('ReviewComposer share panel entry removed', () => {
  it('does not render Agent-area open-share entry (plan g1.1 / g3.1)', async () => {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const wrapper = mount(ReviewComposer, {
      props: {
        mode: 'review',
        runId: 'run-1',
        nodeId: 'implement',
        iteration: 1,
        turns: [],
        done: false,
        active: true,
      },
      global: {
        plugins: [i18n],
        stubs: { Icon: true, ParagraphInput: true, AnnotationChip: true, ClarifyChat: true },
      },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="review-composer-share-panel"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="review-composer-open-share"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('clarify mode also has no Agent-area share entry', async () => {
    const wrapper = mountClarify()
    await flushPromises()
    expect(wrapper.find('[data-testid="review-composer-share-panel"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="review-composer-open-share"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('clarify mode shows 确认并流转', async () => {
    const wrapper = mountClarify({ nodeId: 'clarify_1' })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-confirm-flow"]').text()).toContain('确认并流转')
    wrapper.unmount()
  })
})

describe('ReviewComposer page control status', () => {
  it('shows this user\'s page-control state only once it is known', async () => {
    const hidden = mountClarify()
    await flushPromises()
    expect(hidden.find('[data-testid="page-control-status"]').exists()).toBe(false)
    hidden.unmount()

    const paused = mountClarify({ pageControl: 'paused' })
    await flushPromises()
    expect(paused.get('[data-testid="page-control-status"]').text()).toContain('已暂停')
    await paused.setProps({ pageControl: 'offline' })
    expect(paused.get('[data-testid="page-control-status"]').text()).toContain('未连接')
    paused.unmount()
  })
})
