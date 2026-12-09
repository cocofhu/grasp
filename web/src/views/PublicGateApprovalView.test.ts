// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import shell from '@/locales/zh-CN/shell.json'
import commonEn from '@/locales/en/common.json'
import pagesEn from '@/locales/en/pages.json'
import shellEn from '@/locales/en/shell.json'
import { setTheme } from '@/lib/shared/theme'
import { i18n as appI18n } from '@/lib/shared/i18n'
import { locale as appLocale, setLocale } from '@/lib/shared/locale'
import ReviewShell from '@/components/run/ReviewShell.vue'
import { readArtifactPanelOpen, resetConversationDrawers, writeArtifactPanelOpen } from '@/lib/chat/conversationDrawer'
import { acceptConfirmFlowDialog } from '@/test/acceptConfirmFlowDialog'

const mocks = vi.hoisted(() => ({
  preview: vi.fn(),
  upstream: vi.fn(),
  artifacts: vi.fn(),
  artifactContent: vi.fn(),
  decide: vi.fn(),
  reply: vi.fn(),
  cancel: vi.fn(),
  queueRemove: vi.fn(),
  queueReorder: vi.fn(),
  liveSessions: vi.fn(),
}))

class FakeWebSocket {
  static instances: FakeWebSocket[] = []
  url: string
  onopen: ((ev?: unknown) => void) | null = null
  onmessage: ((ev: { data: string }) => void) | null = null
  onclose: (() => void) | null = null
  readyState = 1
  sent: string[] = []
  constructor(url: string) {
    this.url = url
    FakeWebSocket.instances.push(this)
    queueMicrotask(() => this.onopen?.())
  }
  send(data: string) {
    this.sent.push(data)
  }
  close() {
    this.onclose?.()
  }
  emit(obj: unknown) {
    this.onmessage?.({ data: JSON.stringify(obj) })
  }
}

vi.mock('@/lib/inbox/gateShareLink', async () => {
  const actual = await vi.importActual<typeof import('@/lib/inbox/gateShareLink')>('@/lib/inbox/gateShareLink')
  return {
    ...actual,
    publicGateApi: {
      preview: mocks.preview,
      upstream: mocks.upstream,
      artifacts: mocks.artifacts,
      artifactContent: mocks.artifactContent,
      decide: mocks.decide,
      reply: mocks.reply,
      cancel: mocks.cancel,
      queueRemove: mocks.queueRemove,
      queueReorder: mocks.queueReorder,
      liveSessions: mocks.liveSessions,
      eventsWsUrl: () => 'ws://test/public/approvals/events',
    },
  }
})

vi.mock('@/lib/shared/locale', async () => {
  const actual = await vi.importActual<typeof import('@/lib/shared/locale')>('@/lib/shared/locale')
  return {
    ...actual,
    applyPublicLocale: vi.fn().mockResolvedValue(undefined),
  }
})

import PublicGateApprovalView from './PublicGateApprovalView.vue'
import { getShareVisitorId } from '@/lib/inbox/gateShareLink'
import ClarifyChat from '@/components/run/ClarifyChat.vue'
import ReactArtifactStage from '@/components/run/ReactArtifactStage.vue'
import type { VueWrapper } from '@vue/test-utils'
import { clearDialogues } from '@/lib/chat/dialogueStore'
import { dialogueFrame, endedTurn, queuedTurn, runningTurn, type DialogueSpec } from '@/test/dialogueKit'
import { withoutReference } from '@/test/plugins'

/** The share page's dialogue state, as preview and the events socket carry it. */
function pubDialogue(spec: DialogueSpec) {
  return dialogueFrame('share', 'public-gate', spec)
}

function sentClientId(): string {
  return (mocks.reply.mock.calls.at(-1)?.[0] as { clientMessageId?: string }).clientMessageId ?? ''
}

afterEach(() => clearDialogues())

const mounted: VueWrapper[] = []

function mountView(locale: 'zh-CN' | 'en' = 'zh-CN', props: Record<string, unknown> = {}, slots: Record<string, string> = {}) {
  const i18n = createI18n({
    legacy: false,
    locale,
    messages: {
      'zh-CN': { ...common, ...pages, ...shell },
      en: { ...commonEn, ...pagesEn, ...shellEn },
    },
  })
  const wrapper = mount(PublicGateApprovalView, { props, slots, global: { plugins: [i18n], stubs: { Teleport: !!props.embedToken } } })
  mounted.push(wrapper)
  return wrapper
}

async function confirmPublicFlow(w: { get: (selector: string) => { trigger: (event: string) => Promise<void> } }) {
  await w.get('[data-testid="clarify-confirm-flow"]').trigger('click')
  await acceptConfirmFlowDialog()
}

function mountSharedLocaleView(locale: 'zh-CN' | 'en' = 'zh-CN') {
  appI18n.global.setLocaleMessage('zh-CN', { ...common, ...pages, ...shell })
  appI18n.global.setLocaleMessage('en', { ...commonEn, ...pagesEn, ...shellEn })
  appI18n.global.locale.value = locale
  appLocale.value = locale
  const wrapper = mount(PublicGateApprovalView, { global: { plugins: [appI18n] } })
  mounted.push(wrapper)
  return wrapper
}

beforeEach(() => {
  mocks.preview.mockReset()
  mocks.upstream.mockReset()
  mocks.artifacts.mockReset()
  mocks.artifacts.mockResolvedValue({ status: 'active', artifacts: [], nodes: [] })
  mocks.artifactContent.mockReset()
  mocks.artifactContent.mockResolvedValue({ status: 'active', content: '{}' })
  mocks.decide.mockReset()
  mocks.reply.mockReset()
  mocks.reply.mockResolvedValue({ status: 'accepted' })
  mocks.liveSessions.mockReset()
  mocks.liveSessions.mockResolvedValue({ status: 'active', enabled: false, sessions: [] })
  mocks.cancel.mockReset()
  FakeWebSocket.instances = []
  vi.stubGlobal('WebSocket', FakeWebSocket)
  window.location.hash = ''
  localStorage.clear()
  resetConversationDrawers()
  setTheme('dark')
})

afterEach(() => {
  while (mounted.length) mounted.pop()?.unmount()
  document.documentElement.classList.remove('light')
  vi.unstubAllGlobals()
})

