// @vitest-environment happy-dom
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createI18n } from 'vue-i18n'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import commonEn from '@/locales/en/common.json'
import pagesEn from '@/locales/en/pages.json'
import { i18n } from '@/lib/shared/i18n'
import { loadLocaleMessages } from '@/lib/shared/loadLocaleMessages'
import { featureHttp } from '@/plugins/api'
import type { AgentPart, ClarifyImage, ClarifyTurn, DialogueOutcome, ReactAnnotation } from '@/lib/shared/types'
import ClarifyChat from './ClarifyChat.vue'
import { acceptConfirmFlowDialog } from '@/test/acceptConfirmFlowDialog'
import { LIVE_CARD_HOST, createLiveStore, type LiveCardHost } from '@/lib/inbox/liveVariants'
import { clearDialogues } from '@/lib/chat/dialogueStore'
import { endedTurn, feedDialogue, orphanTurn, queuedTurn, runningTurn, type RowInput } from '@/test/dialogueKit'
import { withoutReference, withoutWorkspaceChanges } from '@/test/plugins'

enableAutoUnmount(afterEach)
afterEach(() => {
  document.body.replaceChildren()
  clearDialogues()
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
  handoff?: { phase: 'pending' | 'done'; at: string; target?: string } | null
  seedHumanText?: string
  seedHumanImages?: { data: string; mimeType: string; name?: string }[]
  hideFinish?: boolean
  sendLabel?: string
  sendRequest?: (text: string, images: ClarifyImage[], annotations: ReactAnnotation[], clientMessageId?: string) => Promise<boolean>
  liveHost?: LiveCardHost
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
      handoff: opts.handoff ?? null,
      seedHumanText: opts.seedHumanText ?? '',
      seedHumanImages: opts.seedHumanImages ?? [],
      hideFinish: opts.hideFinish ?? false,
      sendLabel: opts.sendLabel,
      sendRequest: opts.sendRequest,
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

async function clickSend(wrapper: ReturnType<typeof mountChat>) {
  const sendBtn = wrapper.find('[data-testid="clarify-send-icon"], [data-testid="clarify-send-label"]')
  expect(sendBtn.exists()).toBe(true)
  await sendBtn.trigger('click')
  await flushPromises()
}

function feed(spec: Parameters<typeof feedDialogue>[2]) {
  return feedDialogue('run-1', 'react-1', spec)
}

/** clientMessageId of the nth @send this chat emitted. */
function sentId(wrapper: ReturnType<typeof mountChat>, n = 0): string {
  return wrapper.emitted('send')![n]![3] as string
}

/** Turn t1: the human `text` (this chat's first send, when there is one) and its reply rows. */
function turnRows(wrapper: ReturnType<typeof mountChat>, text: string, agent: Partial<RowInput>[]): RowInput[] {
  const clientMessageId = wrapper.emitted('send')?.[0]?.[3] as string | undefined
  return [
    { role: 'human', text, at: '2026-07-18T00:00:00Z', turnId: 't1', clientMessageId },
    ...agent.map((a): RowInput => ({ role: 'agent', text: '', at: '2026-07-18T00:00:01Z', turnId: 't1', clientMessageId, ...a })),
  ]
}

/** The server running turn t1 with these live reply rows (default: nothing written yet). */
async function liveTurn(wrapper: ReturnType<typeof mountChat>, text: string, agent: Partial<RowInput>[] = [{ streaming: true }]) {
  feed({ busy: true, rows: turnRows(wrapper, text, agent), turns: [runningTurn('t1', { text })] })
  await flushPromises()
}

/** Turn t1 ended with outcome; its reply rows are sealed. */
async function endTurn(wrapper: ReturnType<typeof mountChat>, text: string, agent: Partial<RowInput>[], outcome: DialogueOutcome = 'ok') {
  const sealed = agent.map((a) => ({ ...a, streaming: false, phase: undefined, outcome: a.outcome ?? outcome }))
  feed({ rows: turnRows(wrapper, text, sealed), turns: [endedTurn('t1', outcome)] })
  await flushPromises()
}

function expectConfirmHidden(wrapper: ReturnType<typeof mountChat>) {
  const confirm = wrapper.find('[data-testid="clarify-confirm-flow"]')
  expect(confirm.exists() && confirm.isVisible()).toBe(false)
}

describe('ClarifyChat', () => {
  it.skipIf(withoutWorkspaceChanges)('places the latest completed turn changes in the hot composer and hides them in observe mode', async () => {
    const list = vi.spyOn(featureHttp, 'request').mockResolvedValue({
      status: 'ready',
      canRefresh: false,
      snapshot: {
        id: 'snapshot-2',
        workspace: 'workspace-1',
        capturedAt: '',
        repos: [{
          name: 'Example', directory: 'repo', branch: 'main', baseBranch: 'main', baseSha: 'before', headSha: 'after',
          added: 1, deleted: 0, fileCount: 1, files: [],
        }],
      },
    })
    try {
      const wrapper = mountChat()
      feed({
        rows: [
          { role: 'agent', text: 'Earlier changes', at: '1', turnId: 'earlier' },
          { role: 'agent', text: 'Latest changes', at: '2', turnId: 'latest' },
          { role: 'agent', text: 'Still working', at: '3', turnId: 'streaming', streaming: true },
        ],
        turns: [endedTurn('earlier', 'ok'), endedTurn('latest', 'ok'), runningTurn('streaming')],
        busy: true,
      })
      await flushPromises()
      expect(wrapper.find('[data-testid="workspace-turn-changes"]').exists()).toBe(false)
      expect(list).not.toHaveBeenCalled()
      await wrapper.setProps({ showWorkspaceChanges: true })
      await flushPromises()
      expect(list).toHaveBeenCalledWith(
        '/runs/run-1/changes?nodeId=react-1&iteration=1&scope=turn&turnId=latest',
        { signal: expect.any(AbortSignal) },
      )
      expect(wrapper.get('[data-testid="clarify-hot-actions"]').find('[data-testid="workspace-turn-changes"]').exists()).toBe(true)
      await wrapper.setProps({ observe: true })
      expect(wrapper.find('[data-testid="workspace-turn-changes"]').exists()).toBe(false)
    } finally {
      list.mockRestore()
    }
  })

  beforeEach(() => {
    sessionStorage.clear()
    vi.unstubAllGlobals()
  })

  it.skipIf(withoutReference)('renders turns and composer on active dialogue', () => {
    const turns: ClarifyTurn[] = [
      { role: 'agent', text: '你好，请描述需求', at: '2026-07-18T00:00:00Z' },
    ]
    const wrapper = mountChat({ turns })
    expect(wrapper.text()).toContain('你好，请描述需求')
    expect(wrapper.find('textarea').exists()).toBe(true)
    wrapper.unmount()
  })

  it('shows the Live card instead of the text written for the agent', () => {
    const at = '2026-07-18T00:00:00Z'
    const turns: ClarifyTurn[] = [
      { role: 'human', text: 'Live · 采用变体 1', at, live: { sid: 'sid001', op: 'accept', variant: 1, generated: true } },
      { role: 'human', text: 'Live · 放弃变体,恢复原样', at, live: { sid: 'sid001', op: 'discard' } },
      { role: 'human', text: '按钮再大一点', at, live: { sid: 'sid001', op: 'refine', variant: 2 } },
    ]
    const wrapper = mountChat({ turns, liveHost: liveHost() })
    expect(wrapper.findAll('[data-testid="live-variant-card"]')).toHaveLength(3)
    expect(wrapper.text()).not.toContain('Live · ')
    expect(wrapper.text()).toContain('按钮再大一点')
    wrapper.unmount()
  })

  it('shows each workflow reply’s own execution and token report through the shared information control', async () => {
    const at = '2026-10-28T08:00:00Z'
    const wrapper = mountChat({ turns: [
      { role: 'agent', text: 'First recorded reply', at, execution: { agentName: 'First Agent', backend: 'opencode', modelId: 'first/model' }, usage: { inputTokens: 0, outputTokens: 12, cacheReadTokens: 0, cacheWriteTokens: 0 } },
      { role: 'human', text: 'Continue', at },
      { role: 'agent', text: 'Second recorded reply', at, execution: { agentName: 'Second Agent', backend: 'codex', modelId: 'second/model' } },
    ] })
    const buttons = wrapper.findAll('[data-testid="chat-message-info"]')
    expect(buttons).toHaveLength(2)
    await buttons[0].trigger('focus'); await flushPromises()
    let panel = document.querySelector('[data-testid="chat-message-info-panel"]')!
    expect(panel.textContent).toContain('First Agent')
    expect(panel.textContent).toContain('first/model')
    expect(panel.textContent).not.toContain('second/model')
    expect(panel.querySelector('[data-testid="chat-message-token-total"]')?.textContent).toBe('12')
    await buttons[1].trigger('focus'); await flushPromises()
    panel = document.querySelector('[data-testid="chat-message-info-panel"]')!
    expect(panel.textContent).toContain('Second Agent')
    expect(panel.textContent).toContain('second/model')
    expect(panel.textContent).not.toContain('first/model')
    wrapper.unmount()
  })

  it('sends the interactive card under the agent reply in the preview drawer', () => {
    const at = '2026-07-18T00:00:00Z'
    const turns: ClarifyTurn[] = [
      { role: 'human', text: '首页加点动效', at, live: { sid: 'sid001', op: 'generate' } },
      { role: 'agent', text: '已放上 2 个候选', at },
    ]
    const wrapper = mountChat({ turns, liveHost: liveHost() })
    const cards = wrapper.findAll('[data-testid="live-variant-card"]')
    expect(cards.map((c) => c.attributes('data-side'))).toEqual(['human', 'agent'])
    expect(cards[0].find('[data-testid="live-variant-accept"]').exists()).toBe(false)
    expect(cards[1].find('[data-testid="live-variant-accept"]').exists()).toBe(true)
    expect(cards[1].findAll('[data-testid="live-variant-chip"]')).toHaveLength(2)
    wrapper.unmount()
  })

  it('keeps the controls on the request until the agent replies', () => {
    const at = '2026-07-18T00:00:00Z'
    const turns: ClarifyTurn[] = [{ role: 'human', text: '首页加点动效', at, live: { sid: 'sid001', op: 'generate' } }]
    const wrapper = mountChat({ turns, liveHost: liveHost() })
    const cards = wrapper.findAll('[data-testid="live-variant-card"]')
    expect(cards).toHaveLength(1)
    expect(cards[0].find('[data-testid="live-variant-accept"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('shows a loading request card without controls while the agent is still working on the session', () => {
    const at = '2026-07-18T00:00:00Z'
    const request: ClarifyTurn = { role: 'human', text: 'Live · 趣味细节', at, live: { sid: 'sid001', op: 'generate', generated: true } }
    for (const turns of [[request, { role: 'agent' as const, text: '我先看看结构', at }], [request]]) {
      const wrapper = mountChat({ turns, liveHost: liveHost('generating') })
      const cards = wrapper.findAll('[data-testid="live-variant-card"]')
      expect(cards.map((c) => c.attributes('data-side'))).toEqual(['human'])
      expect(cards[0].attributes('aria-busy')).toBe('true')
      expect(cards[0].find('[data-testid="live-variant-skeleton"]').exists()).toBe(true)
      expect(cards[0].find('[data-testid="live-variant-state"]').exists()).toBe(true)
      expect(cards[0].find('[data-testid="live-variant-accept"]').exists()).toBe(false)
      expect(cards[0].find('[data-testid="live-variant-chip"]').exists()).toBe(false)
      expect(wrapper.text()).not.toContain('Live · ')
      wrapper.unmount()
    }
    const ready = mountChat({ turns: [request], liveHost: liveHost() })
    expect(ready.find('[data-testid="live-variant-card"]').attributes('aria-busy')).toBeUndefined()
    expect(ready.find('[data-testid="live-variant-skeleton"]').exists()).toBe(false)
    ready.unmount()
    const streaming = mountChat({ turns: [request, { role: 'agent', text: '已放上 2 个候选', at, streaming: true }], liveHost: liveHost() })
    expect(streaming.find('[data-testid="live-variant-card"][data-side="agent"]').exists()).toBe(false)
    streaming.unmount()
  })

  it('shows no Live card on the approval page', () => {
    const at = '2026-07-18T00:00:00Z'
    const turns: ClarifyTurn[] = [
      { role: 'human', text: '首页加点动效', at, live: { sid: 'sid001', op: 'generate' } },
      { role: 'agent', text: '已放上 2 个候选', at },
      { role: 'human', text: 'Live · 继续修改变体 2', at, live: { sid: 'sid001', op: 'refine', variant: 2, prompt: '标题再大一点', generated: true } },
      { role: 'human', text: 'Live · 采用变体 1', at, live: { sid: 'sid001', op: 'accept', variant: 1, generated: true } },
    ]
    const wrapper = mountChat({ turns })
    expect(wrapper.find('[data-testid="live-variant-card"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('首页加点动效')
    expect(wrapper.text()).toContain('标题再大一点')
    expect(wrapper.text()).not.toContain('Live · ')
    expect(wrapper.findAll('[data-testid="clarify-scroller"] [data-turn-role="human"]')).toHaveLength(2)
    wrapper.unmount()
  })

  it('shows done banner and hides composer when done', () => {
    const wrapper = mountChat({ done: true, turns: [{ role: 'agent', text: '完成', at: '2026-07-18T00:00:00Z' }] })
    expect(wrapper.text()).toMatch(/交互已完成|已完成/)
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(wrapper.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('renders a stored reply as its ordered timeline instead of merged rails', async () => {
    const wrapper = mountChat({
      done: true,
      turns: [{
        role: 'agent',
        text: 'done',
        thought: 'look',
        tools: [{ title: 'Shell', status: 'completed' }],
        parts: [
          { kind: 'thought', text: 'look' },
          { kind: 'tool', title: 'Shell', status: 'completed', summary: 'ls -la' },
          { kind: 'message', text: 'found it' },
          { kind: 'tool', title: 'Write', status: 'completed' },
          { kind: 'message', text: 'done' },
        ],
        at: '2026-07-18T00:00:00Z',
      }],
    })
    const tl = wrapper.get('[data-testid="agent-timeline"]')
    expect(Array.from(tl.element.children).map((el) => el.getAttribute('data-testid'))).toEqual([
      'agent-timeline-elapsed', 'agent-timeline-rule', 'clarify-agent-message', 'chat-message-meta',
    ])
    expect(wrapper.findAll('[data-testid="clarify-agent-message"]').map((m) => m.text())).toEqual(['done'])
    expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
    await wrapper.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    expect(wrapper.findAll('[data-testid="clarify-agent-message"]').map((m) => m.text())).toEqual(['found it', 'done'])
    expect(wrapper.findAll('[data-testid="agent-tool-group"]')).toHaveLength(2)
    expect(wrapper.find('[data-testid="agent-timeline-elapsed"]').text()).not.toContain('使用了')
    const thought = wrapper.get('[data-testid="agent-timeline-thought"]')
    expect((thought.element as HTMLDetailsElement).open).toBe(false)
    expect(thought.get('[data-testid="thought-summary-state"]').attributes('data-state')).toBe('idle')
    wrapper.unmount()
  })

  it('keeps the question under the elapsed line and skips the line for a body-only reply', async () => {
    const folded = mountChat({
      turns: [{
        role: 'agent',
        text: '正文',
        at: '2026-10-20T00:03:34Z',
        startedAt: '2026-10-20T00:00:00Z',
        endedAt: '2026-10-20T00:03:34Z',
        parts: [
          { kind: 'thought', text: '先看' },
          { kind: 'message', text: '过程说明' },
          { kind: 'message', text: '正文' },
        ],
        questions: [{ id: 'q1', prompt: '选一个', options: [{ id: 'a', label: '甲' }] }],
      }],
    })
    const elapsed = folded.get('[data-testid="agent-timeline-elapsed"]')
    expect(elapsed.text()).toContain('用时 3m 34s')
    expect(folded.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
    expect(folded.find('[data-testid="agent-timeline-thought"]').exists()).toBe(false)
    expect(folded.findAll('[data-testid="clarify-agent-message"]').map((m) => m.text())).toEqual(['正文'])
    const rule = folded.get('[data-testid="agent-timeline-rule"]').element
    const msg = folded.get('[data-testid="clarify-agent-message"]').element
    const q = folded.get('[data-testid="clarify-question-prompt"]').element
    expect(rule.compareDocumentPosition(msg) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(msg.compareDocumentPosition(q) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    await folded.get('[data-testid="clarify-option-btn"]').trigger('click')
    folded.unmount()

    const bare = mountChat({
      turns: [{
        role: 'agent',
        text: '只有正文',
        at: '2026-10-20T00:00:00Z',
        startedAt: '2026-10-20T00:00:00Z',
        endedAt: '2026-10-20T00:00:42Z',
        parts: [{ kind: 'message', text: '只有正文' }],
      }],
    })
    expect(bare.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(false)
    expect(bare.find('[data-testid="agent-timeline-rule"]').exists()).toBe(false)
    expect(bare.get('[data-testid="clarify-agent-message"]').text()).toBe('只有正文')
    expect(bare.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
    bare.unmount()
  })

  it('folds a reply with a failed tool call and counts the failure on the fold line', async () => {
    const w = mountChat({
      turns: [{
        role: 'agent',
        text: '没跑通',
        at: '2026-10-20T00:03:34Z',
        startedAt: '2026-10-20T00:00:00Z',
        endedAt: '2026-10-20T00:03:34Z',
        tools: [{ title: 'Shell', status: 'failed' }],
        parts: [
          { kind: 'thought', text: '先跑测试' },
          { kind: 'tool', title: 'Shell', status: 'failed', output: 'exit 1' },
          { kind: 'message', text: '没跑通' },
        ],
      }],
    })
    const line = w.get('[data-testid="agent-timeline-elapsed"]')
    expect(line.text()).toContain('3m 34s')
    expect(line.get('[data-testid="agent-timeline-elapsed-failed"]').text()).toBe('1 个失败')
    expect(w.find('[data-testid="agent-timeline-thought"]').exists()).toBe(false)
    expect(w.get('[data-testid="clarify-agent-message"]').text()).toBe('没跑通')
    expect(w.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
    await line.trigger('click')
    expect(w.get('[data-testid="agent-tool-group"] [data-state="failed"]').text()).toContain('运行命令失败')
    w.unmount()
  })

  it('times a reloaded reply from the question it answers when it has no start/end of its own', () => {
    const w = mountChat({
      turns: [
        { role: 'human', text: '跑一下', at: '2026-10-20T00:00:00Z' },
        {
          role: 'agent',
          text: '跑完了',
          at: '2026-10-20T00:01:05Z',
          parts: [
            { kind: 'thought', text: '先看看' },
            { kind: 'message', text: '跑完了' },
          ],
        },
      ],
    })
    expect(w.get('[data-testid="agent-timeline-elapsed-time"]').text()).toContain('1m 5s')
    w.unmount()
  })

  it('shows closed hint when inactive', () => {
    const wrapper = mountChat({ active: false })
    expect(wrapper.text()).toMatch(/已关闭|不可再回复/)
    expect(wrapper.find('textarea').exists()).toBe(false)
    expect(wrapper.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('emits send when user submits text', async () => {
    const wrapper = mountChat()
    await wrapper.find('textarea').setValue('我的需求说明')
    await clickSend(wrapper)
    await flushPromises()
    expect(wrapper.emitted('send')).toBeTruthy()
    const payload = wrapper.emitted('send')![0]
    expect(payload[0]).toBe('我的需求说明')
    wrapper.unmount()
  })

  it('renders structured questions and submits choice', async () => {
    const turns: ClarifyTurn[] = [
      {
        role: 'agent',
        text: '',
        at: '2026-07-18T00:00:00Z',
        questions: [
          {
            id: 'q1',
            prompt: '选择部署方式',
            options: [
              { id: 'k8s', label: 'Kubernetes', recommended: true },
              { id: 'vm', label: '虚拟机' },
            ],
          },
        ],
      },
    ]
    const wrapper = mountChat({ turns })
    expect(wrapper.text()).toContain('选择部署方式')
    const optionBtn = wrapper.findAll('button').find((b) => b.text().includes('Kubernetes'))
    expect(optionBtn).toBeTruthy()
    expect(optionBtn!.attributes('aria-pressed')).toBe('true')
    await flushPromises()
    const submitBtn = wrapper.findAll('button').find((b) => b.text().includes('确认选择'))
    expect(submitBtn).toBeTruthy()
    await submitBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.emitted('send')).toBeTruthy()
    expect(String(wrapper.emitted('send')![0][0])).toContain('Kubernetes')
    wrapper.unmount()
  })

  const OTHER_QUESTION_TURN: ClarifyTurn = {
    role: 'agent',
    text: '',
    at: '2026-07-18T00:00:00Z',
    questions: [
      {
        id: 'q1',
        prompt: '选择部署方式',
        options: [
          { id: 'k8s', label: 'Kubernetes' },
          { id: 'vm', label: '虚拟机' },
        ],
      },
    ],
  }

  function submitChoicesBtn(wrapper: ReturnType<typeof mountChat>) {
    return wrapper.findAll('button').find((b) => b.text().includes('确认选择'))
  }

  it('other: typed text without checkbox cannot submit alone (g1.2)', async () => {
    const wrapper = mountChat({ turns: [OTHER_QUESTION_TURN] })
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('自由补充内容')
    await flushPromises()
    const submitBtn = submitChoicesBtn(wrapper)
    expect(submitBtn).toBeTruthy()
    expect((submitBtn!.element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  it('other: checked + non-empty text enables submit and appears in summary (g1.2/g1.3)', async () => {
    const wrapper = mountChat({ turns: [OTHER_QUESTION_TURN] })
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('仅其他补充')
    await flushPromises()
    const submitBtn = submitChoicesBtn(wrapper)!
    expect((submitBtn.element as HTMLButtonElement).disabled).toBe(false)
    await submitBtn.trigger('click')
    await flushPromises()
    expect(wrapper.emitted('send')).toBeTruthy()
    const sent = String(wrapper.emitted('send')![0][0])
    expect(sent).toContain('仅其他补充')
    expect(sent).not.toContain('Kubernetes')
    wrapper.unmount()
  })

  it('other: checked but empty text does not count as answered (g1.2)', async () => {
    const wrapper = mountChat({ turns: [OTHER_QUESTION_TURN] })
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await flushPromises()
    const submitBtn = submitChoicesBtn(wrapper)!
    expect((submitBtn.element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  it('other: unchecked text is omitted when option + other both present (g1.2)', async () => {
    const wrapper = mountChat({ turns: [OTHER_QUESTION_TURN] })
    const optionBtn = wrapper.findAll('button').find((b) => b.text().includes('Kubernetes'))
    await optionBtn!.trigger('click')
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('不应出现')
    await flushPromises()
    const submitBtn = submitChoicesBtn(wrapper)!
    expect((submitBtn.element as HTMLButtonElement).disabled).toBe(false)
    await submitBtn.trigger('click')
    await flushPromises()
    const sent = String(wrapper.emitted('send')![0][0])
    expect(sent).toContain('Kubernetes')
    expect(sent).not.toContain('不应出现')
    wrapper.unmount()
  })

  it('other row shows checkbox control matching question mode (g1.1)', () => {
    const wrapper = mountChat({ turns: [OTHER_QUESTION_TURN] })
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-other-row"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').classes()).toContain('rounded-full')
    wrapper.unmount()
  })

  const SINGLE_RECOMMENDED_TURN: ClarifyTurn = {
    role: 'agent',
    text: '',
    at: '2026-07-18T00:00:00Z',
    questions: [
      {
        id: 'q1',
        prompt: '选择部署方式',
        options: [
          { id: 'k8s', label: 'Kubernetes', recommended: true },
          { id: 'vm', label: '虚拟机' },
        ],
      },
    ],
  }

  function optionBtn(wrapper: ReturnType<typeof mountChat>, label: string) {
    return wrapper.findAll('[data-testid="clarify-option-btn"]').find((b) => b.text().includes(label))
  }

  function selectedSourceCount(wrapper: ReturnType<typeof mountChat>) {
    const presets = wrapper
      .findAll('[data-testid="clarify-option-btn"]')
      .filter((b) => b.attributes('aria-pressed') === 'true').length
    const other = wrapper.find('[data-testid="clarify-other-row"]').classes().includes('is-selected') ? 1 : 0
    return presets + other
  }

  it('single-select: checking other clears the preset and leaves only other selected', async () => {
    const wrapper = mountChat({ turns: [SINGLE_RECOMMENDED_TURN] })
    expect(optionBtn(wrapper, 'Kubernetes')!.attributes('aria-pressed')).toBe('true')
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await flushPromises()
    expect(optionBtn(wrapper, 'Kubernetes')!.attributes('aria-pressed')).toBe('false')
    expect(optionBtn(wrapper, '虚拟机')!.attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('[data-testid="clarify-other-row"]').classes()).toContain('is-selected')
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').find('icon-stub').exists()).toBe(true)
    expect(optionBtn(wrapper, 'Kubernetes')!.find('icon-stub').exists()).toBe(false)
    expect(selectedSourceCount(wrapper)).toBe(1)
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').classes()).toContain('rounded-full')
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('只要补充')
    await flushPromises()
    const submitBtn = submitChoicesBtn(wrapper)!
    expect((submitBtn.element as HTMLButtonElement).disabled).toBe(false)
    await submitBtn.trigger('click')
    await flushPromises()
    expect(String(wrapper.emitted('send')![0][0])).toBe('我的选择:\n- 选择部署方式 → 只要补充')
    wrapper.unmount()
  })

  it('single-select: picking a preset clears other and omits residual text', async () => {
    const wrapper = mountChat({ turns: [OTHER_QUESTION_TURN] })
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('残留说明')
    await optionBtn(wrapper, 'Kubernetes')!.trigger('click')
    await flushPromises()
    expect(optionBtn(wrapper, 'Kubernetes')!.attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="clarify-other-row"]').classes()).not.toContain('is-selected')
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').find('icon-stub').exists()).toBe(false)
    expect((wrapper.find('[data-testid="clarify-other-input"]').element as HTMLInputElement).value).toBe('残留说明')
    expect(selectedSourceCount(wrapper)).toBe(1)
    const submitBtn = submitChoicesBtn(wrapper)!
    await submitBtn.trigger('click')
    await flushPromises()
    expect(String(wrapper.emitted('send')![0][0])).toBe('我的选择:\n- 选择部署方式 → Kubernetes')
    wrapper.unmount()
  })

  it('single-select: blank other after clearing a preset cannot submit, and unchecking does not restore it', async () => {
    const wrapper = mountChat({ turns: [SINGLE_RECOMMENDED_TURN] })
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('   ')
    await flushPromises()
    expect(optionBtn(wrapper, 'Kubernetes')!.attributes('aria-pressed')).toBe('false')
    expect(selectedSourceCount(wrapper)).toBe(1)
    expect((submitChoicesBtn(wrapper)!.element as HTMLButtonElement).disabled).toBe(true)

    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-other-row"]').classes()).not.toContain('is-selected')
    expect(optionBtn(wrapper, 'Kubernetes')!.attributes('aria-pressed')).toBe('false')
    expect((wrapper.find('[data-testid="clarify-other-input"]').element as HTMLInputElement).value).toBe('   ')
    expect(selectedSourceCount(wrapper)).toBe(0)
    expect((submitChoicesBtn(wrapper)!.element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  it('single-select: adopt recommendation submits only the recommended label', async () => {
    const wrapper = mountChat({ turns: [SINGLE_RECOMMENDED_TURN] })
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('不要带上')
    await flushPromises()
    expect((submitChoicesBtn(wrapper)!.element as HTMLButtonElement).disabled).toBe(false)
    const adopt = wrapper.findAll('button').find((b) => b.text().includes('采用推荐'))
    expect(adopt).toBeTruthy()
    await adopt!.trigger('click')
    await flushPromises()
    expect(String(wrapper.emitted('send')![0][0])).toBe('我的选择:\n- 选择部署方式 → Kubernetes')
    wrapper.unmount()
  })

  it('single-select: empty other keeps confirm disabled until adopt recommendation', async () => {
    const wrapper = mountChat({ turns: [SINGLE_RECOMMENDED_TURN] })
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await flushPromises()
    expect((submitChoicesBtn(wrapper)!.element as HTMLButtonElement).disabled).toBe(true)
    const adopt = wrapper.findAll('button').find((b) => b.text().includes('采用推荐'))
    await adopt!.trigger('click')
    await flushPromises()
    expect(String(wrapper.emitted('send')![0][0])).toBe('我的选择:\n- 选择部署方式 → Kubernetes')
    wrapper.unmount()
  })

  it('single-select: focusing an unchecked other input does not paint the selected fill', async () => {
    const wrapper = mountChat({ turns: [OTHER_QUESTION_TURN] })
    const input = wrapper.find('[data-testid="clarify-other-input"]')
    await input.trigger('focus')
    await input.setValue('只是在输入')
    await flushPromises()
    const row = wrapper.find('[data-testid="clarify-other-row"]')
    expect(row.classes()).not.toContain('is-selected')
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').find('icon-stub').exists()).toBe(false)
    expect(selectedSourceCount(wrapper)).toBe(0)
    expect((submitChoicesBtn(wrapper)!.element as HTMLButtonElement).disabled).toBe(true)
    const css = readFileSync(join(dirname(fileURLToPath(import.meta.url)), '../../styles/chat.css'), 'utf8')
    expect(css).toMatch(
      /\.chat-choice-option\[aria-pressed="true"\],\s*\.chat-choice-other\.is-selected\s*\{[^}]*background:\s*rgb\(var\(--c-accent\)/,
    )
    expect(css).not.toMatch(/\.chat-choice-other:focus-within/)
    wrapper.unmount()
  })

  it('multi-select still submits presets together with other text', async () => {
    const wrapper = mountChat({
      turns: [
        {
          role: 'agent',
          text: '',
          at: '2026-07-18T00:00:00Z',
          questions: [
            {
              id: 'q2',
              prompt: '选择区域',
              allowMultiple: true,
              options: [
                { id: 'cn', label: '中国' },
                { id: 'us', label: '美国' },
              ],
            },
          ],
        },
      ],
    })
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').classes()).toContain('rounded')
    expect(wrapper.find('[data-testid="clarify-other-checkbox"]').classes()).not.toContain('rounded-full')
    await optionBtn(wrapper, '中国')!.trigger('click')
    await optionBtn(wrapper, '美国')!.trigger('click')
    await wrapper.find('[data-testid="clarify-other-checkbox"]').trigger('click')
    await wrapper.find('[data-testid="clarify-other-input"]').setValue('其他地区')
    await flushPromises()
    expect(optionBtn(wrapper, '中国')!.attributes('aria-pressed')).toBe('true')
    expect(optionBtn(wrapper, '美国')!.attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="clarify-other-row"]').classes()).toContain('is-selected')
    expect(selectedSourceCount(wrapper)).toBe(3)
    await submitChoicesBtn(wrapper)!.trigger('click')
    await flushPromises()
    expect(String(wrapper.emitted('send')![0][0])).toBe('我的选择:\n- 选择区域 → 中国、美国、其他地区')
    wrapper.unmount()
  })

  it('emits finish on early finish click', async () => {
    const wrapper = mountChat()
    const finishBtn = wrapper.find('[data-testid="clarify-confirm-flow"]')
    expect(finishBtn.text()).toContain('确认并流转')
    await finishBtn.trigger('click')
    await flushPromises()
    expect(wrapper.emitted('finish')).toBeUndefined()
    expect(document.body.querySelector('[data-testid="confirm-flow-dialog-body"]')?.textContent).toContain(
      '将接受当前已落盘产物并进入下一节点',
    )
    await acceptConfirmFlowDialog()
    expect(wrapper.emitted('finish')).toBeTruthy()
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('review mode: confirm disabled while thinking/queued (FR4 ready gate)', async () => {
    const wrapper = mountChat({ reviewMode: true })
    // Enqueue a revise: thinking/queue must block 确认并流转 until ready.
    await wrapper.find('textarea').setValue('补充修订')
    await clickSend(wrapper)
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-review-queue"]').exists()).toBe(true)
    // Busy: the single primary is 停止; 确认并流转 returns once the session is idle.
    expect(wrapper.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(wrapper.findAll('.composer-primary')).toHaveLength(1)
    expect(wrapper.find('[data-testid="clarify-confirm-hint"]').text()).toContain(
      '接受当前已落盘产物并流转（不触发 Agent）',
    )
    expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('plan g2.1: refresh of a completed turn hides the sandbox interrupt banner', async () => {
    const wrapper = mountChat({
      turns: [
        { role: 'human', text: '继续', at: '1' },
        { role: 'agent', text: '最新回复已落盘', at: '2', opId: 'g-00fccbf7-0f2' },
      ],
    })
    // The server drops a sandbox echo of the turn it already persisted.
    feedDialogue('run-1', 'react-1', {
      rows: [
        { role: 'human', text: '继续', at: '1' },
        { role: 'agent', text: '最新回复已落盘', at: '2', opId: 'g-00fccbf7-0f2' },
      ],
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-sandbox-orphan"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('最新回复已落盘')
    expect(wrapper.text()).not.toContain('平台已把它视为中断')
    wrapper.unmount()
  })

  it('plan g1.2: unnamed sandbox desync keeps abort without rewriting history', async () => {
    const wrapper = mountChat({
      reviewMode: true,
      turns: [
        { role: 'human', text: '继续', at: '1' },
        { role: 'agent', text: '最新回复已落盘', at: '2', opId: 'g-00fccbf7-0f2' },
      ],
    })
    feedDialogue('run-1', 'react-1', {
      rows: [
        { role: 'human', text: '继续', at: '1' },
        { role: 'agent', text: '最新回复已落盘', at: '2', opId: 'g-00fccbf7-0f2' },
      ],
      turns: [orphanTurn()],
      orphan: { runningOpId: '', desynced: true },
    })
    await flushPromises()
    const banner = wrapper.find('[data-testid="clarify-sandbox-orphan"]')
    expect(banner.exists()).toBe(true)
    expect(banner.text()).toContain('不再跟踪')
    expect(banner.text()).not.toContain('视为中断')
    expect(wrapper.find('[data-testid="clarify-sandbox-orphan-cancel"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('最新回复已落盘')
    wrapper.unmount()
  })

  it('plan g2.2: a different unfinished turn keeps abort without rewriting history', async () => {
    const wrapper = mountChat({
      reviewMode: true,
      turns: [
        { role: 'human', text: '继续', at: '1' },
        { role: 'agent', text: '历史已完成', at: '2', opId: 'g-done' },
      ],
    })
    feedDialogue('run-1', 'react-1', {
      rows: [
        { role: 'human', text: '继续', at: '1' },
        { role: 'agent', text: '历史已完成', at: '2', opId: 'g-done' },
      ],
      turns: [orphanTurn('g-other')],
      orphan: { runningOpId: 'g-other', desynced: false },
    })
    await flushPromises()
    const banner = wrapper.find('[data-testid="clarify-sandbox-orphan"]')
    expect(banner.exists()).toBe(true)
    expect(banner.text()).toContain('g-other')
    expect(banner.text()).toContain('不再跟踪')
    expect(banner.text()).not.toContain('视为中断')
    expect(wrapper.find('[data-testid="clarify-sandbox-orphan-cancel"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('已完成')
    expect(wrapper.text()).toContain('历史已完成')
    wrapper.unmount()
  })

  it('review mode: orphan banner cancel emits cancel while FIFO is idle', async () => {
    const wrapper = mountChat({ reviewMode: true })
    feedDialogue('run-1', 'react-1', {
      turns: [orphanTurn('oid-stuck')],
      orphan: { runningOpId: 'oid-stuck', desynced: false },
    })
    await flushPromises()
    const banner = wrapper.find('[data-testid="clarify-sandbox-orphan"]')
    expect(banner.exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
    await wrapper.find('[data-testid="clarify-sandbox-orphan-cancel"]').trigger('click')
    expect(wrapper.emitted('cancel')).toBeTruthy()
    expect(wrapper.find('[data-testid="clarify-sandbox-orphan"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('review mode: sandbox_busy error offers abort-and-confirm', async () => {
    const wrapper = mountChat({
      reviewMode: true,
      confirmError: '沙箱中仍有未结束的 Agent 回合，确认会排在它后面。请先中止该回合再确认。',
      confirmCanAbort: true,
    })
    expect(wrapper.find('[data-testid="clarify-abort-and-confirm"]').text()).toContain('中止当前回合并确认')
    await wrapper.find('[data-testid="clarify-abort-and-confirm"]').trigger('click')
    expect(wrapper.emitted('finish-abort')).toBeUndefined()
    await acceptConfirmFlowDialog()
    expect(wrapper.emitted('finish-abort')).toBeTruthy()
    wrapper.unmount()
  })

  it.each([
    { content: 'text', props: { draft: '未发送' } },
    { content: 'attachment', props: { attachments: [{ data: 'abc', mimeType: 'image/png' }] } },
    { content: 'annotation', props: { annotations: [{ label: '标题', jsonPath: 'title' }] } },
  ])('hides abort-confirm for unsent $content and restores it after clearing', async ({ props }) => {
    const wrapper = mountChat({ reviewMode: true, confirmError: 'sandbox busy', confirmCanAbort: true })
    expect(wrapper.get('[data-testid="clarify-abort-and-confirm"]').isVisible()).toBe(true)
    await wrapper.setProps(props)
    expect(wrapper.findAll('[data-testid="clarify-abort-and-confirm"]').some((button) => button.isVisible())).toBe(false)
    expect(wrapper.get('[data-testid="clarify-confirm-error"]').text()).toContain('sandbox busy')
    expect(wrapper.emitted('finish-abort')).toBeUndefined()

    await wrapper.setProps({ draft: '', attachments: [], annotations: [] })
    const abort = wrapper.get('[data-testid="clarify-abort-and-confirm"]')
    expect(abort.isVisible()).toBe(true)
    await abort.trigger('click')
    await acceptConfirmFlowDialog()
    expect(wrapper.emitted('finish-abort')).toHaveLength(1)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('returns focus to the input when an external draft hides a focused abort-confirm action', async () => {
    const wrapper = mountChat({ reviewMode: true, confirmError: 'sandbox busy', confirmCanAbort: true })
    const abort = wrapper.get('[data-testid="clarify-abort-and-confirm"]')
    ;(abort.element as HTMLButtonElement).focus()
    expect(document.activeElement).toBe(abort.element)
    await wrapper.setProps({ draft: '恢复的草稿' })
    await flushPromises()
    expect(wrapper.findAll('[data-testid="clarify-abort-and-confirm"]').some((button) => button.isVisible())).toBe(false)
    expect(document.activeElement).toBe(wrapper.get('[data-testid="clarify-input"]').element)
    expect(wrapper.emitted('finish-abort')).toBeUndefined()
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps abort-confirm hidden until a pending send is acknowledged even if its draft is cleared', async () => {
    let complete!: (accepted: boolean) => void
    const sendRequest = vi.fn(() => new Promise<boolean>((resolve) => { complete = resolve }))
    const wrapper = mountChat({ draft: '正在发送', reviewMode: true, confirmError: 'sandbox busy', confirmCanAbort: true, sendRequest })
    await clickSend(wrapper)
    await wrapper.get('[data-testid="clarify-input"]').setValue('')
    expect(wrapper.findAll('[data-testid="clarify-abort-and-confirm"]').some((button) => button.isVisible())).toBe(false)
    expect(wrapper.emitted('finish-abort')).toBeUndefined()

    complete(true)
    await flushPromises()
    const abort = wrapper.get('[data-testid="clarify-abort-and-confirm"]')
    expect(abort.isVisible()).toBe(true)
    await abort.trigger('click')
    await acceptConfirmFlowDialog()
    expect(wrapper.emitted('finish-abort')).toHaveLength(1)
    wrapper.unmount()
  })

  it('review mode: confirmError shows status bar and re-enables confirm', async () => {
    const wrapper = mountChat({ reviewMode: true })
    const confirmBtn = wrapper.find('[data-testid="clarify-confirm-flow"]')
    await confirmBtn.trigger('click')
    await acceptConfirmFlowDialog()
    expect((confirmBtn.element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.setProps({ confirmError: '产物契约不满足' })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-confirm-error"]').text()).toContain('产物契约不满足')
    expect((wrapper.find('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(
      false,
    )
    wrapper.unmount()
  })

  it('same confirmError leaves 校验中 until releaseConfirmPending', async () => {
    const wrapper = mountChat({
      turns: [{ role: 'agent', text: '要做登录吗', at: '2026-08-21T17:00:00+08:00' }],
    })
    const clickConfirm = async () => {
      await wrapper.find('[data-testid="clarify-confirm-flow"]').trigger('click')
      await flushPromises()
      await acceptConfirmFlowDialog()
    }
    await clickConfirm()
    expect(wrapper.text()).toContain('校验中…')
    await wrapper.setProps({ confirmError: 'react already done' })
    await flushPromises()
    expect(wrapper.text()).not.toContain('校验中…')

    await clickConfirm()
    expect(wrapper.text()).toContain('校验中…')
    await wrapper.setProps({ confirmError: 'react already done' })
    await flushPromises()
    expect(wrapper.text()).toContain('校验中…')
    ;(wrapper.vm as { releaseConfirmPending: () => void }).releaseConfirmPending()
    await flushPromises()
    const btn = wrapper.find('[data-testid="clarify-confirm-flow"]')
    expect(btn.text()).toContain('确认并流转')
    expect((btn.element as HTMLButtonElement).disabled).toBe(false)
    expect(wrapper.text()).not.toContain('校验中…')
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('pending host handoff keeps the confirm button on 校验中 when the same error arrives', async () => {
    const wrapper = mountChat({
      turns: [{ role: 'agent', text: '要做登录吗', at: '2026-08-21T17:00:00+08:00' }],
      handoff: { phase: 'pending', at: '2026-08-21T17:01:00+08:00' },
    })
    const btn = () => wrapper.find('[data-testid="clarify-confirm-flow"]')
    expect(btn().text()).toContain('校验中')
    expect((btn().element as HTMLButtonElement).disabled).toBe(true)
    expect(wrapper.get('[data-testid="clarify-input"]').attributes('disabled')).toBeUndefined()
    await wrapper.find('[data-testid="clarify-confirm-flow"]').trigger('click')
    await flushPromises()
    expect(document.body.querySelector('[data-testid="confirm-flow-dialog-accept"]')).toBeNull()
    expect(wrapper.emitted('finish')).toBeUndefined()
    await wrapper.setProps({ confirmError: 'react already done' })
    await flushPromises()
    expect(btn().text()).toContain('校验中')
    expect((btn().element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })

  // Approve confirm-flow uses validating chrome (not thinking「正在思考下一轮」).
  // Server can reject wrap-up; releasing validating + showing confirmError lets
  // the user retry without being stranded on a fake next-turn chat state (g2.1/g2.2).
  it('approve confirm rejection releases validating chrome and shows why', async () => {
    const wrapper = mountChat({
      turns: [{ role: 'agent', text: '要做登录吗', at: '2026-08-21T17:00:00+08:00' }],
    })
    const confirmBtn = wrapper.find('[data-testid="clarify-confirm-flow"]')
    await confirmBtn.trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('校验中…')
    await acceptConfirmFlowDialog()
    expect(wrapper.text()).toContain('校验中…')
    expect(wrapper.text()).not.toContain('Agent 正在思考下一轮')
    expect((confirmBtn.element as HTMLButtonElement).disabled).toBe(true)

    await wrapper.setProps({ confirmError: '仍有待确认问题或收尾未完成，无法确认并流转' })
    await flushPromises()

    expect(wrapper.text()).not.toContain('校验中…')
    expect(wrapper.find('[data-testid="clarify-confirm-error"]').text()).toContain(
      '无法确认并流转',
    )
    expect(
      (wrapper.find('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled,
    ).toBe(false)
    wrapper.unmount()
  })

  it('enqueue shows queue panel (not optimistic transcript bubble)', async () => {
    const anns: ReactAnnotation[] = [{ label: '需求标题', jsonPath: 'title' }]
    const wrapper = mountChat({
      annotateEnabled: true,
      annotations: anns,
      draft: '请看这里',
    })
    await clickSend(wrapper)

    expect(wrapper.emitted('send')).toBeTruthy()
    const payload = wrapper.emitted('send')![0]
    expect(payload[0]).toBe('请看这里')
    expect(payload[2]).toEqual(anns)

    // Session UX: message lives in queue panel until turn_begin
    const queue = wrapper.find('[data-testid="clarify-review-queue"]')
    expect(queue.exists()).toBe(true)
    expect(queue.text()).toContain('请看这里')
    expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
    expect(wrapper.text()).toMatch(/思考/)
    wrapper.unmount()
  })

  it('accepted send stays in the transcript before any frame, including a shorter snapshot', async () => {
    const prior: ClarifyTurn[] = [
      { role: 'human', text: '上一句', at: '1' },
      { role: 'agent', text: '上一句回复', at: '2' },
    ]
    const wrapper = mountChat({ turns: prior, draft: '直接回答' })
    await clickSend(wrapper)

    const humanTexts = () =>
      wrapper.findAll('[data-testid="clarify-human-message"]').map((node) => node.text())
    expect(humanTexts()).toContain('直接回答')

    const cmid = sentId(wrapper)
    await wrapper.setProps({
      turns: [
        { role: 'human', text: '上一句', at: '1' },
        { role: 'agent', text: '上一句回复', at: '2-refresh' },
        { role: 'agent', text: '旁路刷新', at: '9' },
      ],
    })
    await flushPromises()
    expect(humanTexts().filter((text) => text.includes('直接回答'))).toHaveLength(1)

    // An idle server state that does not list the send yet keeps it on screen.
    feed({
      rows: [
        { role: 'human', text: '上一句', at: '1' },
        { role: 'agent', text: '上一句回复', at: '2-idle' },
      ],
    })
    await flushPromises()
    expect(humanTexts().filter((text) => text.includes('直接回答'))).toHaveLength(1)

    feed({
      rows: [
        { role: 'human', text: '上一句', at: '1' },
        { role: 'agent', text: '上一句回复', at: '2' },
        { role: 'human', text: '直接回答', at: '3', turnId: 't-direct', clientMessageId: cmid },
        { role: 'agent', text: '收到', at: '4', turnId: 't-direct', clientMessageId: cmid },
      ],
    })
    await flushPromises()
    expect(humanTexts().filter((text) => text.includes('直接回答'))).toHaveLength(1)
    wrapper.unmount()
  })

  it('shows a send behind a running reply once, in the queue, until its turn begins', async () => {
    const wrapper = mountChat({ draft: '排队中的请求' })
    const active: RowInput[] = [
      { role: 'human', text: '当前请求', at: '1', turnId: 'active' },
      { role: 'agent', text: '正在回复', at: '1', turnId: 'active', streaming: true },
    ]
    feed({ busy: true, rows: active, turns: [runningTurn('active', { text: '当前请求' })] })
    await flushPromises()
    await clickSend(wrapper)
    const cmid = sentId(wrapper)
    feed({
      busy: true,
      rows: active,
      turns: [runningTurn('active', { text: '当前请求' }), queuedTurn('queued', 0, { text: '排队中的请求', clientMessageId: cmid }, { clientMessageId: cmid })],
    })
    await flushPromises()
    const count = (text: string) => text.split('排队中的请求').length - 1
    expect(count(wrapper.text())).toBe(1)
    expect(count(wrapper.get('[data-testid="clarify-scroller"]').text())).toBe(0)
    expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(false)

    feed({
      busy: true,
      rows: [
        { role: 'human', text: '当前请求', at: '1', turnId: 'active' },
        { role: 'agent', text: '正在回复', at: '2', turnId: 'active' },
        { role: 'human', text: '排队中的请求', at: '3', turnId: 'queued', clientMessageId: cmid },
        { role: 'agent', text: '排队请求的回复', at: '3', turnId: 'queued', clientMessageId: cmid, streaming: true },
      ],
      turns: [endedTurn('active', 'ok'), runningTurn('queued', { text: '排队中的请求', clientMessageId: cmid }, { clientMessageId: cmid })],
    })
    await flushPromises()
    expect(count(wrapper.get('[data-testid="clarify-scroller"]').text())).toBe(1)
    expect(count(wrapper.text())).toBe(1)
    expect(wrapper.findAll('[data-testid="clarify-human-message"]').map((node) => node.text()))
      .toEqual(['当前请求', '排队中的请求'])
    wrapper.unmount()
  })

  it('keeps every assistant segment while a waiter stays queued, without a failure card for it', async () => {
    const wrapper = mountChat({ draft: '下一条请求' })
    feed({ busy: true, rows: [{ role: 'human', text: '当前请求', at: '1', turnId: 'active' }], turns: [runningTurn('active', { text: '当前请求' })] })
    await flushPromises()
    await clickSend(wrapper)
    const cmid = sentId(wrapper)
    const waiter = queuedTurn('waiting', 0, { text: '下一条请求', clientMessageId: cmid }, { clientMessageId: cmid })
    const segments: RowInput[] = [
      { role: 'human', text: '当前请求', at: '1', turnId: 'active' },
      { role: 'agent', text: '第一段回复', at: '1', turnId: 'active', handoff: true, phase: 'running' },
      { role: 'agent', text: '第二段回复', at: '1', turnId: 'active', handoff: true, phase: 'running' },
      { role: 'agent', text: '第三段回复', at: '1', turnId: 'active', streaming: true },
    ]
    feed({ busy: true, rows: segments, turns: [runningTurn('active', { text: '当前请求' }), waiter] })
    await flushPromises()
    expect(wrapper.findAll('[data-testid="clarify-agent-message"]').map((node) => node.text()))
      .toEqual(['第一段回复', '第二段回复', '第三段回复'])
    expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(false)
    const scroller = wrapper.get('[data-testid="clarify-scroller"]')
    expect(scroller.text()).not.toContain('下一条请求')

    feed({
      busy: true,
      rows: [
        ...segments.map((r) => ({ ...r, phase: undefined, streaming: false })),
        { role: 'human', text: '下一条请求', at: '2', turnId: 'waiting', clientMessageId: cmid },
        { role: 'agent', text: '下一轮的回复', at: '2', turnId: 'waiting', clientMessageId: cmid, streaming: true },
      ],
      turns: [endedTurn('active', 'ok'), runningTurn('waiting', { text: '下一条请求', clientMessageId: cmid }, { clientMessageId: cmid })],
    })
    await flushPromises()
    expect(wrapper.findAll('[data-testid="clarify-human-message"]').map((node) => node.text()))
      .toEqual(['当前请求', '下一条请求'])
    expect(wrapper.findAll('[data-testid="clarify-agent-message"]').map((node) => node.text()))
      .toEqual(['第一段回复', '第二段回复', '第三段回复', '下一轮的回复'])
    wrapper.unmount()
  })

  it.each([false, true])('keeps the active reply visible before a newly accepted waiter when persisted history includes a sealed segment: %s', async (persistedSegment) => {
    const saved: ClarifyTurn[] = [
      { role: 'human', text: '之前的请求', at: 't1' },
      { role: 'agent', text: '之前的回复', at: 't2', startedAt: '2026-10-28T13:30:00Z', endedAt: '2026-10-28T13:30:38Z' },
    ]
    const currentHuman: RowInput = { role: 'human', text: '回复信息改成统计信息', at: 't3', turnId: 'active-stats' }
    const wrapper = mountChat({ turns: [...saved, currentHuman], draft: '暗色主题感觉不太行' })
    const running = runningTurn('active-stats', { text: currentHuman.text })
    const live = (sealedSegment: boolean): RowInput[] => [
      ...saved,
      currentHuman,
      { role: 'agent', text: '已把回复信息改成统计信息。', at: 't4', turnId: 'active-stats', handoff: true, ...(sealedSegment ? {} : { phase: 'running' as const }) },
      { role: 'agent', text: '', thought: '继续检查统计信息的展示效果。', at: 't4', turnId: 'active-stats', streaming: true },
    ]
    feed({ busy: true, rows: live(false), turns: [running] })
    await flushPromises()
    await clickSend(wrapper)
    const cmid = sentId(wrapper)
    feed({
      busy: true,
      rows: live(persistedSegment),
      turns: [running, queuedTurn('queued-dark', 0, { text: '暗色主题感觉不太行', clientMessageId: cmid }, { clientMessageId: cmid })],
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="clarify-review-queue"]').text()).toContain('暗色主题感觉不太行')
    expect(wrapper.findAll('[data-testid="clarify-human-message"]').filter((node) => node.text().includes(currentHuman.text))).toHaveLength(1)
    expect(wrapper.text()).toContain('继续检查统计信息的展示效果。')
    expect(wrapper.findAll('[data-testid="clarify-busy-status"]')).toHaveLength(1)
    expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('a rejected send removes the row it just painted', async () => {
    const wrapper = mountChat({
      turns: [{ role: 'agent', text: '上一句回复', at: '1' }],
      draft: '会被拒绝',
    })
    await clickSend(wrapper)
    expect(wrapper.get('[data-testid="clarify-human-message"]').text()).toContain('会被拒绝')
    const vm = wrapper.vm as unknown as { discardLastQueued: () => void }
    vm.discardLastQueued()
    await flushPromises()
    expect(wrapper.text()).not.toContain('会被拒绝')
    wrapper.unmount()
  })

  it('accepted skip answer is in the transcript before any frame', async () => {
    const wrapper = mountChat({
      turns: [
        {
          role: 'agent',
          text: '请确认',
          at: '1',
          questions: [{ id: 'q1', prompt: '要保留吗', options: [{ id: 'a', label: '保留' }] }],
        },
      ],
      draft: '下线创建团队',
    })
    await clickSend(wrapper)
    const human = wrapper.find('[data-testid="clarify-human-message"]')
    expect(human.exists()).toBe(true)
    expect(human.text()).toContain('回答已跳过')
    expect(human.text()).toContain('下线创建团队')
    wrapper.unmount()
  })

  it('sendRequest paints on success and leaves no row when the send is refused', async () => {
    let cmid = ''
    const accepted = mountChat({ draft: '普通消息', sendRequest: async (_t, _i, _a, id) => { cmid = id!; return true } })
    await clickSend(accepted)
    expect(accepted.find('[data-testid="clarify-human-message"]').text()).toContain('普通消息')
    feed({
      rows: [
        { role: 'human', text: '普通消息', at: '1', turnId: 't1', clientMessageId: cmid },
        { role: 'agent', text: '好', at: '2', turnId: 't1', clientMessageId: cmid },
      ],
    })
    await flushPromises()
    expect(accepted.findAll('[data-testid="clarify-human-message"]')).toHaveLength(1)
    accepted.unmount()
    clearDialogues()

    const refused = mountChat({ draft: '失败消息', sendRequest: async () => false })
    await clickSend(refused)
    expect(refused.find('[data-testid="clarify-human-message"]').exists()).toBe(false)
    refused.unmount()
  })

  it('enqueue annotation-only shows queue row without transcript bubble', async () => {
    const anns: ReactAnnotation[] = [{ label: 'Hero', selector: '#hero' }]
    const wrapper = mountChat({
      annotateEnabled: true,
      annotations: anns,
    })
    await clickSend(wrapper)

    expect(wrapper.emitted('send')).toBeTruthy()
    const payload = wrapper.emitted('send')![0]
    expect(payload[0]).toBe('')
    expect(payload[2]).toEqual(anns)

    expect(wrapper.find('[data-testid="clarify-review-queue"]').exists()).toBe(true)
    expect(wrapper.findAll('.md.rounded-lg').length).toBe(0)
    expect(wrapper.text()).toMatch(/思考/)
    wrapper.unmount()
  })

  it.skipIf(withoutReference).each((['other-run', 'return-to-a'] as const).flatMap(destination =>
    [true, false].map(accepted => ({ destination, accepted }))))('a previous visit sendRequest $accepted cannot change the $destination composer or its pending send', async ({ destination, accepted }) => {
    let finishOld!: (accepted: boolean) => void
    let finishCurrent!: (accepted: boolean) => void
    const sendRequest = vi.fn().mockImplementationOnce(() => new Promise<boolean>(resolve => { finishOld = resolve }))
      .mockImplementationOnce(() => new Promise<boolean>(resolve => { finishCurrent = resolve }))
    const wrapper = mountChat({ draft: 'same text in separate visits', sendRequest })
    await clickSend(wrapper)
    await wrapper.setProps({ runId: 'run-b', draft: 'same text in separate visits' })
    if (destination === 'return-to-a') await wrapper.setProps({ runId: 'run-1' })
    await clickSend(wrapper)
    const emitted = wrapper.emitted('update:draft')?.length ?? 0
    finishOld(accepted)
    await flushPromises()
    expect(wrapper.get('[data-testid="clarify-input"]').element).toHaveProperty('value', 'same text in separate visits')
    expect(wrapper.emitted('update:draft')?.length ?? 0).toBe(emitted)
    expect(wrapper.find('[data-testid="clarify-human-message"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="clarify-send-icon"]').attributes('aria-busy')).toBe('true')
    finishCurrent(true)
    await flushPromises()
    expect(wrapper.findAll('[data-testid="clarify-human-message"]')).toHaveLength(1)
    expect(wrapper.get('[data-testid="clarify-human-message"]').text()).toContain('same text in separate visits')
    wrapper.unmount()
  })

  it('keeps queued text after composer annotations are cleared', async () => {
    const anns: ReactAnnotation[] = [{ label: '字段路径', jsonPath: 'summary' }]
    const wrapper = mountChat({
      annotateEnabled: true,
      annotations: anns,
      draft: '核对引用',
    })
    await clickSend(wrapper)

    // Parent applies composer clear from update:annotations (same as RunDetail)
    const updates = wrapper.emitted('update:annotations')
    expect(updates).toBeTruthy()
    const cleared = updates![updates!.length - 1][0] as ReactAnnotation[]
    await wrapper.setProps({ annotations: cleared, draft: '' })
    await flushPromises()

    // Composer staging cleared; queue panel still shows the enqueued text
    expect(wrapper.props('annotations')).toEqual([])
    expect(wrapper.find('[data-testid="clarify-review-queue"]').text()).toContain('核对引用')
    expect(wrapper.text()).toMatch(/思考/)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('uses the first-speaker placeholder by default', () => {
    const wrapper = mountChat()
    expect(wrapper.find('[data-testid="clarify-input"]').attributes('placeholder')).toBe('请先描述目标…')
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('uses review placeholder in reviewMode', () => {
    const wrapper = mountChat({ reviewMode: true })
    expect(wrapper.find('[data-testid="clarify-input"]').attributes('placeholder')).toBe(
      '补充批注或修改说明…',
    )
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('uses first-speaker placeholder and empty hint with no turns', () => {
    const wrapper = mountChat({ turns: null })
    const openingHint = '请先描述目标…'
    expect(wrapper.find('[data-testid="clarify-input"]').attributes('placeholder')).toBe(
      openingHint,
    )
    // Same opening hint only as placeholder — not copied into empty-hint / scroller (g2.2).
    expect(wrapper.find('[data-testid="clarify-approve-empty-hint"]').text()).toContain('先说明本次要做的目标')
    expect(wrapper.find('[data-testid="clarify-approve-empty-hint"]').text()).not.toContain(openingHint)
    const scroller = wrapper.find('[data-testid="clarify-scroller"]').text()
    expect(scroller).not.toContain('多轮 ReAct')
    expect(scroller).not.toContain('共 0 条')
    expect(scroller).not.toContain('Agent交互')
    expect(scroller).not.toContain(openingHint)
    wrapper.unmount()
  })

  it('seeds the first human bubble and hides the empty hint', () => {
    const wrapper = mountChat({
      turns: [],
      seedHumanText: '把登录做清楚',
      seedHumanImages: [{ data: 'abc', mimeType: 'image/png', name: 'shot.png' }],
    })
    expect(wrapper.find('[data-testid="clarify-approve-empty-hint"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="clarify-scroller"]').text()).toContain('把登录做清楚')
    expect(wrapper.find('[data-testid="clarify-history-image-thumb"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-confirm-flow"]').text()).toContain('确认并流转')
    wrapper.unmount()
  })

  it('seeds file chips with the first bubble and keeps them after idle queue_state', async () => {
    const wrapper = mountChat({
      turns: [],
      seedHumanText: '把登录做清楚',
      seedHumanImages: [
        { data: 'abc', mimeType: 'image/png', name: 'shot.png' },
        { data: 'QQ==', mimeType: 'application/pdf', name: 'brief.pdf' },
      ],
    })
    expect(wrapper.find('[data-testid="clarify-history-image-thumb"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-history-file-chip"]').text()).toContain('brief.pdf')
    feed({})
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-history-image-thumb"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-history-file-chip"]').text()).toContain('brief.pdf')
    feed({ rows: [{ role: 'human', text: '把登录做清楚', at: '2026-08-21T00:00:00Z' }] })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-history-image-thumb"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-history-file-chip"]').text()).toContain('brief.pdf')
    wrapper.unmount()
  })

  it('does not duplicate an image-only seed once the persisted human turn lands', async () => {
    const shot = { data: 'abc', mimeType: 'image/png', name: 'shot.png' }
    const wrapper = mountChat({
      turns: [{ role: 'human', text: '', at: '2026-08-21T00:00:00Z', images: [shot] }],
      seedHumanText: '',
      seedHumanImages: [shot],
    })
    expect(wrapper.findAll('[data-testid="clarify-history-image-thumb"]')).toHaveLength(1)
    wrapper.unmount()
  })

  function mockScrollHeight(el: HTMLTextAreaElement, height: number) {
    Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => height })
  }

  it.skipIf(withoutReference)('autoGrow: empty/single-line keeps ~40px and hides overflow', async () => {
    const wrapper = mountChat()
    const ta = wrapper.find('[data-testid="clarify-input"]').element as HTMLTextAreaElement
    mockScrollHeight(ta, 40)
    await wrapper.find('[data-testid="clarify-input"]').setValue('短句')
    await flushPromises()
    expect(ta.style.height).toBe('40px')
    expect(ta.classList.contains('overflow-y-hidden')).toBe(true)
    expect(ta.classList.contains('overflow-y-auto')).toBe(false)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('autoGrow: grows with content up to 128px max', async () => {
    const wrapper = mountChat()
    const ta = wrapper.find('[data-testid="clarify-input"]').element as HTMLTextAreaElement
    mockScrollHeight(ta, 96)
    await wrapper.find('[data-testid="clarify-input"]').setValue('第一行\n第二行\n第三行')
    await flushPromises()
    expect(ta.style.height).toBe('96px')
    expect(ta.classList.contains('overflow-y-hidden')).toBe(true)

    mockScrollHeight(ta, 200)
    await wrapper.find('[data-testid="clarify-input"]').setValue('a\n'.repeat(20))
    await flushPromises()
    expect(ta.style.height).toBe('128px')
    expect(ta.classList.contains('overflow-y-auto')).toBe(true)
    expect(ta.classList.contains('max-h-[128px]')).toBe(true)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('autoGrow: clears draft and collapses to ~40px instantly', async () => {
    const wrapper = mountChat({ draft: '多行\n内容\n说明' })
    const ta = wrapper.find('[data-testid="clarify-input"]').element as HTMLTextAreaElement
    mockScrollHeight(ta, 160)
    await wrapper.find('[data-testid="clarify-input"]').trigger('input')
    await flushPromises()
    expect(ta.style.height).toBe('128px')
    expect(ta.classList.contains('overflow-y-auto')).toBe(true)

    mockScrollHeight(ta, 40)
    await wrapper.setProps({ draft: '' })
    await flushPromises()
    expect(ta.style.height).toBe('40px')
    expect(ta.classList.contains('overflow-y-hidden')).toBe(true)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps Enter send and Shift+Enter keybinding on textarea', async () => {
    const wrapper = mountChat({ draft: '发送我' })
    const ta = wrapper.find('[data-testid="clarify-input"]')
    await ta.trigger('keydown', { key: 'Enter', shiftKey: false })
    await flushPromises()
    expect(wrapper.emitted('send')).toBeTruthy()
    expect(wrapper.emitted('send')![0][0]).toBe('发送我')
    // Shift+Enter is not bound to send (exact modifier); no extra emit
    const before = wrapper.emitted('send')!.length
    await ta.trigger('keydown', { key: 'Enter', shiftKey: true })
    await flushPromises()
    expect(wrapper.emitted('send')!.length).toBe(before)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps a tall review draft within the input height limit while hiding confirm', async () => {
    const wrapper = mountChat({ reviewMode: true, draft: 'a\n'.repeat(30) })
    const ta = wrapper.find('[data-testid="clarify-input"]').element as HTMLTextAreaElement
    mockScrollHeight(ta, 240)
    await wrapper.find('[data-testid="clarify-input"]').trigger('input')
    await flushPromises()
    expect(ta.style.height).toBe('128px')
    expectConfirmHidden(wrapper)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps the single primary action inside the input toolbar', async () => {
    const wrapper = mountChat({ sendLabel: '发送澄清回复' })
    const inputRow = wrapper.get('[data-testid="clarify-input-row"]')
    const actionRow = wrapper.get('[data-testid="clarify-action-row"]')
    expect(inputRow.find('[data-testid="clarify-input"]').exists()).toBe(true)
    expect(inputRow.find('[data-testid="clarify-attach-btn"]').exists()).toBe(true)
    expect(actionRow.get('[data-testid="clarify-confirm-flow"]').text()).toContain('确认并流转')
    expect(inputRow.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)
    expect(actionRow.find('[data-testid="clarify-send-label"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="composer-shell-footer"]').exists()).toBe(false)
    await wrapper.get('[data-testid="clarify-input"]').setValue('补充')
    const send = actionRow.get('[data-testid="clarify-send-label"]')
    expect(send.attributes('aria-label')).toBe('发送澄清回复')
    expect(send.attributes('title')).toBe('发送澄清回复')
    expect(send.text()).not.toContain('发送澄清回复')
    expect(send.findComponent({ name: 'Icon' }).props('name')).toBe('chat-send')
    expect(wrapper.find('[data-testid="clarify-input"]').classes()).toContain('composer-hint-wrap')
    wrapper.unmount()
  })

  it('keeps the wrapping review hint outside the input chrome and confirm inside the toolbar', async () => {
    const wrapper = mountChat({ reviewMode: true })
    const hint = wrapper.get('[data-testid="clarify-confirm-hint"]')
    expect(hint.classes().join(' ')).toContain('[overflow-wrap:anywhere]')
    const inputRow = wrapper.get('[data-testid="clarify-input-row"]')
    expect(inputRow.find('[data-testid="clarify-confirm-hint"]').exists()).toBe(false)
    const confirm = wrapper.get('[data-testid="clarify-action-row"]').get('[data-testid="clarify-confirm-flow"]')
    expect(confirm.classes()).toContain('h-9')
    expect(wrapper.find('[data-testid="composer-shell-footer"] [data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('idle empty draft shows only the enabled confirm button', () => {
    const wrapper = mountChat({ sendLabel: '发送回复' })
    expect(wrapper.find('[data-testid="clarify-send-label"]').exists()).toBe(false)
    expect(wrapper.findAll('.composer-primary')).toHaveLength(1)
    expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
    const confirm = wrapper.get('[data-testid="clarify-action-row"]').get('[data-testid="clarify-confirm-flow"]')
    expect(confirm.text()).toContain('确认并流转')
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    expect(wrapper.find('[data-testid="composer-shell-footer"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps a working send-only composer when the finish action is hidden', async () => {
    const wrapper = mountChat({ hideFinish: true })
    expect(wrapper.find('[data-testid="clarify-input"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    await wrapper.get('[data-testid="clarify-input"]').setValue('补充说明')
    await clickSend(wrapper)
    expect(wrapper.emitted('send')?.[0]?.[0]).toBe('补充说明')
    expect(wrapper.emitted('finish')).toBeUndefined()
    expectConfirmHidden(wrapper)
    wrapper.unmount()
  })

  it.skipIf(withoutReference).each([
    { content: 'text', props: { draft: '1' } },
    { content: 'attachment', props: { attachments: [{ data: 'abc', mimeType: 'image/png', name: 'draft.png' }] } },
    { content: 'annotation', props: { annotateEnabled: true, annotations: [{ label: '标题', jsonPath: 'title' }] } },
  ])('preserves unsent $content and hides confirm until it is cleared', async ({ props }) => {
    const wrapper = mountChat()
    const primary = wrapper.get('.composer-primary').element
    await wrapper.setProps(props)
    const modelEvents = ['update:draft', 'update:attachments', 'update:annotations']
    const updatesBefore = modelEvents.map((event) => wrapper.emitted(event)?.length ?? 0)
    expectConfirmHidden(wrapper)
    // Same button morphs into 发送 — never a second button, never a finish.
    expect(wrapper.findAll('.composer-primary')).toHaveLength(1)
    expect(wrapper.get('.composer-primary').element).toBe(primary)
    expect(wrapper.get('.composer-primary').attributes('data-kind')).toBe('send')

    expect(wrapper.emitted('finish')).toBeUndefined()
    expect(wrapper.emitted('send')).toBeUndefined()
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe(props.draft ?? '')
    expect(wrapper.props('attachments')).toEqual(props.attachments ?? [])
    expect(wrapper.props('annotations')).toEqual(props.annotations ?? [])
    expect(modelEvents.map((event) => wrapper.emitted(event)?.length ?? 0)).toEqual(updatesBefore)

    await wrapper.setProps({ draft: '', attachments: [], annotations: [] })
    const confirm = wrapper.get('[data-testid="clarify-confirm-flow"]')
    expect(confirm.isVisible()).toBe(true)
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    await confirm.trigger('click')
    await acceptConfirmFlowDialog()
    expect(wrapper.emitted('finish')).toHaveLength(1)
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps focus on the morphing primary when an external draft turns confirm into send', async () => {
    const wrapper = mountChat()
    const confirm = wrapper.get('[data-testid="clarify-confirm-flow"]')
    ;(confirm.element as HTMLButtonElement).focus()
    expect(document.activeElement).toBe(confirm.element)

    await wrapper.setProps({ draft: '外部恢复的草稿' })
    await flushPromises()
    expectConfirmHidden(wrapper)
    const input = wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement
    // The focused button is the same element, now 发送 — focus is not dropped.
    expect(document.activeElement).toBe(confirm.element)
    expect(confirm.attributes('data-kind')).toBe('send')
    expect(input.value).toBe('外部恢复的草稿')
    expect(wrapper.emitted('finish')).toBeUndefined()
    expect(wrapper.emitted('send')).toBeUndefined()
    wrapper.unmount()
  })

  it('keeps confirm available for whitespace without treating it as a sendable draft', async () => {
    const wrapper = mountChat({ draft: ' \n\t ' })
    const confirm = wrapper.get('[data-testid="clarify-confirm-flow"]')
    expect(confirm.isVisible()).toBe(true)
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    expect(wrapper.find('[data-testid="clarify-send-icon"]').exists()).toBe(false)
    await confirm.trigger('click')
    await acceptConfirmFlowDialog()
    expect(wrapper.emitted('finish')).toHaveLength(1)
    expect(wrapper.emitted('send')).toBeUndefined()
    wrapper.unmount()
  })

  it.skipIf(withoutReference).each([
    { accepted: true, result: 'accepted' },
    { accepted: false, result: 'rejected' },
  ])('updates confirm visibility after an $result send without losing a rejected draft', async ({ accepted }) => {
    let complete!: (ok: boolean) => void
    const sendRequest = vi.fn((..._args: [string, ClarifyImage[], ReactAnnotation[], string?]) => new Promise<boolean>((resolve) => { complete = resolve }))
    const wrapper = mountChat({ draft: '1', sendRequest })
    expectConfirmHidden(wrapper)
    await clickSend(wrapper)
    expect(sendRequest).toHaveBeenCalledWith('1', [], [], expect.any(String))
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('1')
    expectConfirmHidden(wrapper)
    const send = wrapper.get('[data-testid="clarify-send-icon"]')
    expect(send.attributes('aria-busy')).toBe('true')
    expect(send.attributes('aria-label')).toBe(common.common.buttons.sending)
    expect(send.attributes('title')).toBe(common.common.buttons.sending)
    expect((send.element as HTMLButtonElement).disabled).toBe(true)
    expect(send.findComponent({ name: 'Icon' }).props('name')).toBe('spinner')

    complete(accepted)
    await flushPromises()
    expect(wrapper.emitted('finish')).toBeUndefined()
    const input = wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement
    expect(input.value).toBe(accepted ? '' : '1')
    if (accepted) {
      // The reply is already in the transcript, so the turn stays busy until it ends.
      expect(wrapper.get('[data-testid="clarify-human-message"]').text()).toContain('1')
      expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
      const cmid = sendRequest.mock.calls[0]![3] as string
      feed({
        rows: [
          { role: 'human', text: '1', at: '1', turnId: 't1', clientMessageId: cmid },
          { role: 'agent', text: '好', at: '2', turnId: 't1', clientMessageId: cmid },
        ],
        turns: [endedTurn('t1', 'ok', { clientMessageId: cmid })],
      })
      await flushPromises()
      const confirm = wrapper.get('[data-testid="clarify-confirm-flow"]')
      expect(confirm.isVisible()).toBe(true)
      expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    } else {
      expect(send.attributes('aria-busy')).toBeUndefined()
      expect(send.attributes('data-kind')).toBe('send')
      expect(send.attributes('aria-label')).toBe(pages.pages.reviewComposer.send)
      expect(send.attributes('title')).toBe(pages.pages.reviewComposer.send)
      expect(send.findComponent({ name: 'Icon' }).props('name')).toBe('chat-send')
      expect((send.element as HTMLButtonElement).disabled).toBe(false)
      expectConfirmHidden(wrapper)
      expect(wrapper.emitted('update:draft')).toBeUndefined()
    }
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps confirm hidden if the draft is cleared while its send request is pending', async () => {
    let complete!: (ok: boolean) => void
    const sendRequest = vi.fn((..._args: [string, ClarifyImage[], ReactAnnotation[], string?]) => new Promise<boolean>((resolve) => { complete = resolve }))
    const wrapper = mountChat({ draft: '1', sendRequest })
    await clickSend(wrapper)
    await wrapper.get('[data-testid="clarify-input"]').setValue('')
    expectConfirmHidden(wrapper)
    expect((wrapper.get('[data-testid="clarify-send-icon"]').element as HTMLButtonElement).disabled).toBe(true)

    complete(true)
    await flushPromises()
    expect(wrapper.get('[data-testid="clarify-human-message"]').text()).toContain('1')
    const cmid = sendRequest.mock.calls[0]![3] as string
    feed({
      rows: [
        { role: 'human', text: '1', at: '1', turnId: 't1', clientMessageId: cmid },
        { role: 'agent', text: '好', at: '2', turnId: 't1', clientMessageId: cmid },
      ],
    })
    await flushPromises()
    const confirm = wrapper.get('[data-testid="clarify-confirm-flow"]')
    expect(confirm.isVisible()).toBe(true)
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    expect(wrapper.emitted('finish')).toBeUndefined()
    wrapper.unmount()
  })

  it('keeps cold-session confirmation available despite hidden composer content', async () => {
    const wrapper = mountChat({
      active: false,
      coldSession: true,
      draft: '1',
      attachments: [{ data: 'abc', mimeType: 'image/png' }],
      annotations: [{ label: '标题', jsonPath: 'title' }],
    })
    expect(wrapper.find('[data-testid="clarify-input"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="clarify-send-icon"]').exists()).toBe(false)
    const confirm = wrapper.get('[data-testid="clarify-confirm-flow"]')
    expect(confirm.isVisible()).toBe(true)
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
    await confirm.trigger('click')
    expect(document.body.querySelector('[data-testid="confirm-flow-dialog-discard"]')).toBeNull()
    await acceptConfirmFlowDialog()
    expect(wrapper.emitted('finish')).toHaveLength(1)
    expect(wrapper.emitted('send')).toBeUndefined()
    wrapper.unmount()
  })

  it('enables the send icon when a draft, attachment, or annotation is present', async () => {
    const wrapper = mountChat({ sendLabel: '发送回复', draft: '你好' })
    expect((wrapper.get('[data-testid="clarify-send-label"]').element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.setProps({ draft: '', attachments: [{ data: 'abc', mimeType: 'image/png' }] })
    expect((wrapper.get('[data-testid="clarify-send-label"]').element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.setProps({
      attachments: [],
      annotateEnabled: true,
      annotations: [{ label: '标题', jsonPath: 'title' }],
    })
    expect((wrapper.get('[data-testid="clarify-send-label"]').element as HTMLButtonElement).disabled).toBe(false)
    wrapper.unmount()
  })

  describe('single primary action (button-states.md)', () => {
    const kinds = (w: ReturnType<typeof mountChat>) => {
      const all = w.get('[data-testid="clarify-action-row"]').findAll('.composer-primary')
      expect(all).toHaveLength(1)
      // No legacy secondary primaries next to it.
      expect(w.get('[data-testid="clarify-action-row"]').findAll('.chat-action-stop, .chat-action-primary, .chat-action-confirm')).toHaveLength(1)
      const b = all[0]!
      return { kind: b.attributes('data-kind'), disabled: (b.element as HTMLButtonElement).disabled }
    }

    it('idle, no draft, finishable → 确认并流转', () => {
      const w = mountChat()
      expect(kinds(w)).toEqual({ kind: 'confirm', disabled: false })
      w.unmount()
    })

    it('idle, no draft, finish hidden → disabled 发送', () => {
      const w = mountChat({ hideFinish: true })
      expect(kinds(w)).toEqual({ kind: 'send', disabled: true })
      w.unmount()
    })

    it('finishDisabled → disabled 确认并流转', async () => {
      const w = mountChat()
      await w.setProps({ finishDisabled: true })
      expect(kinds(w)).toEqual({ kind: 'confirm', disabled: true })
      w.unmount()
    })

    it.skipIf(withoutReference)('draft → 发送; send in flight → spinner 发送; busy → 停止; busy + draft → 发送; turn done → 确认并流转', async () => {
      let complete!: (ok: boolean) => void
      const sendRequest = vi.fn((..._args: [string, ClarifyImage[], ReactAnnotation[], string?]) => new Promise<boolean>((resolve) => { complete = resolve }))
      const w = mountChat({ sendRequest })
      const el = w.get('.composer-primary').element
      await w.get('[data-testid="clarify-input"]').setValue('第一句')
      expect(kinds(w)).toEqual({ kind: 'send', disabled: false })
      await w.get('.composer-primary').trigger('click')
      expect(kinds(w)).toEqual({ kind: 'send', disabled: true })
      expect(w.get('.composer-primary').attributes('aria-busy')).toBe('true')
      complete(true)
      await flushPromises()
      const cmid = sendRequest.mock.calls[0]![3] as string
      const human: RowInput = { role: 'human', text: '第一句', at: '1', turnId: 't1', clientMessageId: cmid }
      feed({
        busy: true,
        rows: [human, { role: 'agent', text: '处理中', at: '1', turnId: 't1', streaming: true }],
        turns: [runningTurn('t1', { text: '第一句' }, { clientMessageId: cmid })],
      })
      await flushPromises()
      expect(kinds(w)).toEqual({ kind: 'stop', disabled: false })
      await w.get('[data-testid="clarify-input"]').setValue('再补一句')
      expect(kinds(w)).toEqual({ kind: 'send', disabled: false })
      await w.get('[data-testid="clarify-input"]').setValue('')
      expect(kinds(w)).toEqual({ kind: 'stop', disabled: false })
      feed({ rows: [human, { role: 'agent', text: '处理中', at: '2', turnId: 't1' }], turns: [endedTurn('t1', 'ok', { clientMessageId: cmid })] })
      await flushPromises()
      expect(kinds(w)).toEqual({ kind: 'confirm', disabled: false })
      // Every state above reused one button element (morph, not swap).
      expect(w.get('.composer-primary').element).toBe(el)
      w.unmount()
    })
  })

  it('busy empty composer shows only the stop icon titled 停止', async () => {
    const wrapper = mountChat({ sendLabel: '发送回复', draft: '排队' })
    await clickSend(wrapper)
    expect(wrapper.find('[data-testid="clarify-send-label"]').exists()).toBe(false)
    const cancel = wrapper.get('[data-testid="clarify-review-cancel"]')
    expect(cancel.attributes('aria-label')).toBe('停止')
    expect(cancel.attributes('title')).toBe('停止')
    expect(cancel.text()).not.toContain('停止')
    expect(cancel.findComponent({ name: 'Icon' }).props('name')).toBe('chat-stop')
    await cancel.trigger('click')
    expect(wrapper.emitted('cancel')).toBeTruthy()
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('busy composer with a new draft shows only send; Esc does not stop the run', async () => {
    const wrapper = mountChat({ sendLabel: '发送回复', draft: '排队' })
    await clickSend(wrapper)
    await wrapper.find('[data-testid="clarify-input"]').setValue('再写一句')
    await flushPromises()
    const toolbar = wrapper.get('[data-testid="clarify-action-row"]')
    expect(toolbar.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
    expect(toolbar.findAll('.composer-primary')).toHaveLength(1)
    const send = toolbar.get('[data-testid="clarify-send-label"]')
    expect((send.element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.get('[data-testid="clarify-input"]').trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect(wrapper.emitted('cancel')).toBeFalsy()
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('再写一句')
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('Esc in a busy empty composer does not stop the run (same as main)', async () => {
    const wrapper = mountChat({ sendLabel: '发送回复', draft: '排队' })
    await clickSend(wrapper)
    expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
    await wrapper.get('[data-testid="clarify-input"]').trigger('keydown', { key: 'Escape' })
    await wrapper.get('[data-testid="clarify-input"]').trigger('keydown', { key: 'Esc' })
    await flushPromises()
    expect(wrapper.emitted('cancel')).toBeFalsy()
    expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('review mode send icon uses the shared send copy in zh and en', () => {
    const zh = mountChat({ reviewMode: true, draft: '修订' })
    expect(zh.get('[data-testid="clarify-send-icon"]').attributes('aria-label')).toBe('发送')
    expect(zh.find('[data-testid="clarify-send-label"]').exists()).toBe(false)
    zh.unmount()

    const i18n = createI18n({
      legacy: false,
      locale: 'en',
      messages: { en: { ...commonEn, ...pagesEn } },
    })
    const en = mount(ClarifyChat, {
      props: {
        runId: 'run-1',
        nodeId: 'react-1',
        iteration: 1,
        turns: [],
        done: false,
        active: true,
        reviewMode: true,
        draft: 'revise',
      },
      global: { plugins: [i18n], stubs: { Icon: true, ClarifyDemoFrame: true } },
    })
    expect(en.get('[data-testid="clarify-send-icon"]').attributes('aria-label')).toBe('Send')
    expect(en.get('[data-testid="clarify-send-icon"]').attributes('title')).toBe('Send')
    en.unmount()
  })

  it.skipIf(withoutReference)('shows Cancel inside the input chrome while session is busy', async () => {
    const wrapper = mountChat()
    await wrapper.find('[data-testid="clarify-input"]').setValue('排队')
    await clickSend(wrapper)
    expect(wrapper.find('[data-testid="clarify-input-row"]').find('[data-testid="clarify-review-cancel"]').exists()).toBe(
      true,
    )
    expect(wrapper.find('[data-testid="clarify-action-row"]').find('[data-testid="clarify-review-cancel"]').exists()).toBe(
      true,
    )
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('keeps an accessible attachment button and wrapping toolbar when draft is multiline', async () => {
    const wrapper = mountChat({ draft: 'line1\nline2\nline3' })
    const ta = wrapper.find('[data-testid="clarify-input"]').element as HTMLTextAreaElement
    expect(ta.tagName).toBe('TEXTAREA')
    expect(ta.value).toContain('\n')
    const attach = wrapper.get('[data-testid="clarify-attach-btn"]')
    expect(attach.element.tagName).toBe('BUTTON')
    expect(attach.attributes('type')).toBe('button')
    expect(attach.attributes('aria-label')).toBeTruthy()
    const picker = wrapper.get('input[type="file"]').element as HTMLInputElement
    const openPicker = vi.spyOn(picker, 'click').mockImplementation(() => {})
    await attach.trigger('click')
    await wrapper.get('[data-testid="clarify-plus-upload"]').trigger('click')
    expect(openPicker).toHaveBeenCalledOnce()
    openPicker.mockRestore()
    const toolbar = wrapper.get('[data-testid="clarify-action-row"]')
    expect(toolbar.classes()).toEqual(expect.arrayContaining(['min-h-11', 'shrink-0', 'flex-wrap']))
    wrapper.unmount()
  })

  function scrollerOf(wrapper: ReturnType<typeof mountChat>) {
    return wrapper.find('[data-testid="clarify-scroller"]').element as HTMLElement
  }

  /** Mock scroller metrics so near-bottom / leave-bottom can be simulated in happy-dom. */
  function mockScrollerMetrics(
    el: HTMLElement,
    opts: { scrollHeight: number; clientHeight: number; scrollTop: number },
  ) {
    let top = opts.scrollTop
    Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => opts.scrollHeight })
    Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => opts.clientHeight })
    Object.defineProperty(el, 'scrollTop', {
      configurable: true,
      get: () => top,
      set: (v: number) => {
        top = v
      },
    })
  }

  /** Drain mount enterStickSequence (nextTick + rAF second pin) before leave-bottom assertions. */
  async function settleEnterStick() {
    await flushPromises()
    await new Promise<void>((resolve) => {
      requestAnimationFrame(() => resolve())
    })
    await flushPromises()
  }

  async function leaveBottom(wrapper: ReturnType<typeof mountChat>) {
    await settleEnterStick()
    const el = scrollerOf(wrapper)
    mockScrollerMetrics(el, { scrollHeight: 800, clientHeight: 300, scrollTop: 100 })
    await wrapper.find('[data-testid="clarify-scroller"]').trigger('scroll')
    await flushPromises()
  }

  async function scrollNearBottom(wrapper: ReturnType<typeof mountChat>) {
    const el = scrollerOf(wrapper)
    mockScrollerMetrics(el, { scrollHeight: 800, clientHeight: 300, scrollTop: 760 })
    await wrapper.find('[data-testid="clarify-scroller"]').trigger('scroll')
    await flushPromises()
  }

  function agentTurn(text: string, at: string): ClarifyTurn {
    return { role: 'agent', text, at }
  }

  it('stick-to-bottom: stays put when off-bottom and new turns arrive', async () => {
    const wrapper = mountChat({
      turns: [agentTurn('历史消息', '2026-07-18T00:00:00Z')],
    })
    await leaveBottom(wrapper)
    const el = scrollerOf(wrapper)
    const before = el.scrollTop
    await wrapper.setProps({
      turns: [
        agentTurn('历史消息', '2026-07-18T00:00:00Z'),
        agentTurn('新消息', '2026-07-18T00:00:01Z'),
      ],
    })
    await flushPromises()
    expect(el.scrollTop).toBe(before)
    wrapper.unmount()
  })

  it('stick-to-bottom: auto-follows when near bottom', async () => {
    const wrapper = mountChat({
      turns: [agentTurn('历史消息', '2026-07-18T00:00:00Z')],
    })
    const el = scrollerOf(wrapper)
    mockScrollerMetrics(el, { scrollHeight: 800, clientHeight: 300, scrollTop: 760 })
    await wrapper.find('[data-testid="clarify-scroller"]').trigger('scroll')
    await flushPromises()
    await wrapper.setProps({
      turns: [
        agentTurn('历史消息', '2026-07-18T00:00:00Z'),
        agentTurn('贴底新消息', '2026-07-18T00:00:01Z'),
      ],
    })
    await flushPromises()
    // force/stick path sets scrollTop = scrollHeight
    expect(el.scrollTop).toBe(el.scrollHeight)
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('unread FAB: accumulates exact count while off-bottom', async () => {
    const wrapper = mountChat({
      turns: [agentTurn('seed', '2026-07-18T00:00:00Z')],
    })
    await leaveBottom(wrapper)
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)

    await wrapper.setProps({
      turns: [
        agentTurn('seed', '2026-07-18T00:00:00Z'),
        agentTurn('a', '2026-07-18T00:00:01Z'),
      ],
    })
    await flushPromises()
    const fab = wrapper.find('[data-testid="clarify-unread-fab"]')
    expect(fab.exists()).toBe(true)
    expect(fab.text()).toContain('1')
    expect(fab.attributes('aria-label')).toContain('1')
    expect(fab.attributes('title')).toContain('1')

    await wrapper.setProps({
      turns: [
        agentTurn('seed', '2026-07-18T00:00:00Z'),
        agentTurn('a', '2026-07-18T00:00:01Z'),
        agentTurn('b', '2026-07-18T00:00:02Z'),
        agentTurn('c', '2026-07-18T00:00:03Z'),
      ],
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').text()).toContain('3')
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('unread FAB: thinking alone does not show or increment unread', async () => {
    const wrapper = mountChat({
      turns: [agentTurn('seed', '2026-07-18T00:00:00Z')],
    })
    await leaveBottom(wrapper)
    // Simulate send-triggered thinking without new props.turns
    await wrapper.find('textarea').setValue('回复')
    // Leave bottom again after send force-stick, then re-enter off-bottom with no new turns
    await clickSend(wrapper)
    await flushPromises()
    expect(wrapper.text()).toMatch(/思考/)
    // After send we force-stick — FAB must be hidden even while thinking
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)

    await leaveBottom(wrapper)
    // Still no new props.turns → still no FAB (thinking does not count)
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('unread FAB: click clears unread and scrolls to bottom', async () => {
    const wrapper = mountChat({
      turns: [agentTurn('seed', '2026-07-18T00:00:00Z')],
    })
    await leaveBottom(wrapper)
    await wrapper.setProps({
      turns: [
        agentTurn('seed', '2026-07-18T00:00:00Z'),
        agentTurn('new', '2026-07-18T00:00:01Z'),
      ],
    })
    await flushPromises()
    const fab = wrapper.find('[data-testid="clarify-unread-fab"]')
    expect(fab.exists()).toBe(true)
    await fab.trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    expect(scrollerOf(wrapper).scrollTop).toBe(scrollerOf(wrapper).scrollHeight)
    wrapper.unmount()
  })

  it('unread FAB: manual scroll near bottom clears unread', async () => {
    const wrapper = mountChat({
      turns: [agentTurn('seed', '2026-07-18T00:00:00Z')],
    })
    await leaveBottom(wrapper)
    await wrapper.setProps({
      turns: [
        agentTurn('seed', '2026-07-18T00:00:00Z'),
        agentTurn('new', '2026-07-18T00:00:01Z'),
      ],
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(true)
    await scrollNearBottom(wrapper)
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('unread FAB: user send force-sticks and clears unread', async () => {
    const wrapper = mountChat({
      turns: [agentTurn('seed', '2026-07-18T00:00:00Z')],
      draft: '我看完了',
    })
    await leaveBottom(wrapper)
    await wrapper.setProps({
      turns: [
        agentTurn('seed', '2026-07-18T00:00:00Z'),
        agentTurn('agent-new', '2026-07-18T00:00:01Z'),
      ],
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(true)

    await clickSend(wrapper)
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    expect(scrollerOf(wrapper).scrollTop).toBe(scrollerOf(wrapper).scrollHeight)

    // Backend catch-up with user turn must not re-show FAB while stuck
    await wrapper.setProps({
      turns: [
        agentTurn('seed', '2026-07-18T00:00:00Z'),
        agentTurn('agent-new', '2026-07-18T00:00:01Z'),
        { role: 'human', text: '我看完了', at: '2026-07-18T00:00:02Z' },
      ],
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('unread FAB: shows exact three-digit count without capping', async () => {
    const seed = Array.from({ length: 5 }, (_, i) =>
      agentTurn(`t${i}`, `2026-07-18T00:00:0${i}Z`),
    )
    const wrapper = mountChat({ turns: seed })
    await leaveBottom(wrapper)
    const more = [
      ...seed,
      ...Array.from({ length: 128 }, (_, i) =>
        agentTurn(`n${i}`, `2026-07-18T01:${String(i % 60).padStart(2, '0')}:00Z`),
      ),
    ]
    await wrapper.setProps({ turns: more })
    await flushPromises()
    const fab = wrapper.find('[data-testid="clarify-unread-fab"]')
    expect(fab.exists()).toBe(true)
    expect(fab.text()).toContain('128')
    expect(fab.text()).not.toMatch(/\+|99\+/)
    expect(fab.attributes('aria-label')).toContain('128')
    wrapper.unmount()
  })

  /** Historical turns long enough that an unpinned scroller would leave latest off-screen. */
  function historyTurns(n = 12): ClarifyTurn[] {
    return Array.from({ length: n }, (_, i) =>
      agentTurn(`历史消息-${i}`, `2026-07-18T00:${String(i).padStart(2, '0')}:00Z`),
    )
  }

  /**
   * Install scroller metrics before enterStickSequence's nextTick flush, then
   * flush nextTick + sync rAF second pin (plan g2.1 / g2.2 enter evidence).
   */
  async function flushEnterStick(wrapper: ReturnType<typeof mountChat>, scrollHeight = 2000) {
    const el = scrollerOf(wrapper)
    mockScrollerMetrics(el, { scrollHeight, clientHeight: 300, scrollTop: 0 })
    await flushPromises()
    await flushPromises()
    return el
  }

  it('enter stick: mounts with history and pins latest to bottom (g2.1)', async () => {
    const rAF = vi.fn((cb: FrameRequestCallback) => {
      cb(0)
      return 0
    })
    vi.stubGlobal('requestAnimationFrame', rAF)

    const turns = historyTurns()
    const wrapper = mountChat({ turns })
    const el = await flushEnterStick(wrapper)
    expect(el.scrollTop).toBe(el.scrollHeight)
    expect(rAF).toHaveBeenCalled()
    expect(wrapper.text()).toContain('历史消息-11')
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    wrapper.unmount()
    vi.unstubAllGlobals()
  })

  it('enter stick: unmount then remount with history still pins bottom (g2.1 leave/re-enter)', async () => {
    const rAF = vi.fn((cb: FrameRequestCallback) => {
      cb(0)
      return 0
    })
    vi.stubGlobal('requestAnimationFrame', rAF)

    const turns = historyTurns()
    const first = mountChat({ turns })
    await flushEnterStick(first)
    first.unmount()

    const second = mountChat({ turns })
    const el = await flushEnterStick(second)
    expect(el.scrollTop).toBe(el.scrollHeight)
    expect(second.text()).toContain('历史消息-11')
    second.unmount()
    vi.unstubAllGlobals()
  })

  it('enter stick: session identity change force-pins twice via rAF (g2.2)', async () => {
    let height = 2000
    const rAF = vi.fn((cb: FrameRequestCallback) => {
      // Browser layout lag: scrollHeight grows before the second force pin paints.
      height = 2400
      cb(0)
      return 0
    })
    vi.stubGlobal('requestAnimationFrame', rAF)

    const turns = historyTurns()
    const wrapper = mountChat({ turns })
    const el = scrollerOf(wrapper)
    Object.defineProperty(el, 'scrollHeight', { configurable: true, get: () => height })
    Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => 300 })
    let top = 0
    Object.defineProperty(el, 'scrollTop', {
      configurable: true,
      get: () => top,
      set: (v: number) => {
        top = v
      },
    })
    await flushPromises()
    await flushPromises()
    expect(el.scrollTop).toBe(2400)
    const mountRafCalls = rAF.mock.calls.length
    expect(mountRafCalls).toBeGreaterThanOrEqual(1)

    // Leave bottom, then same-panel identity switch must force-pin again (g2.2).
    height = 1800
    top = 100
    await wrapper.find('[data-testid="clarify-scroller"]').trigger('scroll')
    await flushPromises()

    await wrapper.setProps({ runId: 'run-2', nodeId: 'react-2', iteration: 2 })
    await flushPromises()
    await flushPromises()
    expect(el.scrollTop).toBe(2400)
    expect(rAF.mock.calls.length).toBeGreaterThan(mountRafCalls)
    expect(wrapper.find('[data-testid="clarify-unread-fab"]').exists()).toBe(false)
    wrapper.unmount()
    vi.unstubAllGlobals()
  })

  describe('running turn placeholder', () => {
    it('shows the busy placeholder while a turn runs without output and drops it once idle', async () => {
      const wrapper = mountChat()
      await liveTurn(wrapper, '进行中')
      expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(true)
      expect(wrapper.findAll('[data-testid="clarify-human-message"]').map((n) => n.text())).toEqual(['进行中'])
      feed({ rows: [{ role: 'human', text: '进行中', at: '2026-07-18T00:00:00Z', turnId: 't1' }], turns: [endedTurn('t1', 'interrupted')] })
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(false)
      wrapper.unmount()
    })
  })

  describe('busy status C-tier (no air bubble)', () => {
    it('turn_begin shows 思考中… + thinking lamp placeholder (no air bubble)', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请复审')

      const placeholder = wrapper.find('[data-testid="clarify-busy-placeholder"]')
      expect(placeholder.exists()).toBe(true)
      expect(placeholder.text()).toContain('思考中')
      expect(placeholder.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      expect(placeholder.find('[data-testid="thinking-sheen"]').exists()).toBe(true)
      expect(placeholder.find('icon-stub').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-agent-message"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="agent-timeline-thought"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('thought is visible and default-open; collapses when message starts', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请复审')
      await liveTurn(wrapper, '请复审', [{ thought: '先核对边界与分轨', streaming: true }])

      const thought = wrapper.find('[data-testid="agent-timeline-thought"]')
      expect(thought.exists()).toBe(true)
      expect(thought.attributes('open')).toBeDefined()
      expect(thought.text()).toContain('先核对边界与分轨')
      expect(wrapper.find('[data-testid="thought-summary-state"]').attributes('data-state')).toBe(
        'streaming',
      )
      expect(wrapper.find('[data-testid="thought-summary-state"]').text()).toContain('思考过程')
      expect(wrapper.find('[data-testid="clarify-busy-status"]').text()).toContain('思考中')
      expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(false)

      await liveTurn(wrapper, '请复审', [{ thought: '先核对边界与分轨', text: '已核对完成', streaming: true }])

      expect(wrapper.find('[data-testid="agent-timeline-thought"]').text()).toContain('先核对边界与分轨')
      // Demo: collapse thought once message streaming starts.
      expect(wrapper.find('[data-testid="agent-timeline-thought"]').attributes('open')).toBeUndefined()
      // The shared timeline marks only the currently written step as busy.
      expect(wrapper.find('[data-testid="thought-summary-state"]').attributes('data-state')).toBe(
        'idle',
      )
      expect(wrapper.find('[data-testid="thought-summary-state"]').text()).not.toContain('已完成')
      expect(wrapper.find('[data-testid="clarify-agent-message"]').text()).toContain('已核对完成')
      expect(wrapper.find('[data-testid="clarify-busy-status"]').text()).toContain('思考中')
      expect(wrapper.find('[data-testid="clarify-busy-status"]').find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-busy-status"]').text()).not.toContain('输出中')
      expect(wrapper.find('[data-testid="clarify-stream-caret"]').exists()).toBe(true)
      wrapper.unmount()
    })

    // plan coverage: g2.1 — frontend must render full Thought (>4000 bytes), no …(truncated)
    it('renders full long thought without truncated suffix (g2.1)', async () => {
      const longThought = `${'思'.repeat(2000)}结尾标记END`
      expect(new TextEncoder().encode(longThought).length).toBeGreaterThan(4000)
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请复审', [{ thought: longThought, streaming: true }])

      const thoughtBody = wrapper.find('[data-testid="agent-timeline-thought"] .agent-thought-body')
      expect(thoughtBody.exists()).toBe(true)
      expect(thoughtBody.text()).toBe(longThought)
      expect(thoughtBody.text()).toContain('结尾标记END')
      expect(thoughtBody.text()).not.toContain('…(truncated)')
      expect(thoughtBody.text()).not.toContain('...(truncated)')
      wrapper.unmount()
    })

    // plan coverage: g2.2 — no timeline parts: flat message renders in full.
    it('renders full long flat message without truncated suffix (g2.2)', async () => {
      const longMessage = `${'回'.repeat(3000)}结尾标记END`
      expect(new TextEncoder().encode(longMessage).length).toBeGreaterThan(8000)
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请复审', [{ text: longMessage, streaming: true }])

      expect(wrapper.find('[data-testid="agent-timeline"]').exists()).toBe(true)
      const bubble = wrapper.get('[data-testid="clarify-agent-message"]')
      expect(bubble.text()).toBe(longMessage)
      expect(bubble.text()).toContain('结尾标记END')
      expect(bubble.text()).not.toContain('…(truncated)')
      expect(bubble.text()).not.toContain('...(truncated)')
      wrapper.unmount()
    })

    // plan coverage: g2.2 — timeline parts render the step text, not a second cut.
    it('renders full long timeline parts without truncated suffix (g2.2)', async () => {
      const longThought = `${'思'.repeat(3000)}思考结尾END`
      const longMessage = `${'回'.repeat(3000)}结尾标记END`
      expect(new TextEncoder().encode(longThought).length).toBeGreaterThan(8000)
      expect(new TextEncoder().encode(longMessage).length).toBeGreaterThan(8000)
      const wrapper = mountChat({
        done: true,
        turns: [{
          role: 'agent',
          text: longMessage,
          thought: longThought,
          parts: [
            { kind: 'thought', text: longThought },
            { kind: 'message', text: longMessage },
          ],
          at: '2026-07-18T00:00:00Z',
        }],
      })
      await wrapper.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
      await wrapper.get('[data-testid="agent-timeline-thought"] summary').trigger('click')
      const thought = wrapper.get('[data-testid="agent-timeline-thought"] .agent-thought-body')
      expect(thought.text()).toBe(longThought)
      expect(thought.text()).not.toContain('…(truncated)')
      const bubble = wrapper.get('[data-testid="clarify-agent-message"]')
      expect(bubble.text()).toBe(longMessage)
      expect(bubble.text()).toContain('结尾标记END')
      expect(bubble.text()).not.toContain('…(truncated)')
      expect(bubble.text()).not.toContain('...(truncated)')
      wrapper.unmount()
    })

    it('turn_done removes 思考中… status while keeping thought+message', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      const reply: Partial<RowInput>[] = [{ thought: '思考内容', text: '正文内容', streaming: true }]
      await liveTurn(wrapper, '请复审', reply)
      expect(wrapper.find('[data-testid="clarify-busy-status"]').text()).toContain('思考中')
      expect(wrapper.find('[data-testid="thinking-lamp"]').exists()).toBe(true)

      await endTurn(wrapper, '请复审', reply)
      expect(wrapper.find('[data-testid="clarify-busy-status"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-stream-caret"]').exists()).toBe(false)
      await wrapper.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
      expect(wrapper.find('[data-testid="agent-timeline-work"]').text()).toContain('思考内容')
      expect(wrapper.find('[data-testid="clarify-agent-message"]').text()).toContain('正文内容')
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      // Completed agent keeps no bottom time; the human turn still has one.
      expect(wrapper.findAll('[data-testid="clarify-turn-bottom-time"]').length).toBe(1)
      expect(wrapper.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="agent-timeline-elapsed"]').text()).not.toContain('已中断')
      wrapper.unmount()
    })

    it('historical completed turn keeps single relTime channel (no bottom time)', () => {
      const wrapper = mountChat({
        turns: [{ role: 'agent', text: '历史已完成正文', at: new Date().toISOString() }],
      })
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-turn-bottom-time"]').exists()).toBe(false)
      expect(wrapper.text()).toContain('历史已完成正文')
      expect(wrapper.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('streaming agent shows a tail status instead of bottom time / 已完成', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请复审', [{ text: '流式中正文', streaming: true }])

      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-stream-caret"]').exists()).toBe(true)
      // Only the human keeps its time; the running agent has a tail status instead.
      expect(wrapper.findAll('[data-testid="clarify-turn-bottom-time"]').length).toBe(1)
      const tail = wrapper.get('[data-turn-role="agent"] [data-testid="clarify-busy-status"]')
      expect(tail.attributes('data-state')).toBe('thinking')
      expect(tail.text()).toContain('思考中')
      expect(tail.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      expect(tail.text()).not.toContain('输出中')
      wrapper.unmount()
    })

    it('after message text, a later tool or thought stays on 思考中… with the lamp', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请复审', [{ text: '先写进度', streaming: true }])
      const tail = () => wrapper.get('[data-testid="clarify-busy-status"]')
      expect(tail().attributes('data-state')).toBe('thinking')
      expect(tail().text()).toContain('思考中')
      expect(tail().find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="clarify-agent-message"]').text()).toContain('先写进度')
      expect(wrapper.text()).not.toContain('输出中')

      await liveTurn(wrapper, '请复审', [{
        text: '先写进度',
        thought: '再核对一处',
        tools: [{ title: 'read_file', status: 'running' }],
        parts: [
          { kind: 'message', text: '先写进度' },
          { kind: 'tool', title: 'read_file', status: 'running' },
          { kind: 'thought', text: '再核对一处' },
        ],
        streaming: true,
      }])
      expect(tail().text()).toContain('思考中')
      expect(tail().find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="clarify-agent-message"]').text()).toContain('先写进度')
      expect(wrapper.find('[data-testid="agent-timeline-thought"]').text()).toContain('再核对一处')
      expect(wrapper.text()).not.toContain('输出中')
      wrapper.unmount()
    })

    it('mid-turn tools: tail shows 思考中… after the last step, no 已完成 / time until turn_done', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      const parts: AgentPart[] = [
        { kind: 'thought', text: '先读文件' },
        { kind: 'message', text: '先对齐需求。' },
        { kind: 'tool', title: '读取文件', status: 'completed' },
        { kind: 'thought', text: '再搜代码' },
        { kind: 'tool', title: '搜索代码', status: 'completed' },
      ]
      const reply: Partial<RowInput>[] = [{
        thought: '再搜代码',
        text: '先对齐需求。',
        tools: [{ title: '读取文件', status: 'completed' }, { title: '搜索代码', status: 'completed' }],
        parts,
        streaming: true,
      }]
      await liveTurn(wrapper, '请复审', reply)
      const agent = wrapper.get('[data-turn-role="agent"]')
      expect(agent.text()).not.toContain('已完成')
      expect(agent.find('[data-testid="clarify-turn-bottom-time"]').exists()).toBe(false)
      const tail = agent.get('[data-testid="clarify-busy-status"]')
      expect(tail.attributes('data-state')).toBe('thinking')
      expect(tail.text()).toContain('思考中')
      expect(tail.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      expect(agent.get('[data-testid="clarify-agent-message"]').text()).toContain('先对齐需求。')
      expect(agent.text()).not.toContain('输出中')
      // The status is the last thing in the reply (after the newest tool group).
      const html = agent.html()
      expect(html.lastIndexOf('clarify-busy-status')).toBeGreaterThan(html.lastIndexOf('agent-tool-group'))

      await endTurn(wrapper, '请复审', reply)
      const done = wrapper.get('[data-turn-role="agent"]')
      expect(done.find('[data-testid="clarify-busy-status"]').exists()).toBe(false)
      // Finished turn folds into the elapsed line (#843).
      expect(done.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(true)
      wrapper.unmount()
    })

    it('interrupted turn_done does not show 已完成 footnote', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await endTurn(wrapper, '请复审', [{ thought: '半截思考', text: '半截正文', interrupted: true }], 'interrupted')
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-interrupted"]').exists()).toBe(true)
      // interrupted is non-completed: keep bottom time (human + interrupted agent)
      expect(wrapper.findAll('[data-testid="clarify-turn-bottom-time"]').length).toBe(2)
      expect(wrapper.get('[data-testid="agent-timeline-elapsed-status"]').text()).toContain('已中断')
      expect(wrapper.get('[data-testid="agent-timeline-elapsed"]').text()).not.toContain('已完成')
      wrapper.unmount()
    })

    // g2.1: revise failure body must not look like success (live stream + history).
    it('revise failure text + interrupted turn_done does not show 已完成/Done', async () => {
      const failText = '(复审修改失败:acp chat idle timeout after 10m0s)'
      const wrapper = mountChat({ draft: '请复审', reviewMode: true })
      await clickSend(wrapper)
      await endTurn(wrapper, '请复审', [{ thought: '半截思考', text: failText, interrupted: true }], 'interrupted')
      expect(wrapper.find('[data-testid="clarify-agent-message"]').text()).toContain('复审修改失败')
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      expect(wrapper.text()).not.toMatch(/\bDone\b/)
      expect(wrapper.find('[data-testid="clarify-interrupted"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="agent-timeline-elapsed-status"]').text()).toContain('已中断')
      expect(wrapper.get('[data-testid="agent-timeline-elapsed"]').text()).not.toContain('已完成')
      wrapper.unmount()
    })

    it('historical Interrupted failure message does not show 已完成/Done', () => {
      const wrapper = mountChat({
        reviewMode: true,
        turns: [
          {
            role: 'agent',
            text: '(复审修改失败:acp chat idle timeout after 10m0s)',
            at: new Date().toISOString(),
            interrupted: true,
          },
        ],
      })
      expect(wrapper.text()).toContain('复审修改失败')
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-interrupted"]').exists()).toBe(true)
      expect(wrapper.text()).not.toMatch(/\bDone\b/)
      const summary = wrapper.find('[data-testid="thought-summary-state"]')
      if (summary.exists()) {
        expect(summary.attributes('data-state')).toBe('interrupted')
        expect(summary.text()).not.toContain('已完成')
      }
      wrapper.unmount()
    })

    it('tool_call keeps 思考中… placeholder and shows the folded tool row (no air bubble)', async () => {
      const wrapper = mountChat({ draft: '请复审' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请复审')
      await liveTurn(wrapper, '请复审', [{ tools: [{ title: 'read_file', status: 'running' }], streaming: true }])

      expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-busy-placeholder"]').text()).toContain('思考中')
      const group = wrapper.find('[data-testid="agent-tool-group"]')
      expect(group.exists()).toBe(true)
      expect(group.attributes('data-state')).toBe('running')
      expect(group.text()).toContain('读取文件')
      expect(wrapper.find('[data-testid="clarify-agent-message"]').exists()).toBe(false)

      // Cumulative snapshots replace the tool list; message lands beside it.
      await liveTurn(wrapper, '请复审', [{
        tools: [{ title: 'read_file', status: 'completed' }, { title: 'Shell', status: 'failed' }],
        text: '复审完成',
        streaming: true,
      }])
      const after = wrapper.find('[data-testid="agent-tool-group"]')
      expect(after.attributes('data-state')).toBe('failed')
      expect(after.text()).toContain('运行命令失败')
      const rows = wrapper.findAll('[data-testid="agent-tool-row"]')
      expect(rows.map((r) => r.attributes('data-state'))).toEqual(['done', 'failed'])
      expect(wrapper.find('[data-testid="clarify-agent-message"]').text()).toContain('复审完成')
      wrapper.unmount()
    })

    it.each([
      { field: 'output', value: 'line one\nline two', testId: 'agent-tool-output', expected: 'line two' },
      { field: 'input', value: 'npm run test:changed', testId: 'agent-tool-input', expected: 'npm run test:changed' },
      { field: 'summary', value: 'running changed tests', testId: 'agent-tool-summary', expected: 'running changed tests' },
      { field: 'durationMs', value: 2500, testId: 'agent-tool-duration', expected: '2.5s' },
    ])('updates a running tool when only its $field changes in the cumulative snapshot', async ({ field, value, testId, expected }) => {
      const wrapper = mountChat()
      const initial: AgentPart = {
        kind: 'tool', title: 'Shell', status: 'in_progress',
        input: 'npm test', output: 'line one', summary: 'running tests', durationMs: 1000,
      }
      const snapshot = (part: AgentPart): Partial<RowInput>[] => [
        { tools: [{ title: 'Shell', status: 'in_progress' }], parts: [part], streaming: true },
      ]
      await liveTurn(wrapper, 'run the tests', snapshot(initial))
      await wrapper.get('[data-testid="agent-tool-row-toggle"]').trigger('click')
      expect(wrapper.get('[data-testid="agent-tool-output"]').text()).toBe('line one')

      await liveTurn(wrapper, 'run the tests', snapshot({ ...initial, [field]: value }))
      expect(wrapper.get(`[data-testid="${testId}"]`).text()).toContain(expected)
      expect(wrapper.findAll('[data-testid="agent-tool-row"]')).toHaveLength(1)
      expect(wrapper.get('[data-testid="agent-tool-row"]').attributes('data-state')).toBe('running')
      expect(wrapper.find('[data-testid="clarify-busy-status"]').exists()).toBe(true)
      wrapper.unmount()
    })

    it('renders persisted tools in the shared settled reply fold', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: '已改好',
            at: new Date().toISOString(),
            tools: [{ title: 'write', status: 'completed' }],
          },
        ],
      })
      await wrapper.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
      const group = wrapper.find('[data-testid="agent-tool-group"]')
      expect(group.exists()).toBe(true)
      expect(group.attributes('data-state')).toBe('done')
      expect(group.find('[data-testid="agent-tool-label"]').text()).toBe('写入文件')
      wrapper.unmount()
    })
  })

  describe('human bubble keeps tag text', () => {
    const tags = ['script', 'style', 'iframe', 'noscript', 'xmp'] as const

    it('shows the prefix and the text inside each tag without a live element', () => {
      for (const tag of tags) {
        const text = `28Error: <${tag}>\n正文不应消失\n</${tag}>`
        const wrapper = mountChat({
          turns: [{ role: 'human', text, at: '2026-07-28T00:00:00Z' }],
        })
        const bubble = wrapper.get('[data-testid="clarify-human-message"]')
        expect(bubble.text()).toContain('28Error:')
        expect(bubble.text()).toContain('正文不应消失')
        expect(bubble.text()).toContain(`<${tag}>`)
        expect(bubble.text()).toContain(`</${tag}>`)
        expect(bubble.element.querySelector(tag)).toBeNull()
        expect(wrapper.element.querySelector('script')).toBeNull()
        wrapper.unmount()
      }
    })
  })

  describe('assistant markdown keeps tag text', () => {
    const reply = '说明如下：<script>关键步骤</script>\n\n**加粗**\n\n```js\nconst x = 1\n```'

    function expectReply(bubble: { text: () => string; find: (q: string) => { text: () => string }; element: Element }) {
      expect(bubble.text()).toContain('关键步骤')
      expect(bubble.text()).toContain('<script>')
      expect(bubble.find('strong').text()).toBe('加粗')
      expect(bubble.find('code').text()).toContain('const x = 1')
      expect(bubble.element.querySelector('script')).toBeNull()
    }

    it('renders a finished reply with bold and code still intact', () => {
      const wrapper = mountChat({
        turns: [{ role: 'agent', text: reply, at: '2026-07-18T00:00:00Z' }],
      })
      expectReply(wrapper.get('[data-testid="clarify-agent-message"]'))
      wrapper.unmount()
    })

    it('keeps the same text while the reply is streaming and after it ends', async () => {
      const wrapper = mountChat({ draft: '请看日志' })
      await clickSend(wrapper)
      await liveTurn(wrapper, '请看日志', [{ text: reply, streaming: true }])
      expect(wrapper.find('[data-testid="agent-timeline"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-busy-status"]').text()).toContain('思考中')
      expect(wrapper.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-busy-status"]').text()).not.toContain('输出中')
      expectReply(wrapper.get('[data-testid="clarify-agent-message"]'))

      await endTurn(wrapper, '请看日志', [{ text: reply }])
      expect(wrapper.find('[data-testid="clarify-busy-status"]').exists()).toBe(false)
      expectReply(wrapper.get('[data-testid="clarify-agent-message"]'))
      wrapper.unmount()
    })
  })

  describe('human history image AppModal preview (g4)', () => {
    const PNG_A = 'AAAApreviewA'
    const PNG_B = 'BBBBpreviewB'

    it('shows a wide history image in full proportion and still opens the preview', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'human',
            text: '页面截图',
            at: '2026-07-28T00:00:00Z',
            images: [{ data: PNG_A, mimeType: 'image/png', name: 'wide.png' }],
          },
        ],
      })
      const thumb = wrapper.get('[data-testid="clarify-history-image-thumb"]')
      expect(thumb.classes().join(' ')).not.toMatch(/\bh-20\b/)
      expect(thumb.classes().join(' ')).not.toMatch(/\bw-20\b/)
      const img = thumb.get('img')
      expect(img.classes()).toContain('object-contain')
      expect(img.classes()).not.toContain('object-cover')
      await thumb.trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-image-preview-img"]').attributes('src')).toBe(
        `data:image/png;base64,${PNG_A}`,
      )
      wrapper.unmount()
    })

    it('opens AppModal with title fallback「图片」and closes via × / backdrop (g4.1)', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'human',
            text: '修改 你到底看了项目吗',
            at: '2026-07-28T00:00:00Z',
            images: [{ data: PNG_A, mimeType: 'image/png' }],
          },
        ],
      })
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(false)
      const thumb = wrapper.find('[data-testid="clarify-history-image-thumb"]')
      expect(thumb.exists()).toBe(true)
      expect(thumb.classes().join(' ')).toMatch(/hover:border-accent/)
      expect(thumb.text()).toContain('点击放大')
      await thumb.trigger('click')
      await flushPromises()

      const modal = wrapper.find('[data-testid="clarify-image-preview-modal"]')
      expect(modal.exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-image-preview-title"]').text()).toBe('图片预览 · 图片')
      const previewImg = wrapper.find('[data-testid="clarify-image-preview-img"]')
      expect(previewImg.exists()).toBe(true)
      expect(previewImg.attributes('src')).toBe(`data:image/png;base64,${PNG_A}`)

      await wrapper.find('[data-testid="clarify-image-preview-close"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(false)

      await thumb.trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(true)
      await wrapper.find('[data-testid="clarify-image-preview-backdrop"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('multi-image opens only the clicked index label「图片 N」(g4.2)', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'human',
            text: '两张附图',
            at: '2026-07-28T00:00:00Z',
            images: [
              { data: PNG_A, mimeType: 'image/png' },
              { data: PNG_B, mimeType: 'image/png' },
            ],
          },
        ],
      })
      const thumbs = wrapper.findAll('[data-testid="clarify-history-image-thumb"]')
      expect(thumbs).toHaveLength(2)
      await thumbs[1].trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-title"]').text()).toBe('图片预览 · 图片 2')
      expect(wrapper.find('[data-testid="clarify-image-preview-img"]').attributes('src')).toBe(
        `data:image/png;base64,${PNG_B}`,
      )
      expect(wrapper.find('[data-testid="clarify-image-preview-prev"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-image-preview-next"]').exists()).toBe(false)

      await wrapper.find('[data-testid="clarify-image-preview-close"]').trigger('click')
      await flushPromises()
      await thumbs[0].trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-title"]').text()).toBe('图片预览 · 图片 1')
      expect(wrapper.find('[data-testid="clarify-image-preview-img"]').attributes('src')).toBe(
        `data:image/png;base64,${PNG_A}`,
      )
      wrapper.unmount()
    })

    it('agent history thumbs stay locked; composer drafts open preview (g2.2 / g2.3)', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: '请附图',
            at: '2026-07-28T00:00:00Z',
            images: [{ data: PNG_A, mimeType: 'image/png' }],
          },
        ],
        attachments: [{ data: PNG_B, mimeType: 'image/png', name: '草稿图.png' }],
      })
      expect(wrapper.find('[data-testid="clarify-history-image-thumb"]').exists()).toBe(false)
      const agentThumb = wrapper.find('[data-testid="clarify-agent-image-thumb"]')
      expect(agentThumb.exists()).toBe(true)
      expect(agentThumb.text()).toContain('不可预览')
      expect(agentThumb.text()).not.toContain('点击放大')
      await agentThumb.trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(false)

      const draftThumb = wrapper.find('[data-testid="clarify-draft-image-thumb"]')
      expect(draftThumb.exists()).toBe(true)
      expect(draftThumb.text()).toContain('点击放大')
      expect(draftThumb.text()).not.toContain('不可预览')
      await draftThumb.trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-image-preview-title"]').text()).toBe('图片预览 · 草稿图.png')
      expect(wrapper.find('[data-testid="clarify-image-preview-img"]').attributes('src')).toBe(
        `data:image/png;base64,${PNG_B}`,
      )
      await wrapper.find('[data-testid="clarify-image-preview-close"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-draft-image-thumb"]').exists()).toBe(true)
      wrapper.unmount()
    })

    it('shows load-failed placeholder and still closes (f8)', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'human',
            text: '坏图',
            at: '2026-07-28T00:00:00Z',
            images: [{ data: PNG_A, mimeType: 'image/png' }],
          },
        ],
      })
      await wrapper.find('[data-testid="clarify-history-image-thumb"]').trigger('click')
      await flushPromises()
      await wrapper.find('[data-testid="clarify-image-preview-img"]').trigger('error')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-failed"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-image-preview-failed"]').text()).toContain('图片加载失败')
      expect(wrapper.find('[data-testid="clarify-image-preview-img"]').exists()).toBe(false)
      await wrapper.find('[data-testid="clarify-image-preview-close"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-image-preview-modal"]').exists()).toBe(false)
      wrapper.unmount()
    })
  })

  /**
   * Demo「修复后」长链折行：人类/Agent 走全局 .md；思考块单独补 anywhere。
   * plan g3.1 / g3.2 — href 不变，思考容器带 [overflow-wrap:anywhere]。
   */
  describe('long URL wrap (Demo after / plan g3)', () => {
    const LONG_URL =
      'http://blobs.example.com/api/blobs/333932fedb2e4ce9a1b7c8d0e2f4567890abcdef1234567890abcdef1234'

    it('human bubble shows the full URL as text and can wrap (g3.1/f1)', () => {
      const wrapper = mountChat({
        turns: [{ role: 'human', text: LONG_URL, at: '2026-07-18T00:00:00Z' }],
      })
      const bubble = wrapper.get('[data-testid="clarify-human-message"]')
      expect(bubble.text()).toBe(LONG_URL)
      expect(bubble.find('.chat-prose').exists()).toBe(true)
      expect(bubble.classes().join(' ')).toContain('overflow-wrap:anywhere')
      wrapper.unmount()
    })

    it('agent .md + shared thought fold preserve the full long URL and wrapping', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: `产物地址：${LONG_URL}`,
            thought: `url=${LONG_URL}\n无需改 API`,
            at: '2026-07-18T00:00:00Z',
          },
        ],
      })
      const agentMsg = wrapper.find('[data-testid="clarify-agent-message"]')
      expect(agentMsg.exists()).toBe(true)
      expect(agentMsg.classes()).toContain('md')
      const agentLink = agentMsg.find('a')
      expect(agentLink.exists()).toBe(true)
      expect(agentLink.attributes('href')).toBe(LONG_URL)

      await wrapper.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
      await wrapper.get('[data-testid="agent-timeline-thought"] summary').trigger('click')
      const thoughtBody = wrapper.get('[data-testid="agent-timeline-thought"] .agent-thought-body')
      expect(thoughtBody.exists()).toBe(true)
      expect(thoughtBody.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)
      expect(thoughtBody.classes()).toContain('break-words')
      expect(thoughtBody.text()).toContain(LONG_URL)
      wrapper.unmount()
    })
  })

  describe('authoritative idle clears sticky thinking (plan g1/g4.1)', () => {
    it.skipIf(withoutReference)('ghost queued + turn_begin(with id) + turn_done → thinking/Cancel/confirm idle', async () => {
      const wrapper = mountChat({ reviewMode: true, draft: '请按意见修改' })
      await wrapper.find('textarea').setValue('请按意见修改')
      await clickSend(wrapper)
      expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-review-queue"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="clarify-human-message"]').text()).toContain('请按意见修改')
      expect(wrapper.text()).toContain('Agent 正在思考下一轮')

      const vm = wrapper.vm as unknown as { isSessionBusy: () => boolean }
      await liveTurn(wrapper, '请按意见修改', [{ text: '已按意见改完', streaming: true }])
      expect(wrapper.text()).toContain('已按意见改完')
      // Live turn hides「思考下一轮」(condition requires liveAgentIdx < 0).
      expect(wrapper.text()).not.toContain('Agent 正在思考下一轮')

      await endTurn(wrapper, '请按意见修改', [{ text: '已按意见改完' }])

      expect(wrapper.text()).not.toContain('Agent 正在思考下一轮')
      expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-review-queue"]').exists()).toBe(false)
      expect(vm.isSessionBusy()).toBe(false)
      const confirm = wrapper.find('[data-testid="clarify-confirm-flow"]')
      expect(confirm.exists()).toBe(true)
      expect((confirm.element as HTMLButtonElement).disabled).toBe(false)
      wrapper.unmount()
    })

    it('an idle server state after a reply with a body leaves the chat idle', async () => {
      const wrapper = mountChat({ reviewMode: true })
      const vm = wrapper.vm as unknown as { isSessionBusy: () => boolean }
      await liveTurn(wrapper, '改标题', [{ text: '标题已改', streaming: true }])
      await endTurn(wrapper, '改标题', [{ text: '标题已改' }])
      expect(wrapper.text()).not.toContain('Agent 正在思考下一轮')
      expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
      expect(vm.isSessionBusy()).toBe(false)
      expect((wrapper.find('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(
        false,
      )
      wrapper.unmount()
    })

    it('real remaining queue via queue_state keeps busy (no false idle)', async () => {
      const wrapper = mountChat({ reviewMode: true })
      const vm = wrapper.vm as unknown as { isSessionBusy: () => boolean }
      feed({ busy: true, turns: [queuedTurn('q2', 0, { text: '第二条意见' })] })
      await flushPromises()
      expect(wrapper.find('[data-testid="clarify-review-queue"]').text()).toContain('第二条意见')
      expect(wrapper.text()).toContain('Agent 正在思考下一轮')
      expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
      expect(vm.isSessionBusy()).toBe(true)
      // One primary only: busy shows 停止, so 确认并流转 is not rendered.
      expect(wrapper.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('real remaining id waiter + turn_done keeps busy until authoritative idle', async () => {
      const wrapper = mountChat({ reviewMode: true })
      const vm = wrapper.vm as unknown as { isSessionBusy: () => boolean }
      const waiter = queuedTurn('q2', 0, { text: '第二条意见' })
      feed({ busy: true, rows: turnRows(wrapper, '第一条意见', [{ text: '第一轮已改完', streaming: true }]), turns: [runningTurn('t1'), waiter] })
      await flushPromises()

      // The first turn ended; the server still holds the waiter.
      const settled = turnRows(wrapper, '第一条意见', [{ text: '第一轮已改完' }])
      feed({ busy: true, rows: settled, turns: [endedTurn('t1', 'ok'), waiter] })
      await flushPromises()

      // Must NOT synthesize idle while real id waiter remains (review v1/v2).
      expect(wrapper.find('[data-testid="clarify-review-queue"]').text()).toContain('第二条意见')
      expect(wrapper.text()).toContain('Agent 正在思考下一轮')
      expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
      expect(vm.isSessionBusy()).toBe(true)
      // One primary only: busy shows 停止, so 确认并流转 is not rendered.
      expect(wrapper.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)

      feed({ rows: settled, turns: [endedTurn('t1', 'ok'), endedTurn('q2', 'dropped')] })
      await flushPromises()
      expect(wrapper.text()).not.toContain('Agent 正在思考下一轮')
      expect(wrapper.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
      expect(vm.isSessionBusy()).toBe(false)
      expect((wrapper.find('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(
        false,
      )
      wrapper.unmount()
    })
  })

  describe('choice card answered from transcript not sessionStorage', () => {
    const deployQ: ClarifyTurn = {
      role: 'agent',
      text: '',
      at: '2026-07-18T00:00:00Z',
      questions: [
        {
          id: 'q1',
          prompt: '选择部署方式',
          options: [
            { id: 'k8s', label: 'Kubernetes', recommended: true },
            { id: 'vm', label: '虚拟机' },
          ],
        },
      ],
    }

    function submitChoices(wrapper: ReturnType<typeof mountChat>) {
      return wrapper.findAll('button').find((b) => b.text().includes('确认选择'))
    }

    async function pickAndSubmit(wrapper: ReturnType<typeof mountChat>, label: string) {
      const optionBtn = wrapper.findAll('button').find((b) => b.text().includes(label))
      expect(optionBtn).toBeTruthy()
      if (optionBtn!.attributes('aria-pressed') !== 'true') {
        await optionBtn!.trigger('click')
        await flushPromises()
      }
      const submitBtn = submitChoices(wrapper)
      expect(submitBtn).toBeTruthy()
      await submitBtn!.trigger('click')
      await flushPromises()
    }

    it('stale sessionStorage key does not hide a new prompt with reused q1', () => {
      sessionStorage.setItem(
        'clarify.submitted.run-1.react-1.1.q1',
        JSON.stringify({ text: '我的选择:\n- 旧题面 → 旧答案' }),
      )
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: '',
            at: '2026-08-26T00:00:00Z',
            questions: [
              {
                id: 'q1',
                prompt: '片段如何落地为模板?',
                options: [
                  { id: 'a', label: '6 个独立模板', recommended: true },
                  { id: 'b', label: '合并模板' },
                ],
              },
            ],
          },
        ],
      })
      expect(wrapper.text()).toContain('片段如何落地为模板?')
      expect(submitChoices(wrapper)?.exists()).toBe(true)
      expect(wrapper.text()).not.toContain('旧答案')
      expect(wrapper.text()).not.toContain('我的选择')
      wrapper.unmount()
    })

    it('persisted choice after this round hides the interactive card', () => {
      const wrapper = mountChat({
        turns: [
          deployQ,
          { role: 'human', text: '我的选择:\n- 选择部署方式 → Kubernetes', at: '2026-07-18T00:01:00Z' },
        ],
      })
      expect(submitChoices(wrapper)).toBeUndefined()
      wrapper.unmount()
    })

    it('turn_begin then turn_done without persisted catch-up does not flash the card', async () => {
      const wrapper = mountChat({ turns: [deployQ] })
      await pickAndSubmit(wrapper, 'Kubernetes')
      expect(wrapper.emitted('send')).toBeTruthy()
      expect(submitChoices(wrapper)).toBeUndefined()

      const sent = String(wrapper.emitted('send')![0][0])
      const cmid = sentId(wrapper)
      const human: RowInput = { role: 'human', text: sent, at: '2026-07-18T00:01:00Z', turnId: 'srv-choice', clientMessageId: cmid }
      feed({ busy: true, rows: [deployQ, human, { role: 'agent', text: '', at: '2026-07-18T00:01:00Z', turnId: 'srv-choice', streaming: true }], turns: [runningTurn('srv-choice', { text: sent }, { clientMessageId: cmid })] })
      await flushPromises()
      expect(submitChoices(wrapper)).toBeUndefined()
      feed({ rows: [deployQ, human], turns: [endedTurn('srv-choice', 'interrupted', { clientMessageId: cmid })] })
      await flushPromises()
      expect(submitChoices(wrapper)).toBeUndefined()
      wrapper.unmount()
    })

    it('discardLastQueued after failed send restores the card', async () => {
      const wrapper = mountChat({ turns: [deployQ] })
      await pickAndSubmit(wrapper, 'Kubernetes')
      expect(submitChoices(wrapper)).toBeUndefined()

      const vm = wrapper.vm as unknown as { discardLastQueued: () => void }
      vm.discardLastQueued()
      await flushPromises()
      expect(submitChoices(wrapper)?.exists()).toBe(true)
      wrapper.unmount()
    })
  })

  // plan g2.1 / f1–f3: choice summary width chain — every answer remains readable.
  describe('choice summary long-answer wrap (g1.1/g1.2/g2.1)', () => {
    const longAnswer =
      '先设计 token 体系(--ci 语义层 + 清理硬编码 hex 与像素),再抽出共享组件与布局约束，不把长句撕出气泡。'
    const noSpaceToken =
      'Harness--dsw-alias-tokens-with-very-long-continuous-css-classname-and--ci-flag'

    it('long answer and question carry min-w-0 max-w-full overflow-wrap:anywhere (g1.1/g1.2)', () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'human',
            text: `我的选择:\n- 重构路径怎么走? → ${longAnswer}`,
            at: '2026-08-30T00:00:00Z',
          },
        ],
      })
      const summary = wrapper.find('[data-testid="clarify-choice-summary"]')
      expect(summary.exists()).toBe(true)
      expect(summary.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full']))

      const row = wrapper.find('[data-testid="clarify-choice-row"]')
      expect(row.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full']))

      const q = row.find('.chat-response-question')
      expect(q.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full', 'break-words']))
      expect(q.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)

      const answer = wrapper.find('[data-testid="clarify-choice-answer"]')
      expect(answer.exists()).toBe(true)
      expect(answer.text()).toBe(longAnswer)
      expect(answer.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full', 'break-words']))
      expect(answer.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)
      wrapper.unmount()
    })

    it('no-space token answer still gets overflow-wrap:anywhere (g2.1)', () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'human',
            text: `我的选择:\n- 视觉风格的目标是什么? → ${noSpaceToken}`,
            at: '2026-08-30T00:00:00Z',
          },
        ],
      })
      const answer = wrapper.find('[data-testid="clarify-choice-answer"]')
      expect(answer.text()).toBe(noSpaceToken)
      expect(answer.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)
      expect(answer.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full', 'break-words']))
      wrapper.unmount()
    })

    it('multiple short answers remain independent values with wrap constraints (f3/g2.1)', () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'human',
            text:
              '我的选择:\n- 这次「UI 统一/优化」覆盖哪些卡片? → Domain、Certificate、COS、TKE、CVM、CLB',
            at: '2026-08-30T00:00:00Z',
          },
        ],
      })
      const answers = wrapper.findAll('[data-testid="clarify-choice-answer"]')
      expect(answers).toHaveLength(6)
      expect(answers.map((a) => a.text())).toEqual([
        'Domain',
        'Certificate',
        'COS',
        'TKE',
        'CVM',
        'CLB',
      ])
      for (const a of answers) {
        expect(a.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full', 'break-words']))
        expect(a.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)
      }
      const wrapBox = wrapper.find('[data-testid="clarify-choice-row"] .flex.flex-wrap')
      expect(wrapBox.classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full']))
      wrapper.unmount()
    })
  })

  // plan g1.1 / g1.2 / g2.1 — option button + history recommended chip wrap (screenshot path labels)
  describe('option label and recommended chip wrap (g1.1/g1.2/g2.1)', () => {
    const longPathLabel =
      '不挂 /；数据盘挂 /data，再 bind-mount 到 /root/.cache、/root/.npm、/root/.m2、/root/go/pkg/mod、/var/lib/docker、/var/lib/'
    const noSpacePath =
      '/root/.cache/very-long-continuous-token-without-spaces-that-must-break-inside-card'

    it('interactive option label wraps with min-w-0 flex-1 overflow-wrap:anywhere (g1.1/g2.1)', () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: '',
            at: '2026-09-15T00:00:00Z',
            questions: [
              {
                id: 'q-disk',
                prompt: 'CVM 数据盘怎么挂？',
                options: [
                  { id: 'bind', label: longPathLabel, recommended: true },
                  { id: 'root', label: '直接挂 /' },
                ],
              },
            ],
          },
        ],
      })
      const labels = wrapper.findAll('[data-testid="clarify-option-label"]')
      expect(labels.length).toBeGreaterThanOrEqual(1)
      const longLabel = labels.find((el) => el.text() === longPathLabel)
      expect(longLabel).toBeTruthy()
      expect(longLabel!.classes()).toEqual(expect.arrayContaining(['min-w-0', 'flex-1', 'break-words']))
      expect(longLabel!.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)

      const prompt = wrapper.find('[data-testid="clarify-question-prompt"]')
      expect(prompt.exists()).toBe(true)
      expect(prompt.classes()).toEqual(expect.arrayContaining(['min-w-0', 'break-words']))
      expect(prompt.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)

      const shortLabel = labels.find((el) => el.text() === '直接挂 /')
      expect(shortLabel).toBeTruthy()
      expect(shortLabel!.text()).toBe('直接挂 /')
      expect(shortLabel!.classes()).toEqual(expect.arrayContaining(['min-w-0', 'flex-1', 'break-words']))
      wrapper.unmount()
    })

    it('no-space path option label still gets overflow-wrap:anywhere (g2.1/f3)', () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: '',
            at: '2026-09-15T00:00:00Z',
            questions: [
              {
                id: 'q-path',
                prompt: '缓存目录',
                options: [{ id: 'p1', label: noSpacePath, recommended: true }],
              },
            ],
          },
        ],
      })
      const label = wrapper.find('[data-testid="clarify-option-label"]')
      expect(label.text()).toBe(noSpacePath)
      expect(label.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)
      expect(label.classes()).toEqual(expect.arrayContaining(['min-w-0', 'flex-1', 'break-words']))
      wrapper.unmount()
    })

    it('history recommended chip wraps with max-w-full overflow-wrap:anywhere (g1.2/g2.1)', () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: '',
            at: '2026-09-15T00:00:00Z',
            questions: [
              {
                id: 'q-disk',
                prompt: 'CVM 数据盘怎么挂？',
                options: [
                  { id: 'bind', label: longPathLabel, recommended: true },
                  { id: 'root', label: '直接挂 /' },
                ],
              },
            ],
          },
          {
            role: 'human',
            text: `我的选择:\n- CVM 数据盘怎么挂？ → ${longPathLabel}`,
            at: '2026-09-15T00:01:00Z',
          },
        ],
      })
      const chip = wrapper.find('[data-testid="clarify-recommended-chip"]')
      expect(chip.exists()).toBe(true)
      expect(chip.text()).toContain(longPathLabel)
      expect(chip.classes()).toEqual(
        expect.arrayContaining(['max-w-full', 'min-w-0', 'break-words', 'inline-flex']),
      )
      expect(chip.classes().join(' ')).toMatch(/overflow-wrap:anywhere/)
      // interactive option buttons gone in readonly history
      expect(wrapper.find('[data-testid="clarify-option-btn"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('short option still fully visible and selectable (g2.1)', async () => {
      const wrapper = mountChat({
        turns: [
          {
            role: 'agent',
            text: '',
            at: '2026-09-15T00:00:00Z',
            questions: [
              {
                id: 'q1',
                prompt: '选择部署方式',
                options: [
                  { id: 'k8s', label: 'Kubernetes', recommended: true },
                  { id: 'vm', label: '虚拟机' },
                ],
              },
            ],
          },
        ],
      })
      const short = wrapper
        .findAll('[data-testid="clarify-option-label"]')
        .find((el) => el.text() === 'Kubernetes')
      expect(short).toBeTruthy()
      expect(short!.text()).toBe('Kubernetes')
      await wrapper.findAll('[data-testid="clarify-option-btn"]')[1]!.trigger('click')
      await flushPromises()
      await wrapper.findAll('[data-testid="clarify-option-btn"]')[0]!.trigger('click')
      await flushPromises()
      const submitBtn = wrapper.findAll('button').find((b) => b.text().includes('确认选择'))
      expect(submitBtn).toBeTruthy()
      await submitBtn!.trigger('click')
      await flushPromises()
      expect(wrapper.emitted('send')).toBeTruthy()
      expect(String(wrapper.emitted('send')![0][0])).toContain('Kubernetes')
      wrapper.unmount()
    })
  })

  describe('empty fail card + retry (plan g1.1 / g1.2 / g2.3)', () => {
    it('persisted empty agent shows failure card and retry (plan g1.1)', () => {
      const wrapper = mountChat({
        turns: [
          { role: 'human', text: '做登录', at: 't1' },
          { role: 'agent', text: '', at: 't2', outcome: 'empty' },
        ],
      })
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').text()).toContain('本轮没有输出')
      expect(wrapper.find('[data-testid="clarify-empty-fail-desc"]').text()).toContain(
        '可重试上一轮',
      )
      expect(wrapper.find('[data-testid="clarify-empty-fail-retry"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('success body has 已完成 and no retry (plan g1.2)', () => {
      const wrapper = mountChat({
        turns: [
          { role: 'human', text: '做登录', at: 't1' },
          { role: 'agent', text: '好的，开始对齐。', at: 't2' },
        ],
      })
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      expect(wrapper.text()).toContain('好的，开始对齐。')
      expect(wrapper.find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-empty-fail-retry"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('interrupted (已中断) is not an empty-fail retry card (plan g2.3)', () => {
      const wrapper = mountChat({
        turns: [
          { role: 'human', text: '做登录', at: 't1' },
          { role: 'agent', text: '(已中断)', at: 't2', interrupted: true },
        ],
      })
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-empty-fail-retry"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('done session keeps failure visible without clickable retry (plan g1.2)', () => {
      const wrapper = mountChat({
        done: true,
        turns: [
          { role: 'human', text: '做登录', at: 't1' },
          { role: 'agent', text: '', at: 't2', outcome: 'empty' },
        ],
      })
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-empty-fail-retry"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('empty-fail buried under a later turn keeps card but no retry (retryLast trailing-only)', () => {
      const wrapper = mountChat({
        turns: [
          { role: 'human', text: '做登录', at: 't1' },
          { role: 'agent', text: '', at: 't2', outcome: 'empty' },
          { role: 'human', text: '下一条', at: 't3' },
          { role: 'agent', text: '好的，开始对齐。', at: 't4' },
        ],
      })
      expect(wrapper.findAll('[data-testid="clarify-empty-fail"]')).toHaveLength(1)
      expect(wrapper.find('[data-testid="clarify-empty-fail-retry"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="clarify-turn-completed"]').exists()).toBe(false)
      expect(wrapper.text()).toContain('好的，开始对齐。')
      wrapper.unmount()
    })

    it('a failed reply shows its own steps, not the 50-tool session cap', async () => {
      const wrapper = mountChat({
        turns: [
          { role: 'human', text: '继续', at: 't1' },
          {
            role: 'agent',
            text: "(澄清回复失败:exit status 1; stderr: NonRetriableError: Provider Error We're having trouble.)",
            at: 't2',
            outcome: 'failed',
            error: "exit status 1; stderr: NonRetriableError: Provider Error We're having trouble.",
            tools: Array.from({ length: 50 }, () => ({ title: 'Read', status: 'completed' })),
            parts: [
              { kind: 'tool', title: 'Read', status: 'completed' },
              { kind: 'tool', title: 'Glob', status: 'completed' },
              {
                kind: 'message',
                text: "(澄清回复失败:exit status 1; stderr: NonRetriableError: Provider Error We're having trouble.)",
              },
            ],
          },
        ],
      })
      expect(wrapper.text()).not.toContain('使用了 50 个工具')
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').classes().join(' ')).not.toContain('bg-err')
      expect(wrapper.find('[data-testid="clarify-empty-fail-title"]').text()).toBe('这一轮没有完成')
      expect(wrapper.find('[data-testid="clarify-empty-fail-desc"]').text()).toBe("We're having trouble.")
      await wrapper.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
      expect(wrapper.text()).toContain('已探索1 个文件 · 1 次搜索')
      expect(wrapper.text()).not.toContain('50 个文件')
      wrapper.unmount()
    })

    it('retry emits retry-last and does not change draft (plan g1.2)', async () => {
      const wrapper = mountChat({
        draft: 'keep-draft',
        turns: [
          { role: 'human', text: '做登录', at: 't1' },
          { role: 'agent', text: '(澄清回复失败:timeout)', at: 't2', outcome: 'failed', error: 'timeout' },
        ],
      })
      expect(wrapper.find('[data-testid="clarify-empty-fail-title"]').text()).toBe('这一轮没有完成')
      expect(wrapper.find('[data-testid="clarify-empty-fail-desc"]').text()).toBe('timeout')
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').text()).not.toContain('本轮没有输出')
      await wrapper.get('[data-testid="clarify-empty-fail-retry"]').trigger('click')
      expect(wrapper.emitted('retry-last')).toBeTruthy()
      expect(wrapper.vm.$props.draft ?? wrapper.props('draft')).toBe('keep-draft')
      wrapper.unmount()
    })

    it('a retried turn keeps one human bubble and one live slot', async () => {
      const wrapper = mountChat({
        turns: [
          { role: 'human', text: '这个按钮有问题', at: 't1' },
          { role: 'agent', text: '', at: 't2', outcome: 'empty' },
        ],
      })
      await wrapper.get('[data-testid="clarify-empty-fail-retry"]').trigger('click')
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(false)

      // The server reruns the request: its human row is the retried turn's.
      feed({
        busy: true,
        rows: [
          { role: 'human', text: '这个按钮有问题', at: 't1', turnId: 'q1' },
          { role: 'agent', text: '', at: 't3', turnId: 'q1', streaming: true },
        ],
        turns: [runningTurn('q1', { text: '这个按钮有问题' })],
      })
      await flushPromises()

      // One live slot, and the human bubble is not re-rendered a second time.
      expect(wrapper.findAll('[data-testid="clarify-busy-placeholder"]')).toHaveLength(1)
      expect(wrapper.text().split('这个按钮有问题').length - 1).toBe(1)
      wrapper.unmount()
    })

    it('live empty turn_done keeps failure card (plan g1.1)', async () => {
      const wrapper = mountChat({ draft: '做登录' })
      await liveTurn(wrapper, '做登录')
      await endTurn(wrapper, '做登录', [{ text: '' }], 'empty')
      expect(wrapper.find('[data-testid="clarify-empty-fail"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="clarify-empty-fail-retry"]').exists()).toBe(true)
      wrapper.unmount()
    })
  })
})

describe('ClarifyChat read-only Live cards (main app chat)', () => {
  const at = '2026-11-03T10:00:00Z'
  const HINT = '[data-testid="live-variant-readonly-hint"]'

  function readOnlyLive(sessions: Record<string, unknown>[] = []) {
    const live = createLiveStore()
    for (const s of sessions) live.apply(s)
    const host = { store: live.store, interactive: false, command: vi.fn(), ensure: vi.fn() }
    return { live, host }
  }
  const human = (text: string, live: NonNullable<ClarifyTurn['live']>): ClarifyTurn => ({ role: 'human', text, at, live })
  const agent = (text: string, extra: Partial<ClarifyTurn> = {}): ClarifyTurn => ({ role: 'agent', text, at, ...extra })
  const cards = (w: ReturnType<typeof mountChat>) => w.findAll('[data-testid="live-variant-card"]')
  const head = (c: ReturnType<ReturnType<typeof mountChat>['find']>) => c.get('[data-testid="live-variant-headline"]').text()
  const humanRows = (w: ReturnType<typeof mountChat>) => w.findAll('[data-testid="clarify-scroller"] [data-turn-role="human"]')
  const agentCard = (w: ReturnType<typeof mountChat>) => w.find('[data-testid="live-variant-card"][data-side="agent"]')
  const stateOf = (c: ReturnType<ReturnType<typeof mountChat>['find']>) => c.get('[data-testid="live-variant-state"]').text()

  it('shows a card for every Live operation instead of hiding the message', () => {
    const { host } = readOnlyLive([
      { sid: 'gen001', state: 'ready', summary: 'div', count: 3, variants: [{ n: 1 }, { n: 2 }, { n: 3 }] },
      { sid: 'gen002', state: 'ready', summary: 'button「提交」', count: 2 },
      { sid: 'page01', state: 'generating', summary: '页面候选', count: 3 },
      { sid: 'ins001', state: 'ready', mode: 'insert', summary: 'section「Hero」', count: 2 },
      { sid: 'str001', state: 'refining', mode: 'steer', prompt: '整体更紧凑' },
      { sid: 'ref001', state: 'refining', summary: 'div', variants: [{ n: 1 }, { n: 2 }] },
      { sid: 'ref002', state: 'refining', summary: 'div', variants: [{ n: 1 }] },
      { sid: 'acc001', state: 'accepting', variants: [{ n: 1, label: '卡片式' }] },
      { sid: 'dis001', state: 'discarding' },
      { sid: 'mnt001', state: 'failed', error: 'not mounted' },
      { sid: 'mnt002', state: 'failed', mountAutoReported: true },
    ])
    const turns: ClarifyTurn[] = [
      human('Live · 自由发挥 · 3 个变体 · div', { sid: 'gen001', op: 'generate', generated: true }),
      human('Live · 自由发挥 · 2 个变体 · button「提交」:更活泼一点', { sid: 'gen002', op: 'generate', prompt: '更活泼一点', generated: true }),
      human('首页加点动效', { sid: 'page01', op: 'generate' }),
      human('Live · 在 section「Hero」 之后插入 · 2 个候选', { sid: 'ins001', op: 'insert', generated: true }),
      human('Live · 整页调整:整体更紧凑', { sid: 'str001', op: 'steer', prompt: '整体更紧凑', generated: true }),
      human('Live · 继续改变体 2:标题再大一点', { sid: 'ref001', op: 'refine', variant: 2, prompt: '标题再大一点', generated: true }),
      human('Live · 再来 2 个变体', { sid: 'ref002', op: 'refine', generated: true }),
      human('Live · 采用变体 1', { sid: 'acc001', op: 'accept', variant: 1, generated: true }),
      human('Live · 放弃变体,恢复原样', { sid: 'dis001', op: 'discard', generated: true }),
      human('Live · 页面没有渲染出变体', { sid: 'mnt001', op: 'mount_failed', generated: true }),
      human('Live · 页面没有渲染出变体', { sid: 'mnt002', op: 'mount_failed', generated: true }),
    ]
    const w = mountChat({ turns, liveHost: host })
    expect(humanRows(w)).toHaveLength(turns.length)
    expect(cards(w).map(head)).toEqual([
      '为div出 3 个候选',
      '为「提交」出 2 个候选',
      '为页面出 3 个候选',
      '在「Hero」旁边插入 2 个候选',
      '整页调整',
      '继续改候选 2',
      '再来几个候选',
      '采用候选 1 · 卡片式',
      '放弃候选，恢复原样',
      '候选没有显示在页面上',
      '候选没有显示在页面上',
    ])
    expect(w.text()).not.toContain('Live · ')
    for (const prompt of ['更活泼一点', '整体更紧凑', '标题再大一点']) expect(w.text()).toContain(prompt)
    expect(w.get('[data-testid="clarify-human-message"]').text()).toContain('首页加点动效')
    w.unmount()
  })

  it('follows the session live: loading request, then a read-only result card under the reply', async () => {
    const { live, host } = readOnlyLive([{ sid: 'gen001', state: 'generating', summary: 'div', count: 3 }])
    const request = human('Live · 自由发挥 · 3 个变体 · div', { sid: 'gen001', op: 'generate', generated: true })
    const w = mountChat({ turns: [request, agent('已生成 3 个候选')], liveHost: host })
    expect(cards(w)).toHaveLength(1)
    expect(stateOf(cards(w)[0])).toBe('生成中…')
    expect(cards(w)[0].find(HINT).exists()).toBe(true)

    live.apply({ sid: 'gen001', state: 'ready', summary: 'div', count: 3, mode: 'replace', variants: [{ n: 1, label: '卡片式' }, { n: 2, label: '紧凑列表' }, { n: 3, label: '分步引导' }] })
    await flushPromises()
    const result = agentCard(w)
    expect(result.exists()).toBe(true)
    expect(stateOf(result)).toBe('可以挑选')
    const chips = result.findAll('[data-testid="live-variant-chip"]')
    expect(chips.map((c) => c.text())).toEqual(['1 · 卡片式', '2 · 紧凑列表', '3 · 分步引导'])
    expect(chips.every((c) => c.attributes('disabled') !== undefined)).toBe(true)
    expect(result.get(HINT).text()).toBe('在预览页切换、采用或放弃候选')
    for (const id of ['prev', 'next', 'mode', 'accept', 'discard']) expect(result.find(`[data-testid="live-variant-${id}"]`).exists()).toBe(false)
    for (const b of result.findAll('button')) await b.trigger('click')
    expect(host.command).not.toHaveBeenCalled()
    expect(cards(w).filter((c) => c.find(HINT).exists())).toHaveLength(1)
    w.unmount()

    const streaming = mountChat({ turns: [request, agent('已生成', { streaming: true })], liveHost: host })
    expect(agentCard(streaming).exists()).toBe(false)
    streaming.unmount()
  })

  it('shows the adopted candidate after an accept, without a result card', () => {
    const { host } = readOnlyLive([{ sid: 'gen001', state: 'accepted', selected: 2, summary: 'div', variants: [{ n: 1 }, { n: 2, label: '紧凑列表' }] }])
    const w = mountChat({
      turns: [
        human('Live · 自由发挥 · 3 个变体 · div', { sid: 'gen001', op: 'generate', generated: true }),
        agent('已生成 2 个候选'),
        human('Live · 采用变体 2', { sid: 'gen001', op: 'accept', variant: 2, generated: true }),
        agent('已把候选 2 写回源码'),
      ],
      liveHost: host,
    })
    expect(agentCard(w).exists()).toBe(false)
    const [gen, acc] = cards(w)
    expect(gen.text()).toContain('最终采用了候选 2')
    expect(head(acc)).toBe('采用候选 2 · 紧凑列表')
    expect(stateOf(acc)).toBe('已写入代码')
    expect(w.find(HINT).exists()).toBe(false)
    w.unmount()
  })

  describe('discard entries', () => {
    const gen = (sid: string) => human('Live · 自由发挥 · 3 个变体 · div', { sid, op: 'generate', generated: true })
    const discard = (sid: string) => human('Live · 放弃变体,恢复原样', { sid, op: 'discard', generated: true })

    it('a single discard (card or page overlay) updates from restoring to restored', async () => {
      const { live, host } = readOnlyLive([{ sid: 'gen001', state: 'discarding', summary: 'div', variants: [{ n: 1 }, { n: 2 }] }])
      const w = mountChat({ turns: [gen('gen001'), agent('已生成 2 个候选'), discard('gen001')], liveHost: host })
      expect(cards(w)).toHaveLength(2)
      const card = () => cards(w)[1]
      expect(head(card())).toBe('放弃候选，恢复原样')
      expect(stateOf(card())).toBe('正在恢复原样…')
      expect(agentCard(w).exists()).toBe(false)
      expect(cards(w)[0].find('[data-testid="live-variant-chip"]').exists()).toBe(false)
      live.apply({ sid: 'gen001', state: 'discarded', summary: 'div' })
      await flushPromises()
      expect(stateOf(card())).toBe('已恢复原样')
      expect(w.find(HINT).exists()).toBe(false)
      w.unmount()
    })

    it('discard all shows one card per session with its own state', async () => {
      const { live, host } = readOnlyLive([
        { sid: 'genA01', state: 'discarding', summary: 'div' },
        { sid: 'genB01', state: 'discarding', summary: 'div' },
      ])
      const w = mountChat({
        turns: [gen('genA01'), agent('A 好了'), gen('genB01'), agent('B 好了'), discard('genA01'), discard('genB01')],
        liveHost: host,
      })
      const discards = () => cards(w).filter((c) => head(c) === '放弃候选，恢复原样')
      expect(discards()).toHaveLength(2)
      live.apply({ sid: 'genA01', state: 'discarded', summary: 'div' })
      await flushPromises()
      expect(discards().map(stateOf)).toEqual(['已恢复原样', '正在恢复原样…'])
      expect(agentCard(w).exists()).toBe(false)
      w.unmount()
    })

    it('regenerating from the original shows the automatic discard before the new request', () => {
      const { host } = readOnlyLive([
        { sid: 'page01', state: 'discarded', summary: '页面候选' },
        { sid: 'page02', state: 'generating', summary: '页面候选', count: 3 },
      ])
      const w = mountChat({
        turns: [
          human('首页加点动效', { sid: 'page01', op: 'generate' }),
          agent('已生成 3 个候选'),
          discard('page01'),
          human('再换一版', { sid: 'page02', op: 'generate' }),
        ],
        liveHost: host,
      })
      const rows = humanRows(w)
      expect(rows).toHaveLength(3)
      expect(head(rows[1].get('[data-testid="live-variant-card"]'))).toBe('放弃候选，恢复原样')
      expect(rows[2].text()).toContain('再换一版')
      expect(head(rows[2].get('[data-testid="live-variant-card"]'))).toBe('为页面出 3 个候选')
      w.unmount()
    })

    it('closing a failed page adjustment only changes the card state', async () => {
      const { live, host } = readOnlyLive([{ sid: 'str001', state: 'failed', mode: 'steer', prompt: '整体更紧凑', error: 'compile failed' }])
      const w = mountChat({
        turns: [human('Live · 整页调整:整体更紧凑', { sid: 'str001', op: 'steer', prompt: '整体更紧凑', generated: true }), agent('编译失败')],
        liveHost: host,
      })
      expect(cards(w)).toHaveLength(2)
      expect(agentCard(w).find(HINT).exists()).toBe(true)
      live.apply({ sid: 'str001', state: 'discarded', mode: 'steer', prompt: '整体更紧凑' })
      await flushPromises()
      expect(humanRows(w)).toHaveLength(1)
      expect(cards(w)).toHaveLength(2)
      expect(agentCard(w).attributes('data-state')).toBe('discarded')
      expect(stateOf(agentCard(w))).toBe('已恢复原样')
      expect(w.find(HINT).exists()).toBe(false)
      w.unmount()
    })

    it('a failed discard shows the error and points to the preview page', () => {
      const { host } = readOnlyLive([{ sid: 'gen001', state: 'failed', summary: 'div', error: '放弃后源码里仍有预览标记' }])
      const w = mountChat({ turns: [gen('gen001'), agent('已生成'), discard('gen001')], liveHost: host })
      const card = cards(w)[1]
      expect(stateOf(card)).toBe('没有完成')
      expect(card.get('[data-testid="live-variant-error"]').text()).toContain('放弃后源码里仍有预览标记')
      expect(card.find(HINT).exists()).toBe(true)
      w.unmount()
    })
  })

  it('still shows cards when the sessions are not loaded', () => {
    const { host } = readOnlyLive()
    const w = mountChat({
      turns: [
        human('Live · 自由发挥 · 3 个变体 · div', { sid: 'gen001', op: 'generate', generated: true }),
        agent('已生成'),
        human('Live · 采用变体 1', { sid: 'gen002', op: 'accept', variant: 1, generated: true }),
        human('Live · 放弃变体,恢复原样', { sid: 'gen003', op: 'discard', generated: true }),
      ],
      liveHost: host,
    })
    expect(humanRows(w)).toHaveLength(3)
    expect(cards(w).map(head)).toEqual(['为页面出 3 个候选', '采用候选 1', '放弃候选，恢复原样'])
    expect(w.find('[data-testid="live-variant-state"]').exists()).toBe(false)
    expect(w.text()).not.toContain('Live · ')
    expect(host.ensure).toHaveBeenCalledWith('gen001')
    expect(host.ensure).toHaveBeenCalledWith('gen002')
    expect(host.ensure).toHaveBeenCalledWith('gen003')
    w.unmount()
  })
})