describe('PublicGateApprovalView workbench', () => {
  it('waits out a 429 on first load instead of showing a network error', async () => {
    vi.useFakeTimers()
    try {
      mocks.preview
        .mockRejectedValueOnce(Object.assign(new Error('rate_limited'), { status: 429 }))
        .mockResolvedValue({
          status: 'active',
          kind: 'review',
          remainingSec: 3600,
          reactSessionAlive: true,
          turns: [{ role: 'agent', text: '已恢复', at: '2026-08-01T00:00:00Z' }],
        })
      const w = mountView('zh-CN', { embedToken: 'cd'.repeat(32) })
      await flushPromises()
      expect(w.find('[data-testid="public-gate-network-error"]').exists()).toBe(false)
      expect(w.find('[data-testid="public-gate-loading"]').exists()).toBe(true)
      expect(mocks.preview).toHaveBeenCalledTimes(1)

      await vi.advanceTimersByTimeAsync(9_000)
      expect(mocks.preview).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(1_000)
      await flushPromises()
      expect(mocks.preview.mock.calls.length).toBeGreaterThanOrEqual(2)
      expect(w.find('[data-testid="public-gate-network-error"]').exists()).toBe(false)
      expect(w.find('[data-testid="public-gate-loading"]').exists()).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it('switches language from the top-right control and persists it', async () => {
    const w = mountSharedLocaleView('zh-CN')
    await flushPromises()
    expect(w.get('[data-testid="public-gate-invalid"]').text()).toContain('链接无效')
    await w.get('[data-testid="lang-select-trigger"]').trigger('click')
    const english = w.findAll('[role="option"]').find((option) => option.text().includes('English'))
    expect(english).toBeTruthy()
    await english!.trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="public-gate-invalid"]').text()).toContain('invalid')
    expect(localStorage.getItem('grasp-locale')).toBe('en')
  })

  it.skipIf(withoutReference)('renders dark three-pane workbench for human_gate without purple chrome', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      title: '审阅视觉稿',
      remainingSec: 3600,
      nonce: 'n1',
      reactSessionAlive: true,
      productKind: 'visual',
      productName: 'page.html',
      actions: { approve: 'approve', reject: 'revise', confirm: 'approve', reply: 'reply', cancel: 'cancel' },
      visualHtml: '<p>ok</p>',
      turns: [{ role: 'agent', text: '请审阅 page.html', at: '2026-08-01T00:00:00Z' }],
      upstream: { name: 'clarified_requirement.json', title: '澄清需求', summary: '可对照审阅当前主产物' },
    })
    const w = mountView()
    await flushPromises()
    expect(document.documentElement.classList.contains('light')).toBe(false)
    expect(w.find('[data-testid="public-gate-chrome"]').classes().join(' ')).not.toMatch(/bg-accent/)
    expect(w.get('[data-testid="public-gate-badge"]').text()).toBe('外部一次决策')
    expect(w.find('[data-testid="review-shell"]').exists()).toBe(true)
    expect(w.getComponent(ReviewShell).props('runName')).toBeUndefined()
    expect(w.get('[data-testid="conversation-title"]').text()).toBe('对话')
    expect(w.find('[data-testid="conversation-title-skeleton"]').exists()).toBe(false)
    expect(w.get('[data-testid="public-gate-product-label"]').text()).toContain('视觉网页产物')
    expect(w.get('[data-testid="public-gate-product-name"]').text()).toBe('page.html')
    expect(w.get('[data-testid="public-gate-upstream"]').text()).toContain('上游上下文')
    expect(w.get('[data-testid="public-gate-upstream-enlarge"]').text()).toContain('放大上游上下文')
    expect(w.get('[data-testid="clarify-confirm-flow"]').text()).toBe('确认并流转')
    expect(w.get('[data-testid="public-gate-reject"]').text()).toBe('驳回')
    const sidebar = w.get('[data-testid="public-gate-sidebar"]').text()
    expect(sidebar).not.toContain('Agent交互 · 多轮 ReAct')
    expect(sidebar).not.toMatch(/共 \d+ 条/)
    expect(sidebar).toContain('请审阅 page.html')
    expect(w.find('[data-testid="public-gate-confirm"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-input"]').exists()).toBe(true)
    expect(w.get('[data-testid="public-gate-root"]').text()).not.toMatch(/请确认本次交付|这是交付预览|不是审批工作台|Approving|打开运行详情|run-/)
    expect(w.find('[data-testid="html-preview-inspect-toggle"]').exists()).toBe(true)
  })

  it('keeps agent timeline order with bare tool names only', async () => {
    window.location.hash = `#t=${'cd'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      title: '审阅视觉稿',
      remainingSec: 3600,
      nonce: 'n-parts',
      reactSessionAlive: true,
      productKind: 'visual',
      productName: 'page.html',
      actions: { approve: 'approve', reject: 'revise', confirm: 'approve', reply: 'reply', cancel: 'cancel' },
      visualHtml: '<p>ok</p>',
      turns: [
        { role: 'human', text: '看看', at: '2026-08-01T00:00:00Z', parts: [{ kind: 'message', text: 'ignored' }] },
        {
          role: 'agent',
          text: '改好了',
          at: '2026-08-01T00:00:01Z',
          parts: [
            { kind: 'thought', text: '先读' },
            { kind: 'tool', title: 'Read', status: 'completed', summary: '/secret/path', output: 'leak' },
            { kind: 'steer', text: '顺便改标题' },
            { kind: 'message', text: '改好了' },
            { kind: 'bogus', text: 'x' },
          ],
        },
      ],
    })
    const w = mountView()
    await flushPromises()
    const tl = w.get('[data-testid="agent-timeline"]')
    expect(Array.from(tl.element.children).map((el) => el.getAttribute('data-testid'))).toEqual([
      'agent-timeline-steer', 'agent-timeline-elapsed', 'agent-timeline-rule', 'clarify-agent-message', 'chat-message-meta',
    ])
    expect(w.get('[data-testid="agent-timeline-steer"]').text()).toContain('顺便改标题')
    expect(w.findAll('[data-testid="agent-timeline"]')).toHaveLength(1)
    expect(w.get('[data-testid="clarify-agent-message"]').text()).toContain('改好了')
    await w.get('[data-testid="agent-timeline-elapsed"]').trigger('click')
    expect(w.find('[data-testid="agent-tool-summary"]').exists()).toBe(false)
    expect(w.find('[data-testid="agent-tool-row-toggle"]').exists()).toBe(false)
    expect(w.text()).not.toContain('/secret/path')
  })

  it('maps preview turn image indexes to token URLs after reload (g2.1)', async () => {
    const token = 'bb'.repeat(32)
    window.location.hash = `#t=${token}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      remainingSec: 3600,
      nonce: 'n-img',
      reactSessionAlive: true,
      productKind: 'structured',
      productName: 'research.json',
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      structured: { name: 'research.json', title: '调研摘要', doc: { title: '调研摘要' } },
      turns: [
        { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
        {
          role: 'human',
          text: '这里增加一个产物',
          at: '2026-08-01T00:01:00Z',
          images: [{ index: 0, mimeType: 'image/png', name: 'shot.png' }],
        },
      ],
    })
    const w = mountView()
    await flushPromises()
    const chat = w.getComponent(ClarifyChat)
    const turns = chat.props('turns') as Array<{ role: string; text?: string; images?: Array<{ url?: string; name?: string }> }>
    const human = turns.find((t) => t.role === 'human' && t.text === '这里增加一个产物')
    expect(human?.images).toHaveLength(1)
    expect(human?.images?.[0]?.name).toBe('shot.png')
    expect(human?.images?.[0]?.url).toBe(
      `/public/approvals/images/0?token=${encodeURIComponent(token)}&v=${getShareVisitorId()}`,
    )
    expect(human?.images?.[0]?.url).not.toContain('blob:')
    expect(human?.images?.[0]?.url).not.toContain('/api/blobs')
  })

  it('share stage never lists or auto-opens feedback ledger artifacts', async () => {
    window.location.hash = `#t=${'ef'.repeat(32)}`
    // Rendering a real product lets happy-dom try its default localhost:3000 origin.
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')))
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'clarify',
      remainingSec: 3600,
      nonce: 'nf',
      reactSessionAlive: true,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请描述目标', at: '2026-08-01T00:00:00Z' }],
    })
    const art = (name: string) => ({ id: name, name, kind: 'json', nodeId: 'g1', sizeBytes: 10, createdAt: '2026-08-01T00:00:00Z', revision: 1 })
    mocks.artifacts.mockResolvedValue({
      status: 'active',
      artifacts: [art('feedback.clarify.g1.r1.json'), art('feedback_index.json'), art('research.json')],
      nodes: [{ id: 'g1', type: 'agent', label: '需求澄清', caps: { interaction: 'clarify' } }],
    })
    const w = mountView()
    await flushPromises()
    const stage = w.getComponent(ReactArtifactStage)
    expect((stage.props('artifacts') as Array<{ name: string }>).map((a) => a.name)).toEqual(['research.json'])
    expect(stage.props('previewArtifact')).toBe('research.json')
    expect((stage.props('run') as { artifacts: Array<{ name: string }> }).artifacts.map((a) => a.name)).toEqual(['research.json'])
    expect(w.text()).not.toContain('feedback.clarify')

    // Only feedback on the run: nothing is auto-opened.
    w.unmount()
    mounted.pop()
    mocks.artifacts.mockResolvedValue({
      status: 'active',
      artifacts: [art('feedback.clarify.g1.r1.json')],
      nodes: [{ id: 'g1', type: 'agent', label: '需求澄清', caps: { interaction: 'clarify' } }],
    })
    const only = mountView()
    await flushPromises()
    const onlyStage = only.getComponent(ReactArtifactStage)
    expect(onlyStage.props('artifacts')).toEqual([])
    expect(onlyStage.props('previewArtifact')).toBe('')
    expect(mocks.artifactContent.mock.calls.map((c) => c[1])).not.toContain('feedback.clarify.g1.r1.json')
  })

  it('opens the artifact home with the real node status when a product is already pinned', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')))
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      interaction: 'clarify',
      remainingSec: 3600,
      nonce: 'n-wf',
      reactSessionAlive: true,
      productName: 'page.html',
      actions: { confirm: 'confirm', reply: 'reply' },
      turns: [{ role: 'agent', text: '请看产物', at: '2026-08-01T00:00:00Z' }],
    })
    mocks.artifacts.mockResolvedValue({
      status: 'active',
      nodeId: 'g1',
      artifacts: [
        {
          id: 'page',
          name: 'page.html',
          kind: 'html',
          nodeId: 'g1',
          sizeBytes: 20,
          createdAt: '2026-08-01T00:00:00Z',
          revision: 1,
          content: '<html>page</html>',
        },
      ],
      nodes: [
        { id: 'in', type: 'input', label: '输入' },
        { id: 'g1', type: 'agent', label: '需求澄清' },
      ],
      nodeRuns: {
        in: { nodeId: 'in', status: 'completed', iteration: 1 },
        g1: { nodeId: 'g1', status: 'waiting_human', iteration: 1 },
      },
    })
    const w = mountView()
    await flushPromises()
    const stage = w.getComponent(ReactArtifactStage)
    expect(stage.props('nodeId')).toBe('g1')
    expect(stage.props('nodeId')).not.toBe('public-gate')
    expect(stage.props('previewArtifact')).toBe('page.html')
    const run = stage.props('run') as { nodeRuns: Record<string, { status: string }> }
    expect(run.nodeRuns.in.status).toBe('completed')
    expect(run.nodeRuns.g1.status).toBe('waiting_human')
    expect(w.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(false)
    await w.get('[data-testid="conversation-panel-toggle"]').trigger('click')
    await flushPromises()
    const nodes = w.findAll('[data-testid="stage-workflow-node"]')
    expect(nodes).toHaveLength(2)
    expect(nodes[0].attributes('data-node-id')).toBe('in')
    expect(nodes[0].attributes('data-status')).toBe('completed')
    expect(nodes[0].attributes('data-current')).toBe('false')
    expect(nodes[1].attributes('data-node-id')).toBe('g1')
    expect(nodes[1].attributes('data-status')).toBe('waiting_human')
    expect(nodes[1].attributes('data-current')).toBe('true')
    expect(nodes[1].text()).toContain('当前')
    expect(nodes[1].text()).toContain('等待人工')
    expect(w.get('[data-testid="stage-workflow-progress"]').text()).toBe('1 / 2 已完成')
    expect(w.find('[data-testid="stage-workflow-index"]').exists()).toBe(false)
    expect(w.get('[data-testid="stage-workflow"]').text()).not.toContain('02 / 02')
    expect(w.get('[data-testid="stage-workflow"]').text()).not.toContain('当前查看')
    expect(nodes[1].get('[data-testid="stage-workflow-mark"]').attributes('data-glyph')).toBe('user-hold')
    expect(nodes[1].get('[data-icon="user-hold"]').exists()).toBe(true)
    expect(nodes[1].find('[data-icon="spinner"]').exists()).toBe(false)
    expect(nodes[1].element.closest('[data-icon-motion-host]')?.classList.contains('cursor-default')).toBe(true)
    expect(w.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(false)
    expect(w.find('[data-testid="react-artifact-card-page.html"]').exists()).toBe(true)
  })

  it('does not paint public workflow nodes as pending before status arrives', async () => {
    window.location.hash = `#t=${'ab'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      interaction: 'clarify',
      remainingSec: 3600,
      nonce: 'n-wf-empty',
      reactSessionAlive: true,
      actions: { reply: 'reply' },
      turns: [],
    })
    mocks.artifacts.mockResolvedValue({
      status: 'active',
      artifacts: [],
      nodes: [
        { id: 'in', type: 'input', label: '输入' },
        { id: 'g1', type: 'agent', label: '需求澄清' },
      ],
    })
    const w = mountView()
    await flushPromises()
    const stage = w.getComponent(ReactArtifactStage)
    expect(stage.props('nodeId')).toBe('')
    expect((stage.props('run') as { nodeRuns: Record<string, unknown> }).nodeRuns).toEqual({})
    await w.get('[data-testid="conversation-panel-toggle"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="stage-workflow"]').exists()).toBe(false)
    expect(w.find('[data-testid="stage-workflow-node"]').exists()).toBe(false)
    expect(w.get('[data-testid="public-gate-react-stage"]').text()).not.toContain('等待中')
  })

  it('review hot session has ReAct + composer confirm and no reject', async () => {
    window.location.hash = `#t=${'ee'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      remainingSec: 3600,
      nonce: 'n3',
      reactSessionAlive: true,
      productKind: 'structured',
      productName: 'research.json',
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      structured: { name: 'research.json', title: '调研摘要', doc: { title: '调研摘要' } },
      turns: [
        { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
        { role: 'human', text: '改摘要', at: '2026-08-01T00:01:00Z' },
      ],
      upstream: { title: '澄清', summary: '已有澄清需求文档' },
    })
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-badge"]').text()).toBe('外部复审')
    expect(w.find('[data-testid="public-gate-react-stage"]').exists()).toBe(true)
    expect(w.find('[data-testid="react-artifact-tab-grid"]').exists()).toBe(false)
    const sidebar = w.get('[data-testid="public-gate-sidebar"]').text()
    expect(sidebar).not.toContain('Agent交互 · 多轮 ReAct')
    expect(sidebar).not.toMatch(/共 \d+ 条/)
    expect(sidebar).toContain('请复审')
    expect(sidebar).toContain('改摘要')
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)
    expect(w.find('[data-testid="public-gate-reject"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-name"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-confirm"]').exists()).toBe(false)
    expect(w.get('[data-testid="public-gate-upstream"]').text()).toContain('放大上游上下文')
    expect(w.find('[data-testid="public-gate-footer"]').exists()).toBe(false)

    mocks.decide.mockResolvedValue({ status: 'confirmed', action: 'confirm' })
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledWith(
      expect.objectContaining({ action: 'confirm' }),
      expect.any(AbortSignal),
    )
    expect(w.get('[data-testid="public-gate-done"]').text()).toContain('已确认')
  })

  it('cold review keeps three panes, hides send/inspect, footer still confirms', async () => {
    window.location.hash = `#t=${'cc'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-cold',
      reactSessionAlive: false,
      productKind: 'visual',
      productName: 'page.html',
      permissionPreset: 'full',
      actions: { confirm: 'confirm' },
      visualHtml: '<p>ok</p>',
      turns: [{ role: 'agent', text: '历史回合', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView()
    await flushPromises()
    expect(w.find('[data-testid="review-shell"]').exists()).toBe(true)
    expect(w.get('[data-testid="public-gate-session-ended"]').text()).toContain('会话已结束')
    expect(w.get('[data-testid="public-gate-cold-hint"]').text()).toContain('仅可确认并流转')
    expect(w.find('[data-testid="clarify-input"]').exists()).toBe(false)
    expect(w.find('[data-testid="html-preview-inspect-toggle"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)
    expect(w.get('[data-testid="public-gate-sidebar"]').text()).toContain('历史回合')
  })

  it('react_only hot: reply only, no decide buttons; cold shows deadend', async () => {
    window.location.hash = `#t=${'ro'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-ro',
      reactSessionAlive: true,
      permissionPreset: 'react_only',
      actions: { reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请协作修改', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-preset-chip"]').text()).toContain('仅 ReAct')
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-reject"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-name"]').exists()).toBe(false)

    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-ro-cold',
      reactSessionAlive: false,
      permissionPreset: 'react_only',
      actions: {},
      turns: [{ role: 'agent', text: '历史', at: '2026-08-01T00:00:00Z' }],
    })
    await (w.vm as any).loadPreview?.()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-react-only-deadend"]').text()).toContain('无法继续操作')
    expect(w.get('[data-testid="public-gate-react-only-deadend"]').text()).toContain('禁止确认')
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-cold-hint"]').exists()).toBe(false)
  })

  it.skipIf(withoutReference)('keeps page control reachable when an embedded read-only session ends or preview reload fails', async () => {
    const preview = {
      status: 'active', kind: 'review', nodeType: 'agent', interaction: 'clarify', reactSessionAlive: true,
      permissionPreset: 'react_only', actions: { reply: 'reply' }, turns: [],
    }
    mocks.preview.mockResolvedValue(preview)
    const w = mountView('zh-CN', { embedToken: `gse_${'dc'.repeat(16)}` }, {
      'page-control': '<button data-testid="permission-switch">Page permission</button>',
    })
    await flushPromises()
    async function expectPermissionReachable() {
      const trigger = w.get('[data-testid="page-collaboration-toggle"]')
      if (trigger.attributes('aria-expanded') !== 'true') await trigger.trigger('click')
      await flushPromises()
      expect(w.findAll('[data-testid="page-collaboration-controls"] [data-testid="permission-switch"]')).toHaveLength(1)
    }
    await expectPermissionReachable()
    expect(w.find('[data-testid="live-candidate-mode"]').exists()).toBe(false)

    mocks.preview.mockResolvedValue({ ...preview, reactSessionAlive: false, actions: {} })
    await (w.vm as unknown as { loadPreview: () => Promise<void> }).loadPreview()
    await flushPromises()
    expect(w.find('[data-testid="public-gate-react-only-deadend"]').exists()).toBe(true)
    await expectPermissionReachable()

    mocks.preview.mockRejectedValue(new Error('network unavailable'))
    await (w.vm as unknown as { loadPreview: () => Promise<void> }).loadPreview()
    await flushPromises()
    expect(w.find('[data-testid="public-gate-network-error"]').exists()).toBe(true)
    await expectPermissionReachable()

    mocks.preview.mockResolvedValue(preview)
    await w.get('[data-testid="public-gate-network-retry"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="clarify-input"]').exists()).toBe(true)
    await expectPermissionReachable()
  })

  it('react_only does not send Live writes', async () => {
    window.location.hash = `#t=${'rl'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-rl',
      reactSessionAlive: true,
      permissionPreset: 'react_only',
      actions: { reply: 'reply', cancel: 'cancel' },
    })
    mocks.reply.mockClear()
    const w = mountView()
    await flushPromises()
    const vm = w.vm as { sendLive?: (ev: { op: string; sid: string }) => Promise<unknown>; discardAllLive?: () => Promise<number> }
    expect(await vm.sendLive?.({ op: 'discard', sid: 'sid001' })).toBeNull()
    expect(await vm.discardAllLive?.()).toBe(0)
    expect(mocks.reply).not.toHaveBeenCalled()
  })

  it('human_gate requires name and comment before confirm or reject', async () => {
    window.location.hash = `#t=${'ff'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n4',
      reactSessionAlive: false,
      actions: { approve: 'approve', reject: 'revise', confirm: 'approve' },
    })
    const w = mountView()
    await flushPromises()
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).not.toHaveBeenCalled()
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toContain('姓名与意见')
    expect(w.find('[data-testid="public-gate-error"]').exists()).toBe(false)

    await w.get('[data-testid="public-gate-name"]').setValue('Jordan')
    await w.get('[data-testid="public-gate-comment"]').setValue('可以流转')
    mocks.decide.mockResolvedValue({ status: 'approved' })
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledWith(
      expect.objectContaining({
        action: 'approve',
        name: 'Jordan',
        comment: '可以流转',
      }),
      expect.any(AbortSignal),
    )
    expect(w.get('[data-testid="public-gate-done"]').text()).toContain('已确认')
  })

  it.skipIf(withoutReference)('reply uses token adapter and does not call decide', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-reply',
      reactSessionAlive: true,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [],
    })
    mocks.reply.mockResolvedValue({ status: 'accepted' })
    mocks.preview.mockResolvedValueOnce({
      status: 'active',
      kind: 'review',
      nonce: 'n-reply',
      reactSessionAlive: true,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [],
    }).mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-reply',
      reactSessionAlive: true,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [
        { role: 'human', text: '改标题', at: '2026-08-01T00:02:00Z' },
      ],
    })
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="clarify-input"]').setValue('改标题')
    await w.get('[data-testid="clarify-send-icon"]').trigger('click')
    await flushPromises()
    expect(mocks.reply).toHaveBeenCalledWith(expect.objectContaining({ token: 'aa'.repeat(32), text: '改标题' }))
    expect(mocks.decide).not.toHaveBeenCalled()
    const clientMessageId = sentClientId()
    FakeWebSocket.instances.at(-1)!.emit(pubDialogue({
      rows: [
        { role: 'human', text: '改标题', at: '1', turnId: 't1', clientMessageId },
        { role: 'agent', text: '标题已改', at: '2', turnId: 't1' },
      ],
      turns: [endedTurn('t1', 'ok', { clientMessageId })],
    }))
    await flushPromises()
    expect(w.find('[data-testid="public-gate-done"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)
  })

  it('busy confirm stays on workbench and keeps the link', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-busy',
      reactSessionAlive: true,
      sessionBusy: false,
      actions: { confirm: 'confirm', reply: 'reply' },
    })
    const w = mountView()
    await flushPromises()
    mocks.decide.mockResolvedValueOnce({
      status: 'busy',
      error: 'review_busy',
      message: '复审进行中，请稍后再试',
    })
    await confirmPublicFlow(w)
    await flushPromises()
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toContain('复审进行中')
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)
    expect(w.find('[data-testid="public-gate-done"]').exists()).toBe(false)
  })

  it.skipIf(withoutReference)('silent preview without new turns does not drop optimistic ReAct queue', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    const basePreview = {
      status: 'active',
      kind: 'review',
      nonce: 'n-race',
      reactSessionAlive: true,
      sessionBusy: false,
      waiting: 0,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
    }
    mocks.preview.mockResolvedValue({ ...basePreview })
    let resolveReply: ((value: unknown) => void) | undefined
    mocks.reply.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveReply = resolve
        }),
    )
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="clarify-input"]').setValue('改标题')
    await w.get('[data-testid="clarify-send-icon"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="clarify-review-queue"]').exists()).toBe(true)
    expect(w.get('[data-testid="clarify-review-queue"]').text()).toContain('改标题')

    mocks.preview.mockResolvedValue({
      ...basePreview,
      sessionBusy: false,
      waiting: 0,
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
    })
    await (w.vm as unknown as { loadPreview: (opts?: { silent?: boolean }) => Promise<void> }).loadPreview({
      silent: true,
    })
    await flushPromises()
    expect(w.find('[data-testid="clarify-review-queue"]').exists()).toBe(true)
    expect(w.get('[data-testid="clarify-review-queue"]').text()).toContain('改标题')
    expect(w.find('[data-testid="public-gate-done"]').exists()).toBe(false)
    expect(mocks.decide).not.toHaveBeenCalled()

    resolveReply?.({ status: 'accepted' })
    await flushPromises()
    expect(w.find('[data-testid="clarify-review-queue"]').exists()).toBe(true)
    // One primary action: while busy it is 停止, 确认并流转 returns when idle.
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
  })

  it('sessionBusy preview restores thinking placeholder and cancel', async () => {
    window.location.hash = `#t=${'dd'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-busy-resume',
      reactSessionAlive: true,
      sessionBusy: true,
      waiting: 0,
      activeItem: { text: '改标题' },
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
      dialogue: pubDialogue({
        busy: true,
        rows: [
          { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
          { role: 'human', text: '改标题', at: '1', turnId: 't1' },
          { role: 'agent', text: '', at: '2', turnId: 't1', streaming: true },
        ],
        turns: [runningTurn('t1', { text: '改标题' })],
      }),
    })
    const w = mountView()
    await flushPromises()
    await flushPromises()
    expect(w.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(true)
    expect(w.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
    // One primary action: while busy it is 停止, 确认并流转 returns when idle.
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-done"]').exists()).toBe(false)
  })

  it('a preview dialogue with a running reply streams agent text (poll fallback)', async () => {
    window.location.hash = `#t=${'dd'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-live',
      reactSessionAlive: true,
      sessionBusy: true,
      waiting: 0,
      activeItem: { text: '改成绿的' },
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
      dialogue: pubDialogue({
        busy: true,
        rows: [
          { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
          { role: 'human', text: '改成绿的', at: '1', turnId: 't1' },
          { role: 'agent', text: '标题已改为绿色（#16a34a）', at: '2', turnId: 't1', streaming: true },
        ],
        turns: [runningTurn('t1', { text: '改成绿的' })],
      }),
    })
    const w = mountView()
    await flushPromises()
    await flushPromises()
    expect((w.text().match(/改成绿的/g) || []).length).toBe(1)
    expect(w.text()).toContain('标题已改为绿色')
    expect(w.find('[data-testid="clarify-stream-caret"]').exists()).toBe(true)
    expect(w.find('[data-testid="clarify-busy-status"]').text()).toContain('思考中')
    expect(w.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
    expect(w.find('[data-testid="clarify-busy-status"]').text()).not.toContain('输出中')
  })

  it('does not duplicate human when turns already completed the busy activeItem', async () => {
    window.location.hash = `#t=${'dd'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-dup',
      reactSessionAlive: true,
      sessionBusy: true,
      waiting: 0,
      activeItem: { text: '改成绿的' },
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [
        { role: 'human', text: '改成绿的', at: '2026-08-01T00:01:00Z' },
        { role: 'agent', text: '标题已改为绿色（#16a34a）', at: '2026-08-01T00:02:00Z' },
      ],
    })
    const w = mountView()
    await flushPromises()
    await flushPromises()
    expect((w.text().match(/改成绿的/g) || []).length).toBe(1)
    expect(w.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(false)
    expect(w.text()).toContain('标题已改为绿色')
  })

  it('public events WS auth then a dialogue frame streams into the chat', async () => {
    window.location.hash = `#t=${'dd'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-ws',
      reactSessionAlive: true,
      sessionBusy: true,
      waiting: 0,
      activeItem: { text: '改成绿的' },
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView()
    await flushPromises()
    await flushPromises()
    const sock = FakeWebSocket.instances[FakeWebSocket.instances.length - 1]
    expect(sock).toBeTruthy()
    expect(sock.sent.some((s) => s.includes('dd'.repeat(32)))).toBe(true)
    sock.emit(pubDialogue({
      busy: true,
      rows: [
        { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
        { role: 'human', text: '改成绿的', at: '1', turnId: 't1' },
        { role: 'agent', text: '流式产出正文', at: '2', turnId: 't1', streaming: true },
      ],
      turns: [runningTurn('t1', { text: '改成绿的' })],
    }))
    await flushPromises()
    expect(w.text()).toContain('流式产出正文')
    expect(w.find('[data-testid="clarify-stream-caret"]').exists()).toBe(true)
  })

  it.skipIf(withoutReference)('public poll/WS queued items keep annotations badge and refill on edit (plan g1/f4)', async () => {
    const queuedAnnotated = () => pubDialogue({
      busy: true,
      rows: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
      turns: [
        runningTurn('t-run', { text: '当前请求' }),
        queuedTurn('pub-q-1', 0, {
          text: '公共排队带标注',
          annotations: [{ label: '公共点', selector: '#pub-hero', jsonPath: 'goals[0]' }],
        }),
      ],
    })
    window.location.hash = `#t=${'ee'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-q-ann',
      reactSessionAlive: true,
      sessionBusy: false,
      waiting: 1,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
      dialogue: queuedAnnotated(),
    })
    mocks.cancel.mockResolvedValue({})
    const w = mountView()
    await flushPromises()
    await flushPromises()
    expect(w.text()).toMatch(/批注/)
    expect(w.text()).toContain('公共排队带标注')

    // A later WS state of the same queue keeps the badge.
    const sock = FakeWebSocket.instances[FakeWebSocket.instances.length - 1]
    expect(sock).toBeTruthy()
    sock.emit(queuedAnnotated())
    await flushPromises()
    expect(w.text()).toMatch(/批注/)

    await w.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    expect((w.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe(
      '公共排队带标注',
    )
    const anns = (w.vm as unknown as { annotations: Array<{ label?: string; selector?: string }> })
      .annotations
    expect(anns).toEqual([{ label: '公共点', selector: '#pub-hero', jsonPath: 'goals[0]' }])
  })

  it('unavailable states keep dark chrome without confirm/send', async () => {
    window.location.hash = `#t=${'bb'.repeat(32)}`
    mocks.preview.mockResolvedValue({ status: 'expired', kind: 'human_gate' })
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-badge"]').text()).toBe('外部一次决策')
    expect(w.get('[data-testid="public-gate-invalid"]').text()).toContain('已过期')
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-input"]').exists()).toBe(false)
    expect(w.get('[data-testid="public-gate-root"]').text()).not.toMatch(/请确认本次交付/)
  })

  it('clears the previous preview and discards a stale hash response', async () => {
    const tokenA = 'aa'.repeat(32)
    const tokenB = 'bb'.repeat(32)
    let resolveA!: (value: unknown) => void
    mocks.preview.mockImplementation((tok: string) => {
      if (tok === tokenA) {
        return new Promise((resolve) => {
          resolveA = resolve
        })
      }
      return Promise.resolve({
        status: 'active',
        kind: 'human_gate',
        nonce: 'nB',
        productKind: 'structured',
        productName: 'TokenB-only',
        structured: { name: 'TokenB-only', doc: { title: 'Token B' } },
        actions: { approve: 'approve' },
      })
    })

    history.replaceState(null, '', `#t=${tokenA}`)
    const w = mountView()
    await flushPromises()
    expect(w.find('[data-testid="public-gate-loading"]').exists()).toBe(true)
    expect(w.get('[data-testid="public-gate-loading"]').attributes('role')).toBe('status')
    expect(w.get('[data-testid="public-gate-root"]').text()).not.toMatch(/run-|TokenA/)

    history.replaceState(null, '', `#t=${tokenB}`)
    await (w.vm as unknown as { loadPreview: () => Promise<void> }).loadPreview()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-product-name"]').text()).toBe('TokenB-only')

    resolveA({
      status: 'active',
      kind: 'human_gate',
      title: 'TokenA-SECRET',
      nonce: 'nA',
      visualHtml: '<p>run-old-internal</p>',
      actions: { approve: 'approve' },
    })
    await flushPromises()
    expect(w.text()).not.toContain('TokenA-SECRET')
    expect(w.text()).not.toContain('run-old-internal')
    expect(w.get('[data-testid="public-gate-product-name"]').text()).toBe('TokenB-only')
  })

  it('shows submitting state and ignores duplicate final actions', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n1',
      actions: { approve: 'approve', reject: 'revise' },
    })
    let resolveDecide!: (value: unknown) => void
    mocks.decide.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveDecide = resolve
        }),
    )
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="public-gate-name"]').setValue('Jordan')
    await w.get('[data-testid="public-gate-comment"]').setValue('可以流转')
    await w.get('[data-testid="clarify-confirm-flow"]').trigger('click')
    await w.get('[data-testid="clarify-confirm-flow"]').trigger('click')
    expect(document.querySelectorAll('[data-testid="confirm-flow-dialog-accept"]')).toHaveLength(1)
    expect(mocks.decide).not.toHaveBeenCalled()
    await acceptConfirmFlowDialog()
    await w.get('[data-testid="public-gate-reject"]').trigger('click')
    await flushPromises()

    expect(mocks.decide).toHaveBeenCalledTimes(1)
    expect(w.get('[data-testid="clarify-confirm-flow"]').text()).toContain('校验中')
    expect(w.get('[data-testid="public-gate-reject"]').text()).toContain('提交中…')
    expect((w.get('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(true)
    expect((w.get('[data-testid="public-gate-reject"]').element as HTMLButtonElement).disabled).toBe(true)

    resolveDecide({ status: 'approved' })
    await flushPromises()
    expect(w.get('[data-testid="public-gate-done"]').text()).toContain('已确认')
  })

  it('sandboxes preview and decision errors without rendering internal messages', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockRejectedValue(new Error('internal stack /api/runs/run-123 token=abc'))
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-network-error"]').text()).toContain('网络错误')
    expect(w.text()).not.toContain('internal stack')
    expect(w.text()).not.toContain('run-123')
    expect(w.text()).not.toContain('token=abc')
    expect(w.find('[data-testid="public-gate-invalid"]').exists()).toBe(false)

    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n1',
      actions: { approve: 'approve' },
    })
    await w.get('[data-testid="public-gate-network-retry"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="public-gate-name"]').setValue('Jordan')
    await w.get('[data-testid="public-gate-comment"]').setValue('可以流转')
    mocks.decide.mockRejectedValueOnce(new Error('postgres connection refused at 10.1.2.3'))
    await confirmPublicFlow(w)
    await flushPromises()
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toBe('安全校验未通过，请再试一次「确认并流转」')
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).not.toMatch(/网络错误/)
    expect(w.text()).not.toContain('postgres')
    expect(w.text()).not.toContain('10.1.2.3')
    expect(w.text()).not.toMatch(/\bcsrf\b|\bnonce\b/i)
    expect(w.find('[data-testid="public-gate-workbench"]').exists()).toBe(true)
    expect((w.get('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(false)
  })

  it('maps decide failures to Demo-locked footnotes without leaking internals', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n1',
      actions: { approve: 'approve' },
    })
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="public-gate-name"]').setValue('Jordan')
    await w.get('[data-testid="public-gate-comment"]').setValue('可以流转')

    const cases: Array<{ err: unknown; copy: string }> = [
      {
        err: Object.assign(new Error('csrf rejected'), { status: 403, body: { error: 'csrf', message: 'csrf rejected' } }),
        copy: '安全校验未通过，请再试一次「确认并流转」',
      },
      {
        err: Object.assign(new Error('rate_limited'), { status: 429, body: { error: 'rate_limited' } }),
        copy: '请求过于频繁，请稍后再试',
      },
      {
        err: Object.assign(new Error('Failed to fetch'), { name: 'TypeError', message: 'Failed to fetch' }),
        copy: '网络故障，请检查网络后重试',
      },
      {
        err: Object.assign(new Error('upstream 502'), { status: 502, body: { error: 'unavailable' } }),
        copy: '网络故障，请检查网络后重试',
      },
    ]
    for (const c of cases) {
      mocks.decide.mockRejectedValueOnce(c.err)
      await confirmPublicFlow(w)
      await flushPromises()
      expect(w.get('[data-testid="clarify-confirm-error"]').text()).toBe(c.copy)
      expect(w.text()).not.toMatch(/\bcsrf\b|\bnonce\b/i)
      expect(w.find('[data-testid="public-gate-workbench"]').exists()).toBe(true)
      expect(w.find('[data-testid="public-gate-invalid"]').exists()).toBe(false)
      expect((w.get('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(false)
    }
  })

  it('does not silent-poll preview while confirming', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-poll',
      actions: { approve: 'approve', reject: 'revise' },
    })
    let resolveDecide!: (value: unknown) => void
    mocks.decide.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveDecide = resolve
        }),
    )
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="public-gate-name"]').setValue('Jordan')
    await w.get('[data-testid="public-gate-comment"]').setValue('可以流转')
    const previewCalls = mocks.preview.mock.calls.length
    await confirmPublicFlow(w)
    await flushPromises()
    await new Promise((r) => setTimeout(r, 2500))
    await flushPromises()
    expect(mocks.preview.mock.calls.length).toBe(previewCalls)
    expect(w.get('[data-testid="clarify-confirm-flow"]').text()).toContain('校验中')
    resolveDecide({ status: 'approved' })
    await flushPromises()
    expect(w.get('[data-testid="public-gate-done"]').text()).toContain('已确认')
  })

  it('silently retries once on nonce failure and hides the error on success', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-old',
      reactSessionAlive: true,
      actions: { confirm: 'confirm' },
    })
    const w = mountView()
    await flushPromises()
    mocks.decide
      .mockRejectedValueOnce(
        Object.assign(new Error('nonce'), { status: 403, body: { error: 'nonce', message: 'nonce expired' } }),
      )
      .mockResolvedValueOnce({ status: 'confirmed' })
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-new',
      reactSessionAlive: true,
      actions: { confirm: 'confirm' },
    })
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledTimes(2)
    expect(mocks.decide.mock.calls[0][0]).toEqual(expect.objectContaining({ nonce: 'n-old' }))
    expect(mocks.decide.mock.calls[1][0]).toEqual(expect.objectContaining({ nonce: 'n-new' }))
    expect(w.find('[data-testid="clarify-confirm-error"]').exists()).toBe(false)
    expect(w.get('[data-testid="public-gate-done"]').text()).toContain('已确认')
    expect(w.text()).not.toMatch(/\bnonce\b/i)
  })

  it('retries nonce only once then shows security footnote', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-a',
      reactSessionAlive: true,
      actions: { confirm: 'confirm' },
    })
    const w = mountView()
    await flushPromises()
    mocks.decide.mockRejectedValue(
      Object.assign(new Error('nonce'), { status: 403, body: { error: 'nonce' } }),
    )
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-b',
      reactSessionAlive: true,
      actions: { confirm: 'confirm' },
    })
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledTimes(2)
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toBe('安全校验未通过，请再试一次「确认并流转」')
    expect(w.text()).not.toMatch(/\bnonce\b/i)
    expect((w.get('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(false)
  })

  it('does not refresh nonce for csrf, rate limit, or network failures', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-fixed',
      reactSessionAlive: true,
      actions: { confirm: 'confirm' },
    })
    const w = mountView()
    await flushPromises()
    const previewCalls = mocks.preview.mock.calls.length
    mocks.decide.mockRejectedValueOnce(
      Object.assign(new Error('csrf'), { status: 403, body: { error: 'csrf' } }),
    )
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledTimes(1)
    expect(mocks.preview.mock.calls.length).toBe(previewCalls)
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toContain('安全校验未通过')

    mocks.decide.mockRejectedValueOnce(
      Object.assign(new Error('rate'), { status: 429, body: { error: 'rate_limited' } }),
    )
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledTimes(2)
    expect(mocks.preview.mock.calls.length).toBe(previewCalls)
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toBe('请求过于频繁，请稍后再试')

    mocks.decide.mockRejectedValueOnce(Object.assign(new Error('Failed to fetch'), { name: 'TypeError' }))
    await confirmPublicFlow(w)
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledTimes(3)
    expect(mocks.preview.mock.calls.length).toBe(previewCalls)
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toBe('网络故障，请检查网络后重试')
  })

  it('keeps workbench with disabled confirm when the link becomes invalid after open', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-used',
      reactSessionAlive: true,
      actions: { confirm: 'confirm' },
    })
    const w = mountView()
    await flushPromises()
    expect(w.find('[data-testid="public-gate-workbench"]').exists()).toBe(true)
    mocks.decide.mockResolvedValueOnce({ status: 'used', error: 'conflict' })
    await confirmPublicFlow(w)
    await flushPromises()
    expect(w.find('[data-testid="public-gate-workbench"]').exists()).toBe(true)
    expect(w.find('[data-testid="public-gate-invalid"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-done"]').exists()).toBe(false)
    expect(w.get('[data-testid="clarify-confirm-error"]').text()).toBe('链接失效，请重新打开复审链接')
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)
    expect((w.get('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(true)
  })

  it('silent poll merge keeps visualHtml when server omits unchanged body (plan g2.2)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-merge',
      visualHtml: '<p>keep-me</p>',
      visualHtmlHash: 'vh1',
      upstream: { name: 'clarified_requirement.json', title: '澄清', summary: '摘要' },
      upstreamHash: 'up1',
      remainingSec: 100,
      actions: { approve: 'approve', confirm: 'approve' },
      productKind: 'visual',
      productName: 'page.html',
    })
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-visual"]').html()).toContain('keep-me')

    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-merge-2',
      visualHtmlHash: 'vh1',
      upstreamHash: 'up1',
      remainingSec: 98,
      actions: { approve: 'approve', confirm: 'approve' },
      productKind: 'visual',
      productName: 'page.html',
    })
    await (w.vm as unknown as { loadPreview: (opts?: { silent?: boolean }) => Promise<void> }).loadPreview({
      silent: true,
    })
    await flushPromises()
    expect(w.get('[data-testid="public-gate-visual"]').html()).toContain('keep-me')
    expect(mocks.preview.mock.calls[mocks.preview.mock.calls.length - 1]?.[2]).toEqual(
      expect.objectContaining({
        visualHtmlHash: 'vh1',
        upstreamHash: 'up1',
        silent: true,
        issueNonce: false,
      }),
    )
  })

  it('loads upstream doc on enlarge and retries on failure without blocking approve (plan g1.3)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-up',
      visualHtml: '<p>ok</p>',
      reactSessionAlive: true,
      upstream: { name: 'clarified_requirement.json', title: '澄清', summary: '仅摘要' },
      actions: { approve: 'approve', reject: 'revise', confirm: 'approve' },
      productKind: 'visual',
      productName: 'page.html',
    })
    mocks.upstream.mockRejectedValueOnce(new Error('upstream_timeout'))
    const w = mountView()
    await flushPromises()
    expect(mocks.upstream).not.toHaveBeenCalled()
    await w.get('[data-testid="public-gate-upstream-enlarge"]').trigger('click')
    await flushPromises()
    expect(mocks.upstream).toHaveBeenCalledTimes(1)
    const errEl = document.body.querySelector('[data-testid="public-gate-upstream-error"]')
    expect(errEl?.textContent || '').toContain('upstream_timeout')
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)

    mocks.upstream.mockResolvedValueOnce({
      status: 'active',
      upstream: {
        name: 'clarified_requirement.json',
        title: '澄清',
        doc: { title: '澄清全文', goals: ['g1'] },
      },
    })
    const retryBtn = document.body.querySelector('[data-testid="public-gate-upstream-retry"]') as HTMLButtonElement | null
    expect(retryBtn).toBeTruthy()
    retryBtn!.click()
    await flushPromises()
    const docEl = document.body.querySelector('[data-testid="public-gate-upstream-doc"]')
    expect(docEl).toBeTruthy()
    expect(docEl?.textContent || '').toMatch(/g1|澄清/)
  })

  function setVisibility(state: DocumentVisibilityState) {
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => state,
    })
    document.dispatchEvent(new Event('visibilitychange'))
  }

  it('stops polling while the tab is hidden and does not unmount preview (plan g1.1)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-vis',
      visualHtml: '<p>stay-mounted</p>',
      visualHtmlHash: 'vh-stay',
      expiresAt: new Date(Date.now() + 3600_000).toISOString(),
      remainingSec: 3600,
      actions: { approve: 'approve', confirm: 'approve' },
      productKind: 'visual',
      productName: 'page.html',
    })
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-visual"]').html()).toContain('stay-mounted')
    const before = mocks.preview.mock.calls.length
    setVisibility('hidden')
    await flushPromises()
    await new Promise((r) => setTimeout(r, 2500))
    await flushPromises()
    expect(mocks.preview.mock.calls.length).toBe(before)
    expect(w.get('[data-testid="public-gate-visual"]').html()).toContain('stay-mounted')
    expect(w.find('[data-testid="public-gate-workbench"]').exists()).toBe(true)
    setVisibility('visible')
  })

  it.skipIf(withoutReference)('resumes with a silent refresh and keeps draft plus preview (plan g1.2 / g5.2)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-resume',
      visualHtml: '<p>keep-iframe</p>',
      visualHtmlHash: 'vh-resume',
      expiresAt: new Date(Date.now() + 3600_000).toISOString(),
      remainingSec: 3600,
      reactSessionAlive: true,
      actions: { approve: 'approve', confirm: 'approve', reply: 'reply' },
      productKind: 'visual',
      productName: 'page.html',
      turns: [{ role: 'agent', text: '请审阅', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="clarify-input"]').setValue('未发送草稿')
    setVisibility('hidden')
    await flushPromises()
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-resume-2',
      visualHtmlHash: 'vh-resume',
      remainingSec: 3500,
      reactSessionAlive: true,
      actions: { approve: 'approve', confirm: 'approve', reply: 'reply' },
      productKind: 'visual',
      productName: 'page.html',
    })
    const before = mocks.preview.mock.calls.length
    setVisibility('visible')
    await flushPromises()
    expect(mocks.preview.mock.calls.length).toBeGreaterThan(before)
    const lastKnown = mocks.preview.mock.calls[mocks.preview.mock.calls.length - 1]?.[2]
    expect(lastKnown).toEqual(expect.objectContaining({ silent: true, issueNonce: true }))
    expect(w.get('[data-testid="clarify-input"]').element).toHaveProperty('value', '未发送草稿')
    expect(w.get('[data-testid="public-gate-visual"]').html()).toContain('keep-iframe')
    expect(w.find('[data-testid="public-gate-loading"]').exists()).toBe(false)
  })

  it('shows remaining time from expiresAt, not stale remainingSec (plan g2.1)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-clock',
      remainingSec: 30,
      expiresAt: new Date(Date.now() + 90 * 60 * 1000).toISOString(),
      actions: { approve: 'approve', confirm: 'approve' },
    })
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="public-gate-remaining"]').text()).toContain('1 小时')
    expect(w.get('[data-testid="public-gate-remaining"]').text()).not.toContain('1 分钟')
  })

  it.skipIf(withoutReference)('identical silent polls do not drop visual or the composer draft (plan g3.1 / g3.2)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    const base = {
      status: 'active',
      kind: 'human_gate',
      visualHtml: '<p>stable</p>',
      visualHtmlHash: 'vh-stable',
      structuredHash: 'st-stable',
      turnsHash: 'tn-stable',
      upstreamHash: 'up-stable',
      reactSessionAlive: true,
      sessionBusy: false,
      waiting: 0,
      actions: { approve: 'approve', confirm: 'approve', reply: 'reply' },
      productKind: 'visual',
      productName: 'page.html',
      turns: [{ role: 'agent', text: '请审阅', at: '2026-08-01T00:00:00Z' }],
    }
    mocks.preview.mockResolvedValue({ ...base, nonce: 'n0', remainingSec: 4000 })
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="clarify-input"]').setValue('idle-draft')
    for (let i = 1; i <= 8; i++) {
      mocks.preview.mockResolvedValue({
        ...base,
        nonce: `n${i}`,
        remainingSec: 4000 - i,
      })
      await (w.vm as unknown as { loadPreview: (opts?: { silent?: boolean }) => Promise<void> }).loadPreview({
        silent: true,
      })
      await flushPromises()
    }
    expect(w.get('[data-testid="public-gate-visual"]').html()).toContain('stable')
    expect(w.get('[data-testid="clarify-input"]').element).toHaveProperty('value', 'idle-draft')
  })

  it('retries nonce once on reject as well as confirm (plan g4.2)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-old-rej',
      actions: { approve: 'approve', reject: 'revise', confirm: 'approve' },
    })
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="public-gate-name"]').setValue('Jordan')
    await w.get('[data-testid="public-gate-comment"]').setValue('需要驳回')
    mocks.decide
      .mockRejectedValueOnce(
        Object.assign(new Error('nonce'), { status: 403, body: { error: 'nonce', message: 'nonce expired' } }),
      )
      .mockResolvedValueOnce({ status: 'rejected' })
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-new-rej',
      actions: { approve: 'approve', reject: 'revise', confirm: 'approve' },
    })
    await w.get('[data-testid="public-gate-reject"]').trigger('click')
    await flushPromises()
    expect(mocks.decide).toHaveBeenCalledTimes(2)
    expect(mocks.decide.mock.calls[0][0]).toEqual(expect.objectContaining({ nonce: 'n-old-rej', action: 'revise' }))
    expect(mocks.decide.mock.calls[1][0]).toEqual(expect.objectContaining({ nonce: 'n-new-rej', action: 'revise' }))
    expect(w.get('[data-testid="public-gate-done"]').text()).toContain('已驳回')
  })

  it.skipIf(withoutReference)('silent 429 does not clear draft or leave the workbench (plan g5.2)', async () => {
    window.location.hash = `#t=${'aa'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'human_gate',
      nonce: 'n-429',
      visualHtml: '<p>ok</p>',
      reactSessionAlive: true,
      actions: { approve: 'approve', confirm: 'approve', reply: 'reply' },
      productKind: 'visual',
      productName: 'page.html',
    })
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="clarify-input"]').setValue('keep-on-429')
    mocks.preview.mockRejectedValueOnce(
      Object.assign(new Error('rate_limited'), { status: 429, body: { error: 'rate_limited' } }),
    )
    await (w.vm as unknown as { loadPreview: (opts?: { silent?: boolean }) => Promise<void> }).loadPreview({
      silent: true,
    })
    await flushPromises()
    expect(w.get('[data-testid="clarify-input"]').element).toHaveProperty('value', 'keep-on-429')
    expect(w.find('[data-testid="public-gate-workbench"]').exists()).toBe(true)
    expect(w.find('[data-testid="public-gate-network-error"]').exists()).toBe(false)
    expect(w.get('[data-testid="public-gate-visual"]').html()).toContain('ok')
  })

  it('plan g4.3: poll authoritative idle clears thinking/Cancel; confirm uses local !sessionBusy', async () => {
    window.location.hash = `#t=${'ee'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-sticky',
      reactSessionAlive: true,
      sessionBusy: true,
      waiting: 0,
      activeItem: { text: '改成绿的' },
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
      dialogue: pubDialogue({
        busy: true,
        rows: [
          { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
          { role: 'human', text: '改成绿的', at: '2026-08-01T00:01:00Z', turnId: 't1' },
          { role: 'agent', text: '', at: '2', turnId: 't1', streaming: true },
        ],
        turns: [runningTurn('t1', { text: '改成绿的' })],
      }),
    })
    const w = mountView()
    await flushPromises()
    await flushPromises()
    expect(w.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(true)
    expect(w.find('[data-testid="clarify-review-cancel"]').exists()).toBe(true)
    // One primary action: while busy it is 停止, 确认并流转 returns when idle.
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)

    // Authoritative idle poll — clear stale activeItem explicitly (sparse merge).
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-idle',
      reactSessionAlive: true,
      sessionBusy: false,
      waiting: 0,
      activeItem: null,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [
        { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
        { role: 'human', text: '改成绿的', at: '2026-08-01T00:01:00Z' },
        { role: 'agent', text: '标题已改为绿色', at: '2026-08-01T00:02:00Z' },
      ],
      dialogue: pubDialogue({
        rows: [
          { role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' },
          { role: 'human', text: '改成绿的', at: '2026-08-01T00:01:00Z', turnId: 't1' },
          { role: 'agent', text: '标题已改为绿色', at: '2026-08-01T00:02:00Z', turnId: 't1' },
        ],
        turns: [endedTurn('t1', 'ok')],
      }),
    })
    await (w.vm as unknown as { loadPreview: (opts?: { silent?: boolean }) => Promise<void> }).loadPreview({
      silent: true,
    })
    await flushPromises()
    await flushPromises()

    expect(w.text()).not.toContain('Agent 正在思考下一轮')
    expect(w.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-busy-placeholder"]').exists()).toBe(false)
    const confirm = w.find('[data-testid="clarify-confirm-flow"]')
    expect(confirm.exists()).toBe(true)
    expect((confirm.element as HTMLButtonElement).disabled).toBe(false)

    // Lagged preview.sessionBusy must not re-disable confirm when local already idle.
    const preview = (w.vm as unknown as { preview: { sessionBusy?: boolean } }).preview
    if (preview) preview.sessionBusy = true
    await flushPromises()
    expect((w.find('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(false)
  })

  it.skipIf(withoutReference)('plan g4.3: a send the server runs and ends returns confirm; confirm follows local busy', async () => {
    window.location.hash = `#t=${'ff'.repeat(32)}`
    mocks.reply.mockResolvedValue({ status: 'accepted' })
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nonce: 'n-ws-idle',
      reactSessionAlive: true,
      sessionBusy: false,
      waiting: 0,
      activeItem: null,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '请复审', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView()
    await flushPromises()
    await flushPromises()

    const vm = w.getComponent(ClarifyChat).vm as unknown as { isSessionBusy: () => boolean }
    await w.get('[data-testid="clarify-input"]').setValue('请改验收')
    const send = w.find('[data-testid="clarify-send-label"]')
    if (send.exists()) await send.trigger('click')
    else await w.find('[data-testid="clarify-send-icon"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="clarify-review-queue"]').exists()).toBe(true)
    expect(w.get('[data-testid="clarify-human-message"]').text()).toContain('请改验收')
    expect(w.text()).toContain('Agent 正在思考下一轮')

    const clientMessageId = sentClientId()
    const human = { role: 'human' as const, text: '请改验收', at: '1', turnId: 'srv-p1', clientMessageId }
    const prompt = { role: 'agent' as const, text: '请复审', at: '2026-08-01T00:00:00Z' }
    const sock = FakeWebSocket.instances[FakeWebSocket.instances.length - 1]
    sock.emit(pubDialogue({
      busy: true,
      rows: [prompt, human, { role: 'agent', text: '验收已更新', at: '2', turnId: 'srv-p1', streaming: true }],
      turns: [runningTurn('srv-p1', { text: '请改验收', clientMessageId }, { clientMessageId })],
    }))
    await flushPromises()
    expect(vm.isSessionBusy()).toBe(true)
    sock.emit(pubDialogue({
      rows: [prompt, human, { role: 'agent', text: '验收已更新', at: '2', turnId: 'srv-p1' }],
      turns: [endedTurn('srv-p1', 'ok', { clientMessageId })],
    }))
    await flushPromises()
    expect(vm.isSessionBusy()).toBe(false)
    expect(w.text()).not.toContain('Agent 正在思考下一轮')
    expect(w.find('[data-testid="clarify-review-cancel"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(true)
    expect((w.find('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(false)

    // Even if preview.sessionBusy lags true, local idle keeps confirm clickable.
    const preview = (w.vm as unknown as { preview: { sessionBusy?: boolean } }).preview
    if (preview) preview.sessionBusy = true
    await flushPromises()
    expect((w.find('[data-testid="clarify-confirm-flow"]').element as HTMLButtonElement).disabled).toBe(false)
  })

})

describe('PublicGateApprovalView chat-only drawer mode', () => {
  const drawerToken = `gse_${'ab'.repeat(16)}`

  it('hands page frames to the drawer and sends its frames on the events socket', async () => {
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'auto',
      remainingSec: 3600,
      reactSessionAlive: true,
      productKind: 'app',
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '预览已就绪', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView('zh-CN', { embedToken: drawerToken })
    await flushPromises()
    const sock = FakeWebSocket.instances[FakeWebSocket.instances.length - 1]
    sock.emit({ type: 'ready' })
    sock.emit({ type: 'page_cmd', id: 'c1', action: 'state' })
    expect(w.emitted('events-ready')).toHaveLength(1)
    expect(w.emitted('page-frame')?.[0]?.[0]).toEqual({ type: 'page_cmd', id: 'c1', action: 'state' })

    const vm = w.vm as unknown as { sendEventsFrame: (f: Record<string, unknown>) => boolean }
    expect(vm.sendEventsFrame({ type: 'page_control', on: true, visible: true })).toBe(true)
    expect(JSON.parse(sock.sent.at(-1)!)).toEqual({ type: 'page_control', on: true, visible: true })
    sock.readyState = 3
    expect(vm.sendEventsFrame({ type: 'page_control', on: false, visible: true })).toBe(false)
    const closedBefore = w.emitted('events-closed')?.length ?? 0
    sock.close()
    expect(w.emitted('events-closed')).toHaveLength(closedBefore + 1)
  })

  it.skipIf(withoutReference)('drives the chat with the embed token and hides stage, chrome and decide', async () => {
    window.location.hash = `#t=${'cc'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'auto',
      remainingSec: 3600,
      reactSessionAlive: true,
      productKind: 'app',
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '预览已就绪', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView('zh-CN', { embedToken: drawerToken })
    await flushPromises()
    expect(mocks.preview.mock.calls[0][0]).toBe(drawerToken)
    expect(mocks.artifacts).not.toHaveBeenCalled()
    expect(w.find('[data-testid="public-gate-chrome"]').exists()).toBe(false)
    expect(w.find('[data-testid="conversation-title"]').exists()).toBe(false)
    expect(w.find('[data-testid="review-shell-stage"]').exists()).toBe(false)
    expect(w.find('[data-testid="review-shell-sash"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="public-gate-footer"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-input"]').exists()).toBe(true)
    expect(w.emitted('status')?.at(-1)).toEqual(['active'])

    ;(w.vm as unknown as { addPick: (p: unknown) => void }).addPick({
      selector: 'button.buy',
      tagName: 'BUTTON',
      outerHTML: '<button class="buy">Buy</button>',
      url: 'http://127.0.0.1:18080/cart',
    })
    await flushPromises()
    const chip = w.get('[data-testid="clarify-annotation-chip"]')
    expect(chip.text()).toContain('button.buy')
    expect(chip.attributes('title')).toContain('/cart · button.buy')
  })

  describe('drawer chat stays in sync after lost frames', () => {
    const prompt = { role: 'agent' as const, text: '预览已就绪', at: '2026-08-01T00:00:00Z' }
    const human = { role: 'human' as const, text: '改文案', at: '2026-08-01T00:01:00Z', turnId: 'p1' }
    const reply = { role: 'agent' as const, text: '这是对文案和颜色的修改', thought: '先读源码', at: '2026-08-01T00:02:00Z', turnId: 'p1' }
    const busy = {
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'auto',
      remainingSec: 3600,
      reactSessionAlive: true,
      productKind: 'app',
      sessionBusy: true,
      waiting: 0,
      activeItem: { text: '改文案' },
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [{ role: 'agent', text: '预览已就绪', at: '2026-08-01T00:00:00Z' }],
    }
    const idle = () => ({
      ...busy,
      sessionBusy: false,
      activeItem: null,
      turns: [
        ...busy.turns,
        { role: 'human', text: '改文案', at: '2026-08-01T00:01:00Z' },
        { role: 'agent', text: '这是对文案和颜色的修改', thought: '先读源码', at: '2026-08-01T00:02:00Z' },
      ],
      dialogue: pubDialogue({ rows: [prompt, human, reply], turns: [endedTurn('p1', 'ok')] }),
    })
    const caret = '[data-testid="clarify-stream-caret"]'

    async function mountStreaming() {
      mocks.preview.mockResolvedValue(busy)
      const w = mountView('zh-CN', { embedToken: drawerToken })
      await flushPromises()
      await flushPromises()
      const sock = FakeWebSocket.instances[FakeWebSocket.instances.length - 1]
      sock.emit({ type: 'ready' })
      sock.emit(pubDialogue({
        busy: true,
        rows: [prompt, human, { ...reply, streaming: true }],
        turns: [runningTurn('p1', { text: '改文案' })],
      }))
      await flushPromises()
      expect(w.find(caret).exists()).toBe(true)
      return { w, sock }
    }

    function expectSettled(w: VueWrapper) {
      expect(w.find(caret).exists()).toBe(false)
      expect((w.text().match(/这是对文案和颜色的修改/g) || []).length).toBe(1)
    }

    it('an idle poll ends the reply when turn_done never arrives', async () => {
      const { w } = await mountStreaming()
      mocks.preview.mockResolvedValue(idle())
      await (w.vm as unknown as { loadPreview: (opts?: { silent?: boolean }) => Promise<void> }).loadPreview({ silent: true })
      await flushPromises()
      await flushPromises()
      expectSettled(w)
    })

    it('a reconnected events socket re-reads the transcript', async () => {
      const { w, sock } = await mountStreaming()
      mocks.preview.mockClear()
      mocks.preview.mockResolvedValue(idle())
      sock.emit({ type: 'ready' })
      await flushPromises()
      await flushPromises()
      expect(mocks.preview).toHaveBeenCalled()
      expectSettled(w)
    })

    it('a silent busy chat resyncs even while the page is hidden', async () => {
      vi.useFakeTimers()
      try {
        const { w } = await mountStreaming()
        Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' })
        document.dispatchEvent(new Event('visibilitychange'))
        mocks.preview.mockClear()
        mocks.preview.mockResolvedValue(idle())
        await vi.advanceTimersByTimeAsync(10_000)
        expect(mocks.preview).not.toHaveBeenCalled()
        await vi.advanceTimersByTimeAsync(15_000)
        await flushPromises()
        expect(mocks.preview).toHaveBeenCalledTimes(1)
        expectSettled(w)
      } finally {
        Reflect.deleteProperty(document, 'visibilityState')
        vi.useRealTimers()
      }
    })
  })

  it('cold drawer session offers no confirm and points back to Grasp', async () => {
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'clarify',
      remainingSec: 3600,
      reactSessionAlive: false,
      actions: { confirm: 'confirm', reply: 'reply' },
      turns: [{ role: 'agent', text: '完成', at: '2026-08-01T00:00:00Z' }],
    })
    const w = mountView('zh-CN', { embedToken: drawerToken })
    await flushPromises()
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-input"]').exists()).toBe(false)
    expect(w.get('[data-testid="public-gate-cold-hint"]').text()).toContain('回到 Grasp')
  })

  it.skipIf(withoutReference)('plan g2: drawer renders inbox choice cards and submits the same envelope', async () => {
    mocks.reply.mockResolvedValue({ status: 'accepted' })
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'clarify',
      remainingSec: 3600,
      reactSessionAlive: true,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [
        {
          role: 'agent',
          text: '请在上面的选项里选',
          at: '2026-08-01T00:00:00Z',
          questions: [
            {
              id: 'q1',
              prompt: '哪一块没显示全',
              options: [
                { id: 'title', label: '标题区', recommended: true, demoHtml: '<!doctype html><p>title-preview</p>' },
                { id: 'body', label: '正文区' },
              ],
            },
            {
              id: 'q2',
              prompt: '要不要保留推荐',
              allowMultiple: true,
              options: [
                { id: 'keep', label: '保留', recommended: true },
                { id: 'drop', label: '去掉' },
              ],
            },
          ],
        },
      ],
    })
    const w = mountView('zh-CN', { embedToken: drawerToken })
    await flushPromises()

    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.get('[data-testid="clarify-question-prompt"]').text()).toContain('哪一块没显示全')
    expect(w.text()).toContain('请在上面的选项里选')
    expect(w.text()).toContain('1 / 2')
    expect(w.text()).toContain('单选')
    const labels = w.findAll('[data-testid="clarify-option-label"]').map((n) => n.text())
    expect(labels).toEqual(['标题区', '正文区'])
    expect(w.text()).toContain('推荐')
    expect(w.find('[data-testid="clarify-other-input"]').exists()).toBe(true)
    expect(w.get('[data-testid="clarify-input"]').attributes('placeholder')).toContain('跳过本轮提问')
    expect(w.get('[data-testid="clarify-scroller"]').element.querySelector('[data-testid="html-preview"]')).toBeNull()
    expect(w.get('[data-testid="clarify-scroller"]').text()).not.toContain('title-preview')
    expect(w.find('[data-testid="clarify-option-enlarge"]').exists()).toBe(false)
    expect(w.get('[data-testid="clarify-demo-label"]').text()).toBe('标题区')
    const enlarge = w.get('[data-testid="clarify-demo-enlarge"]')
    expect(enlarge.text()).not.toContain('放大')
    expect(enlarge.text()).not.toContain('Enlarge')
    expect(enlarge.attributes('aria-label')).toBe('放大')
    expect(enlarge.attributes('title')).toBe('放大')
    expect(enlarge.get('[data-icon="expand"]').attributes('width')).toBe('11')

    const next = w.findAll('button').find((b) => b.text().includes('下一个'))
    expect(next).toBeTruthy()
    await next!.trigger('click')
    expect(w.get('[data-testid="clarify-question-prompt"]').text()).toContain('要不要保留推荐')
    expect(w.text()).toContain('多选')
    expect(w.text()).toContain('采用推荐')
    expect(w.text()).toContain('确认选择')

    const confirmChoice = w.findAll('button').find((b) => b.text().includes('确认选择'))
    expect(confirmChoice).toBeTruthy()
    expect((confirmChoice!.element as HTMLButtonElement).disabled).toBe(false)
    await confirmChoice!.trigger('click')
    await flushPromises()
    expect(mocks.reply).toHaveBeenCalledWith(
      expect.objectContaining({
        token: drawerToken,
        text: expect.stringMatching(/^我的选择:\n- 哪一块没显示全 → 标题区/),
      }),
    )
  })

  it.skipIf(withoutReference)('plan g2: drawer form uses the inbox fill envelope and plain turns stay plain', async () => {
    mocks.reply.mockResolvedValue({ status: 'accepted' })
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'clarify',
      remainingSec: 3600,
      reactSessionAlive: true,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [
        {
          role: 'agent',
          text: '',
          at: '2026-08-01T00:00:00Z',
          forms: [
            {
              title: '补环境',
              fields: [{ name: 'host', label: '主机', type: 'text', value: 'preview.example', required: true }],
            },
          ],
        },
      ],
    })
    const w = mountView('zh-CN', { embedToken: drawerToken })
    await flushPromises()
    expect(w.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-option-btn"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-form-card"]').exists()).toBe(true)
    expect(w.get('[data-testid="clarify-input"]').attributes('placeholder')).toContain('跳过本轮提问')
    await w.get('[data-testid="clarify-form-submit"]').trigger('click')
    await flushPromises()
    expect(mocks.reply).toHaveBeenCalledWith(
      expect.objectContaining({
        token: drawerToken,
        text: expect.stringContaining('我的填写:\n- 主机 → preview.example'),
      }),
    )

    mocks.reply.mockClear()
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'clarify',
      remainingSec: 3600,
      reactSessionAlive: true,
      actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
      turns: [
        { role: 'agent', text: '普通说明', at: '2026-08-01T00:00:00Z' },
        {
          role: 'human',
          text: '我的选择:\n- 哪一块没显示全 → 标题区',
          at: '2026-08-01T00:01:00Z',
          annotations: [{ selector: '#title', label: '标题批注', note: '改这里' }],
        },
      ],
    })
    const plain = mountView('zh-CN', { embedToken: drawerToken })
    await flushPromises()
    expect(plain.find('[data-testid="clarify-confirm-flow"]').exists()).toBe(false)
    expect(plain.find('[data-testid="clarify-option-btn"]').exists()).toBe(false)
    expect(plain.find('[data-testid="clarify-form-card"]').exists()).toBe(false)
    expect(plain.get('[data-testid="clarify-input"]').attributes('placeholder')).toContain('请先描述目标')
    expect(plain.text()).toContain('普通说明')
    expect(plain.find('[data-testid="clarify-choice-summary"]').exists()).toBe(true)
    expect(plain.get('[data-testid="clarify-choice-answer"]').text()).toContain('标题区')
    const chip = plain.get('[data-chip-kind="field"]')
    expect(chip.text()).toContain('#title')
    expect(chip.attributes('title')).toContain('标题批注')
  })

  it('reports a dead drawer token so the host can drop it', async () => {
    mocks.preview.mockResolvedValue({ status: 'invalid' })
    const w = mountView('zh-CN', { embedToken: drawerToken })
    await flushPromises()
    expect(w.emitted('status')?.at(-1)).toEqual(['invalid'])
  })
})

describe('embedded Chat page candidate mode', () => {
  const token = `gse_${'ad'.repeat(16)}`
  async function setup(options: { enabled?: boolean; permission?: string; sessions?: unknown[] } = {}) {
    mocks.preview.mockResolvedValue({
      status: 'active', kind: 'review', nodeType: 'agent', interaction: 'clarify', reactSessionAlive: true,
      permissionPreset: options.permission || 'full', actions: { reply: 'reply' },
      turns: [{ role: 'agent', text: 'Preview ready' }],
    })
    mocks.liveSessions.mockResolvedValue({ status: 'active', enabled: options.enabled !== false, sessions: options.sessions || [] })
    const requestPageContext = vi.fn().mockResolvedValue({ url: 'http://preview.test/settings?tab=layout' })
    const wrapper = mountView('zh-CN', { embedToken: token, requestPageContext })
    await flushPromises()
    const vm = wrapper.vm as unknown as { loadLiveSessions: () => Promise<unknown>; setLiveView: (sid: string, view: unknown) => void }
    await vm.loadLiveSessions()
    await flushPromises()
    const menu = wrapper.find('[data-testid="page-collaboration-toggle"]')
    if (menu.exists()) {
      await menu.trigger('click')
      await flushPromises()
    }
    return { wrapper, vm, requestPageContext }
  }

  it.skipIf(withoutReference)('defaults off and normal Chat uses the original request shape', async () => {
    const { wrapper, requestPageContext } = await setup()
    expect(wrapper.get('[data-testid="live-candidate-mode"]').attributes('aria-checked')).toBe('false')
    await wrapper.get('[data-testid="clarify-input"]').setValue('change the heading')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(mocks.reply).toHaveBeenCalledWith(expect.objectContaining({ text: 'change the heading', liveCtx: null }))
    expect(mocks.reply.mock.calls[0][0]).not.toHaveProperty('live')
    expect(requestPageContext).not.toHaveBeenCalled()
  })

  it.skipIf(withoutReference)('routes slash commands to chat when page candidate mode is enabled', async () => {
    const { wrapper, vm, requestPageContext } = await setup({ sessions: [{ sid: 'active-1', mode: 'replace', state: 'ready', variants: [{ n: 1 }] }] })
    vm.setLiveView('active-1', { current: 1, mode: 'inplace', params: {} })
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    await wrapper.get('[data-testid="clarify-input"]').setValue('/compact')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(mocks.reply).toHaveBeenCalledWith(expect.objectContaining({ text: '/compact', liveCtx: null }))
    expect(mocks.reply.mock.calls[0][0]).not.toHaveProperty('live')
    expect(requestPageContext).not.toHaveBeenCalled()
  })

  it.skipIf(withoutReference)('generates three page candidates with the current preview URL, attachments and annotations', async () => {
    const { wrapper, requestPageContext } = await setup()
    mocks.reply.mockImplementation(async (request) => ({ status: 'accepted', live: { sid: request.live.sid, mode: 'replace', state: 'generating' } }))
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    const chat = wrapper.findComponent(ClarifyChat)
    await chat.vm.$emit('update:attachments', [{ data: 'aGVsbG8=', mimeType: 'image/png', name: 'reference.png' }])
    await chat.vm.$emit('update:annotations', [{ selector: '#title', label: 'Heading', note: 'Keep content' }])
    await wrapper.get('[data-testid="clarify-input"]').setValue('give me three page designs')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(requestPageContext).toHaveBeenCalledOnce()
    expect(mocks.reply.mock.calls[0][0]).toMatchObject({
      token, text: 'give me three page designs',
      live: { op: 'generate', scope: 'page', count: 3, prompt: 'give me three page designs', url: 'http://preview.test/settings?tab=layout' },
      images: [{ name: 'reference.png' }], annotations: [{ selector: '#title', note: 'Keep content' }],
    })
    expect(mocks.reply.mock.calls[0][0].live.sid).toMatch(/^[a-f0-9]{32}$/)
    expect(mocks.reply.mock.calls[0][0]).not.toHaveProperty('liveCtx')
    expect(wrapper.emitted('live-session')?.at(-1)?.[0]).toMatchObject({ state: 'generating' })
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('')
  })

  it.skipIf(withoutReference)('keeps the displayed candidate and frozen parameter context instead of creating another session', async () => {
    const { wrapper, vm, requestPageContext } = await setup({ sessions: [{ sid: 'active-1', mode: 'replace', state: 'ready', variants: [{ n: 1 }, { n: 2 }] }] })
    vm.setLiveView('active-1', { current: 2, mode: 'inplace', params: { gap: '32px' } })
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    await wrapper.get('[data-testid="clarify-input"]').setValue('就用这个')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(mocks.reply.mock.calls[0][0]).toMatchObject({ text: '就用这个', liveCtx: { sid: 'active-1', current: 2, params: { gap: '32px' } } })
    expect(mocks.reply.mock.calls[0][0]).not.toHaveProperty('live')
    expect(requestPageContext).not.toHaveBeenCalled()
  })

  for (const state of ['generating', 'refining', 'accepting', 'discarding']) {
    it.skipIf(withoutReference)(`retains the draft while an existing ${state} session is busy`, async () => {
      const { wrapper } = await setup({ sessions: [{ sid: 'existing', mode: 'replace', state }] })
      await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
      await wrapper.get('[data-testid="clarify-input"]').setValue('new requirement')
      await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
      await flushPromises()
      expect(mocks.reply).not.toHaveBeenCalled()
      expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('new requirement')
      expect(wrapper.text()).toContain('候选正在处理中')
    })
  }

  for (const state of ['ready', 'failed']) {
    it.skipIf(withoutReference)(`replaces an existing ${state} session when the original is displayed`, async () => {
      const { wrapper, vm } = await setup({ sessions: [{ sid: 'existing', mode: 'replace', state, variants: [{ n: 1 }, { n: 2 }, { n: 3 }] }] })
      vm.setLiveView('existing', { current: 0, mode: 'inplace', original: true })
      mocks.reply.mockImplementation(async (request) => ({ status: 'accepted', live: { sid: request.live.sid, mode: 'replace', state: 'generating' } }))
      await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
      await wrapper.get('[data-testid="clarify-input"]').setValue('new requirement')
      await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
      await flushPromises()
      expect(mocks.reply.mock.calls[0][0]).toMatchObject({ live: { op: 'generate', scope: 'page', prompt: 'new requirement', replace: true } })
      expect(mocks.reply.mock.calls[0][0].live.sid).not.toBe('existing')
      expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('')
    })
  }

  it.skipIf(withoutReference)('does not mark a first page generate as a replacement', async () => {
    const { wrapper } = await setup({ sessions: [{ sid: 'old', mode: 'replace', state: 'accepted' }] })
    mocks.reply.mockImplementation(async (request) => ({ status: 'accepted', live: { sid: request.live.sid, mode: 'replace', state: 'generating' } }))
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    await wrapper.get('[data-testid="clarify-input"]').setValue('first request')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(mocks.reply.mock.calls[0][0].live).not.toHaveProperty('replace')
  })

  it.skipIf(withoutReference)('keeps a stable session ID and the draft after an uncertain HTTP failure', async () => {
    const { wrapper } = await setup()
    mocks.reply.mockRejectedValueOnce(new Error('connection lost'))
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    await wrapper.get('[data-testid="clarify-input"]').setValue('three alternatives')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    const firstSid = mocks.reply.mock.calls[0][0].live.sid
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('three alternatives')
    mocks.reply.mockImplementation(async (request) => ({ status: 'accepted', live: { sid: request.live.sid, state: 'generating', mode: 'replace' } }))
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(mocks.reply.mock.calls[1][0].live.sid).toBe(firstSid)
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('')
  })

  it.skipIf(withoutReference)('retains the draft for a 200 invalid response', async () => {
    const { wrapper } = await setup()
    mocks.reply.mockResolvedValue({ status: 'invalid' })
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    await wrapper.get('[data-testid="clarify-input"]').setValue('keep requirement')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(wrapper.emitted('status')?.at(-1)).toEqual(['active'])
    expect(wrapper.findComponent(ClarifyChat).props('draft')).toBe('keep requirement')
    expect(wrapper.emitted('live-session')).toBeUndefined()
  })

  it.skipIf(withoutReference)('retains the draft when accepted is missing the required session acknowledgement', async () => {
    const { wrapper } = await setup()
    mocks.reply.mockResolvedValue({ status: 'accepted' })
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    await wrapper.get('[data-testid="clarify-input"]').setValue('keep requirement')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(wrapper.findComponent(ClarifyChat).props('draft')).toBe('keep requirement')
    expect(wrapper.emitted('live-session')).toBeUndefined()
  })

  it('does not expose candidate mode to read-only or disabled previews', async () => {
    const readOnly = await setup({ permission: 'react_only' })
    expect(readOnly.wrapper.find('[data-testid="live-candidate-mode"]').exists()).toBe(false)
    const disabled = await setup({ enabled: false })
    expect(disabled.wrapper.find('[data-testid="live-candidate-mode"]').exists()).toBe(false)
  })

  it.skipIf(withoutReference)('retains overlong requirements and refuses unavailable preview controls', async () => {
    const { wrapper, requestPageContext } = await setup()
    await wrapper.get('[data-testid="live-candidate-mode"]').trigger('click')
    await wrapper.get('[data-testid="clarify-input"]').setValue('长'.repeat(2001))
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(mocks.reply).not.toHaveBeenCalled()
    expect(requestPageContext).not.toHaveBeenCalled()
    expect(wrapper.findComponent(ClarifyChat).props('draft')).toHaveLength(2001)
    requestPageContext.mockRejectedValueOnce(new Error('Preview Live controls are unavailable'))
    await wrapper.get('[data-testid="clarify-input"]').setValue('keep request')
    await wrapper.get('[data-testid="clarify-send-label"]').trigger('click')
    await flushPromises()
    expect(mocks.reply).not.toHaveBeenCalled()
    expect(wrapper.findComponent(ClarifyChat).props('draft')).toBe('keep request')
  })

  it.skipIf(withoutReference)('plan g1.1 g1.2 g2.1 g3.1: gear panel locale row switches preview chat copy and keeps the draft', async () => {
    await setLocale('en')
    mocks.preview.mockResolvedValue({
      status: 'active', kind: 'review', nodeType: 'agent', interaction: 'clarify', reactSessionAlive: true,
      permissionPreset: 'full', actions: { reply: 'reply' },
      turns: [{ role: 'agent', text: 'Preview ready' }],
    })
    mocks.liveSessions.mockResolvedValue({ status: 'active', enabled: true, sessions: [] })
    appI18n.global.setLocaleMessage('zh-CN', { ...common, ...pages, ...shell })
    appI18n.global.setLocaleMessage('en', { ...commonEn, ...pagesEn, ...shellEn })
    const wrapper = mount(PublicGateApprovalView, {
      props: { embedToken: token },
      global: { plugins: [appI18n], stubs: { Teleport: true } },
    })
    mounted.push(wrapper)
    await flushPromises()
    await (wrapper.vm as unknown as { loadLiveSessions: () => Promise<unknown> }).loadLiveSessions()
    await flushPromises()

    expect(wrapper.find('[data-testid="public-gate-lang-select"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="clarify-input"]').attributes('placeholder')).toContain('Describe the goal first')
    expect(wrapper.get('[data-testid="clarify-send-label"]').attributes('aria-label')).toBe('Send reply')

    await wrapper.get('[data-testid="page-collaboration-toggle"]').trigger('click')
    await flushPromises()
    const panel = wrapper.get('[data-testid="page-collaboration-controls"]')
    expect(panel.text()).toContain('Page collaboration')
    expect(panel.text()).toContain('Language')
    expect(panel.get('[data-testid="preview-chat-locale-en"]').attributes('aria-selected')).toBe('true')
    expect(panel.get('[data-testid="preview-chat-locale-zh"]').attributes('aria-selected')).toBe('false')
    expect(panel.get('[data-testid="live-candidate-mode"]').attributes('aria-checked')).toBe('false')

    await wrapper.get('[data-testid="clarify-input"]').setValue('keep this draft')
    const chat = wrapper.findComponent(ClarifyChat)
    await chat.vm.$emit('update:attachments', [{ data: 'aGVsbG8=', mimeType: 'image/png', name: 'reference.png' }])
    await flushPromises()
    expect(wrapper.find('[data-testid="clarify-draft-image-thumb"]').exists()).toBe(true)

    await panel.get('[data-testid="preview-chat-locale-zh"]').trigger('click')
    await flushPromises()
    expect(localStorage.getItem('grasp-locale')).toBe('zh-CN')
    expect(wrapper.get('[data-testid="clarify-input"]').attributes('placeholder')).toContain('请先描述目标')
    expect(wrapper.get('[data-testid="clarify-send-label"]').attributes('aria-label')).toBe('发送回复')
    expect(wrapper.get('[data-testid="page-collaboration-controls"]').text()).toContain('页面协作')
    expect(wrapper.get('[data-testid="preview-chat-locale-zh"]').attributes('aria-selected')).toBe('true')
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('keep this draft')
    expect(wrapper.find('[data-testid="clarify-draft-image-thumb"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="live-candidate-mode"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="page-collaboration-controls"]').exists()).toBe(true)

    await wrapper.get('[data-testid="preview-chat-locale-en"]').trigger('click')
    await flushPromises()
    expect(localStorage.getItem('grasp-locale')).toBe('en')
    expect(wrapper.get('[data-testid="clarify-input"]').attributes('placeholder')).toContain('Describe the goal first')
    expect(wrapper.get('[data-testid="clarify-send-label"]').attributes('aria-label')).toBe('Send reply')
    expect(wrapper.get('[data-testid="page-collaboration-controls"]').text()).toContain('Page collaboration')
    expect((wrapper.get('[data-testid="clarify-input"]').element as HTMLTextAreaElement).value).toBe('keep this draft')
    expect(wrapper.find('[data-testid="clarify-draft-image-thumb"]').exists()).toBe(true)
  })
})

describe('public approval page keeps its top-bar language select (plan g2)', () => {
  it('does not add the preview-chat locale row or move the header language control', async () => {
    window.location.hash = `#t=${'lg'.repeat(32)}`
    mocks.preview.mockResolvedValue({
      status: 'active',
      kind: 'review',
      nodeType: 'agent', interaction: 'clarify',
      reactSessionAlive: true,
      actions: { reply: 'reply' },
      turns: [],
    })
    const w = mountView('en')
    await flushPromises()
    expect(w.find('[data-testid="public-gate-chrome"]').exists()).toBe(true)
    expect(w.find('[data-testid="public-gate-lang-select"]').exists()).toBe(true)
    expect(w.find('[data-testid="preview-chat-locale"]').exists()).toBe(false)
    expect(w.find('[data-testid="page-collaboration-toggle"]').exists()).toBe(false)
  })
})

it('resets the public conversation panel for a new credential without exposing that credential in its scope', async () => {
  const firstToken = 'ab'.repeat(32)
  const secondToken = 'cd'.repeat(32)
  window.location.hash = `#t=${firstToken}`
  mocks.preview.mockResolvedValue({
    status: 'active', kind: 'review', remainingSec: 3600, nonce: 'n-scope', reactSessionAlive: true,
    productKind: 'structured', productName: 'research.json', actions: { confirm: 'confirm', reply: 'reply', cancel: 'cancel' },
    structured: { name: 'research.json', title: '摘要', doc: { title: '摘要' } }, turns: [],
  })
  const wrapper = mountView()
  await flushPromises()
  expect(wrapper.getComponent(ReviewShell).props('rememberArtifactPanel')).toBe(false)
  expect(readArtifactPanelOpen()).toBe(false)
  const firstScope = wrapper.getComponent(ReviewShell).props('scopeKey')
  await wrapper.get('[data-testid="conversation-panel-toggle"]').trigger('click')
  expect(wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-expanded')).toBe('true')
  expect(readArtifactPanelOpen()).toBe(false)
  writeArtifactPanelOpen(true)
  window.history.replaceState(null, '', `#t=${secondToken}`)
  window.dispatchEvent(new HashChangeEvent('hashchange'))
  await flushPromises()
  const secondScope = wrapper.getComponent(ReviewShell).props('scopeKey')
  expect(secondScope).not.toBe(firstScope)
  expect(`${firstScope} ${secondScope}`).not.toContain(firstToken)
  expect(`${firstScope} ${secondScope}`).not.toContain(secondToken)
  expect(wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-expanded')).toBe('false')
  expect(readArtifactPanelOpen()).toBe(true)
})
