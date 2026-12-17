// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { computed, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import type { SoloTurn } from '@/lib/solo/acpTurn'
import { emptyAgentTurn, turnsFromMessages } from '@/lib/solo/acpTurn'
import type { SoloMessage, SoloResources } from '@/lib/api/apiTypes'
import ReactArtifactStage from '@/components/run/ReactArtifactStage.vue'

const box = vi.hoisted(() => ({
  getResources: vi.fn<(id: string, signal: AbortSignal) => Promise<SoloResources>>(),
  turns: undefined as undefined | import('vue').Ref<SoloTurn[]>,
  session: undefined as undefined | import('vue').Ref<{
    id: string
    title: string
    agentName: string
    status: string
    artifactRunId: string
    projectId: string
    project?: { name?: string }
    repos: Array<{ position: number; projectId: string; name: string; repoUrl: string; repoDirName: string; branch: string }>
    initialModelId?: string
    currentModelId?: string
    currentModelSet?: boolean
    skills?: string[]
    reasoningEffort?: string
    reasoningEfforts?: string[]
  }>,
  status: undefined as undefined | import('vue').Ref<string>,
  phase: undefined as undefined | import('vue').Ref<string>,
  link: undefined as undefined | import('vue').Ref<string>,
  currentModelId: undefined as undefined | import('vue').Ref<string>,
  currentReasoningEffort: undefined as undefined | import('vue').Ref<string>,
  modelChangePending: undefined as undefined | import('vue').Ref<boolean>,
  setCurrentReasoningEffort: undefined as undefined | ReturnType<typeof vi.fn>,
  actionError: undefined as undefined | import('vue').Ref<string>,
  setCurrentModel: undefined as undefined | ReturnType<typeof vi.fn>,
  stop: vi.fn(async () => true),
  send: vi.fn(async (..._args: unknown[]) => true),
  resumeSoloSession: vi.fn(),
  load: vi.fn(),
  historyState: undefined as undefined | import('vue').Ref<string>,
  historySyncFailed: undefined as undefined | import('vue').Ref<boolean>,
  retryHistory: vi.fn(),
  busy: undefined as undefined | import('vue').Ref<boolean>,
  queued: undefined as undefined | import('vue').Ref<unknown[]>,
  sandboxPaused: undefined as undefined | import('vue').Ref<boolean>,
  sandboxWaking: undefined as undefined | import('vue').Ref<boolean>,
  wake: vi.fn<() => Promise<unknown>>(async () => undefined),
  hasOlder: undefined as undefined | import('vue').Ref<boolean>,
  loadOlder: vi.fn(async () => undefined),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
  RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
}))
vi.mock('@/lib/api/api', () => ({
  api: {
    getSoloResources: box.getResources,
    resumeSoloSession: (...args: unknown[]) => box.resumeSoloSession(...args),
    listAgents: vi.fn(async () => []),
    listModelConfigurations: vi.fn(async () => ({ items: [] })),
    listModelConnections: vi.fn(async () => ({ items: [] })),
    cliModels: vi.fn(async () => ({ models: [] })),
  },
}))
vi.mock('@/lib/solo/useSoloSessions', () => ({ useSoloSessions: () => ({ upsert: vi.fn(), remove: vi.fn(), refresh: vi.fn(async () => undefined) }) }))
vi.mock('@/lib/solo/useSoloChat', () => ({
  useSoloChat: () => ({
    session: box.session,
    turns: box.turns,
    queued: box.queued,
    displayQueued: ref([]),
    busy: box.busy,
    canCancel: ref(true),
    steerable: ref(false),
    sandboxPaused: box.sandboxPaused,
    sandboxWaking: box.sandboxWaking,
    wake: () => box.wake(),
    phase: box.phase,
    link: box.link,
    loading: ref(false),
    historyState: box.historyState,
    historySyncFailed: box.historySyncFailed,
    retryHistory: box.retryHistory,
    loadError: ref(''),
    actionError: box.actionError,
    status: box.status,
    closed: computed(() => box.status?.value === 'closed'),
    stopped: computed(() => box.status?.value === 'stopping' || box.status?.value === 'stopped'),
    canSend: computed(() => box.status?.value === 'starting' || box.status?.value === 'running'),
    currentModelId: box.currentModelId,
    currentReasoningEffort: box.currentReasoningEffort,
    modelChangePending: box.modelChangePending,
    setCurrentReasoningEffort: (...args: unknown[]) => box.setCurrentReasoningEffort?.(...args),
    load: box.load,
    stop: box.stop,
    send: (...args: unknown[]) => box.send(...args),
    setCurrentModel: (...args: unknown[]) => box.setCurrentModel?.(...args),
    removeQueued: vi.fn(),
    hasOlder: box.hasOlder,
    loadingOlder: ref(false),
    loadOlder: () => box.loadOlder(),
  }),
}))

import SoloSessionPane from './SoloSessionPane.vue'
import pages from '@/locales/zh-CN/pages.json'
import { resetCliCatalog } from '@/lib/agent/cliCatalog'
import { withoutWorkspaceChanges } from '@/test/plugins'

const turns = (box.turns = ref<SoloTurn[]>([]))
const sessionState = (box.session = ref<NonNullable<typeof box.session>['value']>({
  id: 's1',
  title: 'Solo',
  agentName: 'Coder',
  status: 'running',
  artifactRunId: '',
  projectId: '',
  project: undefined as { name?: string } | undefined,
  repos: [] as Array<{ position: number; projectId: string; name: string; repoUrl: string; repoDirName: string; branch: string }>,
}))
const statusState = (box.status = ref('running'))
const phaseState = (box.phase = ref(''))
const linkState = (box.link = ref('open'))
const historyState = (box.historyState = ref('ready'))
const historySyncFailed = (box.historySyncFailed = ref(false))
const currentModelId = (box.currentModelId = ref(''))
const currentReasoningEffort = (box.currentReasoningEffort = ref(''))
const modelChangePending = (box.modelChangePending = ref(false))
const setCurrentReasoningEffort = (box.setCurrentReasoningEffort = vi.fn(async () => true))
const actionError = (box.actionError = ref(''))
const setCurrentModel = (box.setCurrentModel = vi.fn(async () => true))
const busyState = (box.busy = ref(false))
const queuedState = (box.queued = ref<unknown[]>([]))
const sandboxPaused = (box.sandboxPaused = ref(false))
const sandboxWaking = (box.sandboxWaking = ref(false))
const hasOlder = (box.hasOlder = ref(false))

function mountPane(messages: object = {}, stubs: Record<string, unknown> = {}) {
  return mount(SoloSessionPane, {
    attachTo: document.body,
    props: { sessionId: 's1' },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': messages } })],
      stubs: {
        Icon: true,
        ReviewShell: { template: '<div><slot name="actions" /><slot name="stage" /><slot name="sidebar" /></div>' },
        ReactArtifactStage: true,
        AgentTimeline: true,
        SoloStartupCard: true,
        SoloLimitModal: true,
        AppModal: true,
        ChatImagePreviewModal: true,
        ...stubs,
      },
    },
  })
}

function turn(id: string, role: SoloTurn['role'], text: string): SoloTurn {
  const steps: SoloTurn['steps'] = role === 'agent' ? [{ kind: 'message', text }] : []
  return { id, role, text, tools: [], steps, plan: [], streaming: false }
}

describe('SoloSessionPane', () => {
  it.skipIf(withoutWorkspaceChanges)('keeps the workspace, sandbox, resource, and artifact controls in toolbar order', async () => {
    const previous = sessionState.value
    sessionState.value = {
      ...previous,
      repos: [{ position: 0, projectId: 'p1', name: 'Example', repoUrl: 'https://example.com/repo.git', repoDirName: 'repo', branch: 'main' }],
    }
    const wrapper = mountPane(pages, { ReviewShell: false })
    const toolbarIds = () => wrapper.get('.conversation-toolbar').findAll('button[data-testid]')
      .map(button => button.attributes('data-testid'))
      .filter(id => id !== 'conversation-mobile-nav')
    try {
      await flushPromises()
      expect(toolbarIds()).toEqual([
        'workspace-changes',
        'sandbox-info-toggle',
        'conversation-resource-toggle',
        'conversation-panel-toggle',
      ])
      sessionState.value = { ...sessionState.value, repos: [] }
      await flushPromises()
      expect(toolbarIds()).toEqual([
        'sandbox-info-toggle',
        'conversation-resource-toggle',
        'conversation-panel-toggle',
      ])
    } finally {
      wrapper.unmount()
      sessionState.value = previous
    }
  })

  it('offers a retry for failed history and removes the prompt after an empty result', async () => {
    historyState.value = 'loading'
    const wrapper = mountPane(pages)
    try {
      const transcript = wrapper.get('[data-testid="solo-transcript"]')
      expect(transcript.get('[role="status"]').text()).toBe('正在加载历史消息…')
      historyState.value = 'error'
      await flushPromises()
      const error = transcript.get('[role="alert"]')
      expect(error.text()).toContain('历史消息加载失败')
      await error.get('button').trigger('click')
      expect(box.retryHistory).toHaveBeenCalledOnce()
      historyState.value = 'ready'
      await flushPromises()
      expect(transcript.find('[role="alert"], [role="status"]').exists()).toBe(false)
      expect(transcript.attributes('aria-busy')).toBe('false')
    } finally {
      historyState.value = 'ready'
      wrapper.unmount()
    }
  })

  it('offers a retry beside the readable transcript when final sync fails', async () => {
    box.retryHistory.mockClear()
    historySyncFailed.value = true
    const wrapper = mountPane(pages)
    try {
      const error = wrapper.get('[data-testid="solo-history-sync-error"]')
      expect(error.text()).toContain('最新消息同步失败')
      expect(wrapper.get('[data-testid="solo-transcript"]').attributes('aria-busy')).toBe('false')
      await error.get('button').trigger('click')
      expect(box.retryHistory).toHaveBeenCalledOnce()
      historySyncFailed.value = false
      await flushPromises()
      expect(wrapper.find('[data-testid="solo-history-sync-error"]').exists()).toBe(false)
    } finally {
      historySyncFailed.value = false
      wrapper.unmount()
    }
  })

  it('loads older history from the top of the transcript', async () => {
    box.loadOlder.mockClear()
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      expect(wrapper.find('[data-testid="solo-load-older"]').exists()).toBe(false)
      hasOlder.value = true
      await flushPromises()
      const button = wrapper.get('[data-testid="solo-load-older"]')
      expect(button.text()).toBe('加载更早消息')
      await button.trigger('click')
      await flushPromises()
      expect(box.loadOlder).toHaveBeenCalledTimes(1)
    } finally {
      hasOlder.value = false
      wrapper.unmount()
    }
  })

  it('loads older history as the reader scrolls near the top', async () => {
    box.loadOlder.mockClear()
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const transcript = wrapper.get('[data-testid="solo-transcript"]')
      const el = transcript.element as HTMLElement
      Object.defineProperty(el, 'scrollHeight', { configurable: true, value: 5000 })
      Object.defineProperty(el, 'clientHeight', { configurable: true, value: 600 })
      const scrollTo = async (top: number) => {
        el.scrollTop = top
        await transcript.trigger('scroll')
        await flushPromises()
      }
      hasOlder.value = true
      await flushPromises()
      await scrollTo(4400)
      await scrollTo(2000)
      expect(box.loadOlder).not.toHaveBeenCalled()
      await scrollTo(300)
      expect(box.loadOlder).toHaveBeenCalledTimes(1)
      hasOlder.value = false
      await flushPromises()
      await scrollTo(100)
      expect(box.loadOlder).toHaveBeenCalledTimes(1)
    } finally {
      hasOlder.value = false
      wrapper.unmount()
    }
  })

  async function prepareComposerModel() {
    resetCliCatalog()
    const { api } = await import('@/lib/api/api')
    vi.mocked(api.listAgents).mockResolvedValueOnce([
      { name: 'Coder', acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'c1' } },
    ] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValueOnce({
      items: [{ id: 'c1', name: 'cfg', backend: 'cursor', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'k', modelId: 'primary' } }],
    })
    vi.mocked(api.cliModels).mockResolvedValueOnce({ models: [{ id: 'primary', name: 'Primary', vendor: 'cursor' }] } as never)
    currentModelId.value = 'primary'
  }

  it.each(['before', 'after', 'attachment', 'unchanged', 'session'])('protects the draft across a network error and late confirmation (%s)', async change => {
    await prepareComposerModel()
    let fail!: () => void
    let observer!: import('@/lib/solo/useSoloChat').SoloSendObserver
    box.send.mockImplementationOnce((...args) => new Promise<boolean>(resolve => {
      observer = args[4] as typeof observer
      fail = () => resolve(false)
    }))
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const input = wrapper.get<HTMLTextAreaElement>('[data-testid="solo-input"]')
      const draft = wrapper.getComponent({ name: 'ChatComposer' }).props('draft') as import('@/lib/chat/useChatComposerDraft').ChatComposerDraft
      await input.setValue('A')
      await input.trigger('keydown', { key: 'Enter' })
      expect(input.element.value).toBe('')
      const image = { mimeType: 'image/png', data: 'new-image', name: 'B.png' }
      if (change === 'before') await input.setValue('B')
      if (change === 'attachment') draft.attach.attachments.value = [image]
      if (change === 'session') await wrapper.setProps({ sessionId: 's2' })
      if (change !== 'session') observer.failed('A', 'offline', true)
      fail()
      await flushPromises()
      if (change === 'after' || change === 'unchanged') expect(input.element.value).toBe('A')
      if (change === 'after') await input.setValue('B')
      observer.confirmed('A')
      await flushPromises()
      expect(input.element.value).toBe(['before', 'after'].includes(change) ? 'B' : '')
      expect(draft.attach.attachments.value).toEqual(change === 'attachment' ? [image] : [])
    } finally {
      wrapper.unmount()
      currentModelId.value = ''
      resetCliCatalog()
    }
  })

  it('offers slash commands and lets the user add a task before sending a skill', async () => {
    await prepareComposerModel()
    sessionState.value = { ...sessionState.value, skills: ['review'] }
    box.send.mockClear()
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const input = wrapper.get<HTMLTextAreaElement>('[data-testid="solo-input"]')
      await input.trigger('focus')
      await input.setValue('/')
      const menu = wrapper.get('[data-testid="solo-commands"]')
      expect(menu.findAll('code')).toHaveLength(0)
      expect(menu.get('[aria-selected="true"]').attributes('data-command')).toBe('new')
      await input.trigger('keydown', { key: 'ArrowDown' })
      expect(menu.get('[aria-selected="true"]').attributes('data-command')).toBe('compact')
      await input.trigger('keydown', { key: 'ArrowUp' })
      await input.trigger('keydown', { key: 'Enter' })
      expect(input.element.value).toBe('/new')
      expect(box.send).not.toHaveBeenCalled()
      expect(wrapper.find('[data-testid="solo-commands"]').exists()).toBe(false)

      await input.setValue('/skill')
      await wrapper.get('[data-testid="solo-commands"] [role="option"]').trigger('click')
      expect(input.element.value).toBe('/skill ')
      await wrapper.get('[data-testid="solo-commands"] [role="option"]').trigger('click')
      await flushPromises()
      expect(input.element.value).toBe('/skill review ')
      await input.setValue('/skill review check the draft')
      await input.trigger('keydown', { key: 'Enter' })
      expect(box.send).toHaveBeenCalledWith('/skill review check the draft', [], [], [], expect.any(Object))
    } finally {
      wrapper.unmount()
      sessionState.value = { ...sessionState.value, skills: undefined }
      currentModelId.value = ''
      resetCliCatalog()
    }
  })

  it('uses recorded native and excerpt outcomes independently of later successful replies', async () => {
    const command = { id: 'c', sessionId: 's1', role: 'system', content: '/compact', status: 'context_compact', createdAt: '' } as const
    const rows = (state: string, mode = 'native') => turnsFromMessages([
      { ...command, events: [{ type: 'context_compaction', opId: 'c', mode, state, beforeTokens: 950, afterTokens: 420 }] },
      { ...command, id: 'a', role: 'assistant', content: 'next answer', status: 'ok' },
    ], () => '', 'Tool')
    turns.value = rows('completed')
    const wrapper = mountPane(pages)
    const notice = () => wrapper.get('[data-context-command="compact"]')
    try {
      expect(notice().get('[role="status"]').text()).toBe('上下文已压缩')
      await notice().get('button').trigger('click')
      expect(notice().text()).toContain('原会话')
      expect(notice().text()).toContain('950 → 420')
      for (const [state, message] of [
        ['running', '正在压缩上下文'], ['failed', '上下文压缩失败'], ['cancelled', '已停止压缩'],
        ['skipped', '暂无可压缩内容'], ['unknown', '压缩结果待确认'], ['unexpected', '压缩结果待确认'],
      ] as const) {
        turns.value = rows(state)
        await flushPromises()
        expect(notice().text()).toBe(message)
        expect(notice().find('button').exists()).toBe(false)
      }
      turns.value = rows('pending', 'excerpt')
      await flushPromises()
      expect(notice().text()).toBe('下一轮将使用精简上下文')
      turns.value = rows('applied', 'excerpt')
      await flushPromises()
      expect(notice().get('[role="status"]').text()).toBe('已使用历史摘录')
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })

  it('keeps compaction pending through queued sends, partial deliveries and interrupted replies', async () => {
    const command = { id: 'c', sessionId: 's1', role: 'system', content: '/compact', status: 'context_compact', createdAt: '' } as const
    const user = { ...command, id: 'u', role: 'user', content: 'continue', status: '' } as const
    const history = (status: SoloMessage['status']) => turnsFromMessages([
      command, user, { ...user, id: 'a', role: 'assistant', content: 'reply', status },
    ], () => '', 'Tool')
    turns.value = turnsFromMessages([command, user], () => '', 'Tool')
    const wrapper = mountPane(pages)
    const notice = () => wrapper.get('[data-context-command="compact"]')
    try {
      expect(notice().text()).toBe('下一轮将使用精简上下文')
      turns.value.push(emptyAgentTurn('live:u', true))
      await flushPromises()
      expect(notice().text()).toBe('下一轮将使用精简上下文')
      turns.value.at(-1)!.steps.push({ kind: 'message', text: 'reply' })
      await flushPromises()
      expect(notice().text()).toBe('本轮使用精简上下文')
      turns.value.at(-1)!.streaming = false
      await flushPromises()
      expect(notice().text()).toBe('本轮使用精简上下文')
      for (const status of ['', 'stopped', 'failed'] as const) {
        turns.value = history(status)
        await flushPromises()
        expect(notice().text()).toBe('下一轮将使用精简上下文')
        expect(notice().find('button').exists()).toBe(false)
      }
      turns.value.push(turn('u:retry', 'user', 'retry'), { ...turn('a:ok', 'agent', 'ok'), finalized: true })
      await flushPromises()
      expect(notice().get('[role="status"]').text()).toBe('上下文已压缩')
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })

  it('only applies the latest context command when replaying history', () => {
    const compact = { ...turn('c1', 'system', '/compact'), contextCommand: 'compact' } as const
    turns.value = [
      compact, { ...compact, id: 'c2' },
      { ...turn('new', 'system', '/new'), contextCommand: 'new' },
      turn('u:1', 'user', 'hello'), { ...turn('a:1', 'agent', 'hi'), finalized: true },
    ]
    const wrapper = mountPane(pages)
    try {
      expect(wrapper.findAll('[data-context-command="compact"]').map(row => row.text()))
        .toEqual(['压缩请求已被后续命令替换', '压缩请求已被后续命令替换'])
      expect(wrapper.get('[data-context-command="new"]').text()).toContain('新对话已开始')
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })

  it('shows the question card only on the latest reply and sends the choice as a message', async () => {
    const question = { id: 'q1', prompt: '用哪个?', options: [{ id: 'a', label: 'A', recommended: true }, { id: 'b', label: 'B' }] }
    const earlier = { ...turn('a:a0', 'agent', 'old'), questions: [question] }
    const latest = { ...turn('a:a1', 'agent', 'pick'), questions: [question] }
    turns.value = [turn('u:u0', 'user', 'hi'), earlier, turn('u:u1', 'user', 'again'), latest,
      { ...turn('s:compact', 'system', '/compact'), contextCommand: 'compact' }]
    box.send.mockClear()
    resetCliCatalog()
    const { api } = await import('@/lib/api/api')
    vi.mocked(api.listAgents).mockResolvedValueOnce([
      { name: 'Coder', acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'c1' } },
    ] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValueOnce({
      items: [{ id: 'c1', name: 'cfg', backend: 'cursor', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'k', modelId: 'primary' } }],
    })
    vi.mocked(api.cliModels).mockResolvedValueOnce({ models: [{ id: 'primary', name: 'Primary', vendor: 'cursor' }] } as never)
    currentModelId.value = 'primary'
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      expect(wrapper.findAll('[data-testid="solo-ask-card"]')).toHaveLength(1)
      expect(wrapper.get('[data-testid="clarify-submit-choices"]').attributes('disabled')).toBeUndefined()
      await wrapper.get('[data-testid="clarify-submit-choices"]').trigger('click')
      expect(box.send).toHaveBeenCalledWith('我的选择:\n- 用哪个? → A')
      turns.value = [...turns.value, turn('u:u2', 'user', '我的选择:\n- 用哪个? → A')]
      await flushPromises()
      expect(wrapper.find('[data-testid="solo-ask-card"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      turns.value = []
      currentModelId.value = ''
      resetCliCatalog()
    }
  })

  it('enlarges the selected option demo in the page window and closes it without changing the choice', async () => {
    const question = {
      id: 'q1',
      prompt: '选哪个版式?',
      options: [
        { id: 'a', label: '便当格', recommended: true, demoHtml: '<!doctype html><p>A</p>' },
        { id: 'b', label: '杂志封面', demoHtml: '<!doctype html><p>B</p>' },
      ],
    }
    turns.value = [turn('u:u0', 'user', 'hi'), { ...turn('a:a1', 'agent', 'pick'), questions: [question] }]
    const wrapper = mountPane(pages, { HtmlPreview: { props: ['html'], template: '<iframe :srcdoc="html" />' } })
    const windowEl = () => document.body.querySelector('[data-testid="clarify-demo-window"]')
    try {
      await flushPromises()
      expect(windowEl()).toBeNull()
      await wrapper.get('[data-testid="clarify-demo-enlarge"]').trigger('click')
      await flushPromises()
      expect(windowEl()?.textContent).toContain('便当格')
      expect(windowEl()?.querySelector('[data-testid="clarify-demo-window-titlebar"]')).toBeTruthy()
      ;(windowEl()!.querySelector('[data-testid="clarify-demo-window-close"]') as HTMLButtonElement).click()
      await flushPromises()
      expect(windowEl()).toBeNull()

      await wrapper.get('[data-testid="clarify-demo-enlarge"]').trigger('click')
      await flushPromises()
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
      await flushPromises()
      expect(windowEl()).toBeNull()
      expect(wrapper.get('[data-testid="clarify-inline-demos"]').text()).toContain('便当格')
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })

  it('passes only the current sandbox generation’s preview resources to the stage', async () => {
    const initial = sessionState.value
    let finishOld!: (value: SoloResources) => void
    const oldRequest = new Promise<SoloResources>((resolve) => { finishOld = resolve })
    const port = { runId: 'solo-new', nodeId: 'solo', kind: 'port', port: 8899, proxyUrl: '/preview/new/', healthy: true }
    box.getResources
      .mockReturnValueOnce(oldRequest)
      .mockResolvedValueOnce({ runId: 'solo-new', artifacts: [], previewArtifact: 'demo.html', preview: port })
    sessionState.value = { ...initial, artifactRunId: 'solo-old' }
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      sessionState.value = { ...initial, artifactRunId: 'solo-new' }
      await flushPromises()
      finishOld({ runId: 'solo-old', artifacts: [], previewArtifact: 'old.html', preview: null })
      await flushPromises()
      expect(box.getResources.mock.calls[0]?.[1].aborted).toBe(true)
      const stage = wrapper.getComponent(ReactArtifactStage)
      expect(stage.props('nodeId')).toBe('solo')
      expect(stage.props('previewArtifact')).toBe('demo.html')
      expect(stage.props('registeredPreview')).toEqual(port)
    } finally {
      wrapper.unmount()
      sessionState.value = initial
      box.getResources.mockReset()
    }
  })

  it('leaves a running empty transcript blank with the composer available', async () => {
    turns.value = []
    statusState.value = 'running'
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(wrapper.get('[data-testid="solo-transcript"]').text()).toBe('')
    expect(wrapper.find('.solo-empty').exists()).toBe(false)
    expect(wrapper.find('textarea').exists()).toBe(true)
    expect(wrapper.find('[data-testid="solo-model-switch-notice"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it.each(['failed', 'refusal'])('shows a fallback for a history reply that ended with %s but was saved as ok', async (stopReason) => {
    turns.value = turnsFromMessages([{
      id: 'failed', sessionId: 's1', role: 'assistant', content: '', status: 'ok', createdAt: '',
      events: [{ data: { type: 'prompt_done', stopReason } }],
    }], () => '', 'Tool')
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      expect(wrapper.text()).toContain('本轮执行失败')
      expect(wrapper.find('[data-testid="solo-agent-activity"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('switches the preparation cue to processing when output arrives, even before the phase catches up', async () => {
    turns.value = [{ ...turn('live', 'agent', ''), steps: [], streaming: true }]
    phaseState.value = 'preparing'
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const activity = () => wrapper.get('[data-testid="solo-agent-activity"]')
      expect(activity().attributes('role')).toBe('status')
      expect(activity().text()).toBe('等待沙箱就绪…')
      expect(activity().find('[data-testid="thinking-lamp"]').exists()).toBe(true)

      turns.value[0]!.tools.push({ id: 't1', title: 'Shell', status: 'completed' })
      turns.value[0]!.steps.push({ kind: 'tool', tool: 0 })
      await flushPromises()
      expect(activity().get('[data-testid="thinking-sheen"]').text()).toBe('Agent 正在处理')
    } finally {
      wrapper.unmount()
      phaseState.value = ''
    }
  })

  it.each(['completed', 'stopped', 'error'] as const)('keeps turn activity through completed tools and later output until the turn is %s', async (ending) => {
    const history = turn('history', 'agent', '上一轮已完成')
    turns.value = [history, {
      ...turn('live', 'agent', ''),
      tools: [{ id: 't1', title: 'Shell', status: 'completed' }],
      steps: [{ kind: 'tool', tool: 0 }],
      streaming: true,
    }]
    phaseState.value = 'running'
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const expectActive = () => {
        const cues = wrapper.findAll('[data-testid="solo-agent-activity"]')
        expect(cues).toHaveLength(1)
        expect(cues[0]!.get('[data-testid="thinking-sheen"]').text()).toBe('Agent 正在处理')
        expect(cues[0]!.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
      }
      // A completed tool may be the last event for a long time while the turn runs.
      expectActive()
      const live = turns.value[1]!
      live.steps.push({ kind: 'thought', text: '继续检查' })
      await flushPromises()
      expectActive()
      live.text = '已经找到原因，继续验证。'
      live.steps.push({ kind: 'message', text: live.text })
      await flushPromises()
      expectActive()
      live.tools.push({ id: 't2', title: 'Read', status: 'running' })
      live.steps.push({ kind: 'tool', tool: 1 })
      await flushPromises()
      expectActive()
      live.tools[1]!.status = 'completed'
      await flushPromises()
      expectActive()

      live.streaming = false
      if (ending === 'stopped') live.status = 'stopped'
      if (ending === 'error') live.error = '执行失败'
      await flushPromises()
      expect(wrapper.find('[data-testid="solo-agent-activity"]').exists()).toBe(false)
      if (ending === 'stopped') expect(wrapper.text()).toContain('已停止')
      if (ending === 'error') expect(wrapper.text()).toContain('执行失败')
    } finally {
      wrapper.unmount()
      phaseState.value = ''
    }
  })

  it('renders the message rail with one mark per user turn', async () => {
    turns.value = [
      turn('u1', 'user', '修一下登录'),
      turn('a1', 'agent', '已修复'),
      turn('s1', 'system', '已重启'),
      turn('u2', 'user', '再加个测试'),
      turn('a2', 'agent', '已添加'),
    ]
    const wrapper = mountPane()
    await flushPromises()

    expect(wrapper.find('[data-testid="chat-message-rail"]').exists()).toBe(true)
    const marks = wrapper.findAll('[data-testid="chat-message-rail-mark"]')
    expect(marks).toHaveLength(2)
    expect(marks.map(mark => mark.attributes('data-message-id'))).toEqual(['u1', 'u2'])
    expect(wrapper.findAll('[data-chat-message-id]').map(el => el.attributes('data-chat-message-id'))).toEqual(['u1', 'u2'])
    wrapper.unmount()
  })

  it('lists every repository edit link on a sandbox error without an environment toggle', async () => {
    turns.value = []
    statusState.value = 'error'
    sessionState.value = {
      id: 's1',
      title: 'Solo',
      agentName: 'Coder',
      status: 'error',
      artifactRunId: '',
      projectId: '',
      repos: [
        { position: 0, projectId: 'web', name: 'webapp', repoUrl: 'https://github.com/acme/webapp.git', repoDirName: 'webapp', branch: 'main' },
        { position: 1, projectId: 'api', name: 'api', repoUrl: 'https://github.com/acme/api.git', repoDirName: 'api', branch: 'main' },
      ],
    }
    const wrapper = mountPane(pages)
    await flushPromises()

    expect(wrapper.find('[data-testid="solo-env-toggle"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('会话环境')

    const links = wrapper.findAll('[data-testid^="solo-error-edit-"]')
    expect(links.map((link) => link.attributes('href'))).toEqual([
      '/settings/projects?edit=web',
      '/settings/projects?edit=api',
    ])
    expect(links[0]?.text()).toContain('修改 webapp')
    expect(links[1]?.text()).toContain('修改 api')
    wrapper.unmount()
    statusState.value = 'running'
  })

  it('keeps the environment toggle absent while starting, running, closed, or reconnecting', async () => {
    turns.value = []
    const cases = [
      { status: 'starting', link: 'open', banner: false },
      { status: 'running', link: 'open', banner: false },
      { status: 'closed', link: 'open', banner: false },
      { status: 'running', link: 'reconnecting', banner: true },
    ]
    for (const item of cases) {
      statusState.value = item.status
      linkState.value = item.link
      sessionState.value = {
        ...sessionState.value,
        status: item.status,
      }
      const wrapper = mountPane(pages)
      await flushPromises()
      expect(wrapper.find('[data-testid="solo-env-toggle"]').exists()).toBe(false)
      expect(wrapper.text()).not.toContain('会话环境')
      if (item.banner) expect(wrapper.text()).toContain('连接已断开，正在重连…')
      else expect(wrapper.text()).not.toContain('连接已断开，正在重连…')
      wrapper.unmount()
    }
    statusState.value = 'running'
    linkState.value = 'open'
  })

  it('places the model selector to the right of the attachment button', async () => {
    turns.value = []
    statusState.value = 'running'
    currentModelId.value = ''
    const wrapper = mountPane(pages)
    await flushPromises()

    const toolbar = wrapper.get('.chat-toolbar')
    const plus = toolbar.get('[aria-label="添加附件"]')
    const select = toolbar.get('[data-testid="solo-model-select"]')
    expect(plus.element.compareDocumentPosition(select.element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(wrapper.find('[data-testid="solo-model-switch-notice"]').exists()).toBe(false)
    expect(select.text()).toContain('当前 Agent 还没有可用模型')
    expect(select.get('button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('shows the real model name instead of the configuration name and uses only the active session effort capabilities', async () => {
    resetCliCatalog()
    const { api } = await import('@/lib/api/api')
    vi.mocked(api.listAgents).mockResolvedValueOnce([{ name: 'Coder', acpBackend: 'deepseek_harness', modelBinding: { kind: 'configuration', configurationId: 'kimi-config' } }] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValueOnce({ items: [{
      id: 'kimi-config', name: 'TokenHub', backend: 'deepseek_harness', state: 'active', revision: 1,
      binding: { kind: 'connection', connectionId: 'kimi-service', modelId: 'kimi-k3.1-pro' },
    }] })
    vi.mocked(api.listModelConnections).mockResolvedValueOnce({ items: [{
      id: 'kimi-service', name: 'TokenHub API', providerId: 'tokenhub', protocol: 'openai-chat-completions', baseUrl: 'https://api.example.test/v1', credentialId: 'key', auth: { scheme: 'bearer' }, state: 'active', revision: 1,
      models: [{ id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro', source: 'manual', reasoningEfforts: ['low', 'high', 'ultra'] }],
    }] })
    currentModelId.value = ''
    currentReasoningEffort.value = 'high'
    modelChangePending.value = false
    sessionState.value = { ...sessionState.value, reasoningEffort: 'high', reasoningEfforts: ['low', 'high'] }
    setCurrentReasoningEffort.mockClear()
    setCurrentModel.mockClear()
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(wrapper.get('[data-testid="solo-model-select-trigger"]').text()).toContain('Kimi K3.1 Pro')
    expect(wrapper.get('[data-testid="solo-model-select-trigger"]').text()).not.toContain('TokenHub')
    expect(wrapper.get('[data-testid="solo-model-select-trigger"]').text()).not.toContain('kimi-k3.1-pro')
    expect(wrapper.get('[data-testid="solo-model-select-trigger"] [data-vendor-mark="kimi"] img').exists()).toBe(true)
    expect(wrapper.find('[data-testid="solo-model-select-trigger"] [data-vendor-mark="deepseek_harness"]').exists()).toBe(false)
    await wrapper.get('[data-testid="solo-model-select-trigger"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="solo-effort-panel"]')).not.toBeNull()
    expect(document.activeElement).toBe(document.querySelector('[data-testid="solo-effort-slider"]'))
    ;(document.querySelector('[data-testid="solo-effort-back"]') as HTMLButtonElement).click()
    await flushPromises()
    const modelOption = document.querySelector('[data-testid="solo-model-option-kimi-k3.1-pro"]')
    expect(modelOption?.textContent).toContain('Kimi')
    expect(modelOption?.textContent).not.toContain('kimi-k3.1-pro')
    expect(modelOption?.querySelector('[data-vendor-mark="kimi"] img')).not.toBeNull()
    ;(document.querySelector('[data-testid="solo-effort-open"]') as HTMLButtonElement).click()
    await flushPromises()
    const slider = document.querySelector<HTMLInputElement>('[data-testid="solo-effort-slider"]')!
    expect(slider.max).toBe('1')
    expect(slider.value).toBe('1')
    expect(document.activeElement).toBe(slider)
    slider.value = '0'
    slider.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()
    expect(setCurrentReasoningEffort).toHaveBeenCalledWith('low')
    currentReasoningEffort.value = 'low'
    await flushPromises()
    ;(document.querySelector('[data-testid="solo-effort-reset"]') as HTMLButtonElement).click()
    await flushPromises()
    expect(setCurrentReasoningEffort).toHaveBeenLastCalledWith('high')
    expect(setCurrentModel).not.toHaveBeenCalled()
    // A model write must not expose the previous model's levels on its target.
    modelChangePending.value = true
    await flushPromises()
    expect(wrapper.find('[data-testid="solo-model-effort-label"]').exists()).toBe(false)
    expect(document.querySelector('[data-testid="solo-effort-panel"]')).toBeNull()
    wrapper.unmount()
    sessionState.value = { ...sessionState.value, reasoningEffort: undefined, reasoningEfforts: undefined }
    currentReasoningEffort.value = ''
    modelChangePending.value = false
    resetCliCatalog()
  })

  it('confirms before backing up and stopping a running environment', async () => {
    turns.value = []
    statusState.value = 'running'
    box.stop.mockClear()
    const wrapper = mountPane(pages, {
      AppModal: { props: ['open'], template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="solo-stop-modal"]').exists()).toBe(false)
    await wrapper.get('[data-testid="solo-stop-sandbox"]').trigger('click')
    expect(wrapper.text()).toContain('保存失败会保留原沙箱')
    await wrapper.get('[data-testid="solo-stop-confirm"]').trigger('click')
    await flushPromises()
    expect(box.stop).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[data-testid="solo-stop-modal"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('turns the stop button into resume while the platform paused the sandbox', async () => {
    turns.value = []
    statusState.value = 'running'
    sandboxPaused.value = true
    busyState.value = true
    queuedState.value = [{ id: 'q1' }]
    box.wake.mockReset()
    let finish: (row: unknown) => void = () => undefined
    box.wake.mockImplementation(() => {
      sandboxWaking.value = true
      return new Promise((resolve) => { finish = resolve }).finally(() => { sandboxWaking.value = false })
    })
    const wrapper = mountPane(pages, {
      AppModal: { props: ['open'], template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="solo-stop-sandbox"]').exists()).toBe(false)
    expect(wrapper.find('.solo-banner').exists()).toBe(false)
    const wake = wrapper.get('[data-testid="solo-wake-sandbox"]')
    expect(wake.classes()).toContain('solo-stop-env')
    expect(wake.text()).toContain(pages.pages.solo.wake.action)
    expect(wake.attributes('title')).toBe(pages.pages.solo.wake.hint)
    // Busy turns and queued messages do not block resuming.
    expect(wake.attributes('disabled')).toBeUndefined()
    expect(wrapper.find('textarea').attributes('disabled')).toBeUndefined()
    await wake.trigger('click')
    expect(box.wake).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[data-testid="solo-stop-modal"]').exists()).toBe(false)
    const waking = wrapper.get('[data-testid="solo-wake-sandbox"]')
    expect(waking.text()).toContain(pages.pages.solo.wake.waking)
    expect(waking.attributes('disabled')).toBeDefined()
    finish(sessionState.value)
    sandboxPaused.value = false
    await flushPromises()
    expect(wrapper.find('[data-testid="solo-wake-sandbox"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="solo-stop-sandbox"]').text()).toContain(pages.pages.solo.stop.action)
    wrapper.unmount()
    busyState.value = false
    queuedState.value = []
  })

  it('shows a pending snapshot as saving and lets the original session retry', async () => {
    turns.value = []
    statusState.value = 'running'
    sandboxPaused.value = true
    actionError.value = ''
    box.wake.mockReset()
    box.wake.mockRejectedValueOnce(Object.assign(new Error('pending'), { code: 'pause_pending' }))
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      await wrapper.get('[data-testid="solo-wake-sandbox"]').trigger('click')
      await flushPromises()
      expect(wrapper.text()).toContain(pages.pages.solo.pausedStage.saving)
      expect(wrapper.find('[role="alert"]').exists()).toBe(false)

      box.wake.mockImplementationOnce(async () => {
        sandboxPaused.value = false
        return sessionState.value
      })
      await wrapper.get('[data-testid="solo-wake-sandbox"]').trigger('click')
      await flushPromises()
      expect(box.wake).toHaveBeenCalledTimes(2)
      expect(wrapper.text()).not.toContain(pages.pages.solo.pausedStage.saving)
    } finally {
      wrapper.unmount()
      sandboxPaused.value = false
    }
  })

  it('shows resume failures in the composer error line and opens the limit modal', async () => {
    turns.value = []
    statusState.value = 'running'
    sandboxPaused.value = true
    actionError.value = ''
    box.wake.mockReset()
    box.wake.mockRejectedValueOnce(Object.assign(new Error('沙箱恢复失败，工作区已保留，请重试：gateway down'), { code: 'wake_failed' }))
    const wrapper = mountPane(pages, {
      SoloLimitModal: { props: ['open'], template: '<div v-if="open" data-testid="solo-limit-open" />' },
    })
    await flushPromises()
    await wrapper.get('[data-testid="solo-wake-sandbox"]').trigger('click')
    await flushPromises()
    expect(actionError.value).toContain('gateway down')
    expect(wrapper.get('[role="alert"]').text()).toContain('gateway down')
    expect(wrapper.get('[data-testid="solo-wake-sandbox"]').text()).toContain(pages.pages.solo.wake.action)

    box.wake.mockRejectedValueOnce(Object.assign(new Error('limit'), { code: 'sandbox_limit' }))
    await wrapper.get('[data-testid="solo-wake-sandbox"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="solo-limit-open"]').exists()).toBe(true)
    wrapper.unmount()
    actionError.value = ''
    sandboxPaused.value = false
  })

  it('passes the paused state to the stage and resumes from it', async () => {
    turns.value = []
    statusState.value = 'running'
    sandboxPaused.value = true
    sandboxWaking.value = true
    box.wake.mockReset()
    box.wake.mockResolvedValue(undefined)
    const wrapper = mountPane(pages)
    await flushPromises()
    const stage = wrapper.findComponent(ReactArtifactStage)
    expect(stage.props('sandboxPaused')).toBe(true)
    expect(stage.props('sandboxWaking')).toBe(true)
    sandboxWaking.value = false
    stage.vm.$emit('resume')
    await flushPromises()
    expect(box.wake).toHaveBeenCalledTimes(1)
    wrapper.unmount()
    sandboxPaused.value = false
  })

  it('shows the stopped bar with the backup summary and resumes the session', async () => {
    turns.value = []
    const initial = sessionState.value
    statusState.value = 'stopping'
    const stopping = mountPane(pages)
    await flushPromises()
    expect(stopping.get('[data-testid="solo-stopped-bar"]').text()).toContain(pages.pages.solo.stoppedBar.stopping)
    expect(stopping.find('[data-testid="solo-resume"]').exists()).toBe(false)
    expect(stopping.find('[data-testid="solo-model-select"]').exists()).toBe(false)
    stopping.unmount()

    statusState.value = 'stopped'
    sessionState.value = { ...initial, status: 'stopped', backupAt: new Date().toISOString(), backupSize: 3 * 1024 * 1024 } as typeof initial
    box.resumeSoloSession.mockResolvedValueOnce({ ...initial, status: 'starting' })
    box.load.mockClear()
    const stopped = mountPane(pages)
    await flushPromises()
    expect(stopped.get('[data-testid="solo-stopped-bar"]').text()).toContain('3.0 MiB')
    await stopped.get('[data-testid="solo-resume"]').trigger('click')
    await flushPromises()
    expect(box.resumeSoloSession).toHaveBeenCalledWith('s1')
    expect(box.load).toHaveBeenCalled()
    stopped.unmount()

    sessionState.value = { ...initial, status: 'stopped', error: '恢复失败，工作区备份仍保留，可重试：boom' } as typeof initial
    box.resumeSoloSession.mockRejectedValueOnce(new Error('nope'))
    const failed = mountPane(pages)
    await flushPromises()
    expect(failed.get('[data-testid="solo-stopped-error"]').text()).toContain('boom')
    await failed.get('[data-testid="solo-resume"]').trigger('click')
    await flushPromises()
    expect(actionError.value).not.toBe('')
    failed.unmount()
    actionError.value = ''
    sessionState.value = initial
    statusState.value = 'running'
  })

  it('restores the latest recovery point without asking for a version', async () => {
    turns.value = []
    const initial = sessionState.value
    statusState.value = 'stopped'
    sessionState.value = { ...initial, status: 'stopped' } as typeof initial
    box.resumeSoloSession.mockResolvedValue({ ...initial, status: 'starting' })
    box.resumeSoloSession.mockClear()
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(wrapper.find('[data-testid="solo-backup-select"]').exists()).toBe(false)
    await wrapper.get('[data-testid="solo-resume"]').trigger('click')
    await flushPromises()
    expect(box.resumeSoloSession).toHaveBeenLastCalledWith('s1')
    wrapper.unmount()
    sessionState.value = initial
    statusState.value = 'running'
  })

  it('hides the selector on a closed session and disables it when sending is blocked', async () => {
    turns.value = []
    statusState.value = 'closed'
    const closed = mountPane(pages)
    await flushPromises()
    expect(closed.find('[data-testid="solo-closed-bar"]').exists()).toBe(true)
    expect(closed.find('[data-testid="solo-model-select"]').exists()).toBe(false)
    closed.unmount()

    statusState.value = 'error'
    const errored = mountPane(pages)
    await flushPromises()
    const select = errored.get('[data-testid="solo-model-select"]')
    expect(select.get('button').attributes('disabled')).toBeDefined()
    errored.unmount()
    statusState.value = 'running'
  })

  it('keeps an unavailable selection and blocks sending until explicitly replaced', async () => {
    resetCliCatalog()
    const { api } = await import('@/lib/api/api')
    vi.mocked(api.listAgents).mockResolvedValueOnce([
      { name: 'Coder', acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'c1' } },
    ] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValueOnce({
      items: [{
        id: 'c1',
        name: 'cfg',
        backend: 'cursor',
        state: 'active',
        revision: 1,
        binding: { kind: 'platform', credentialId: 'k', modelId: 'primary', auxiliaryModelIds: ['gone'] },
      }],
    })
    vi.mocked(api.cliModels).mockResolvedValue({ models: [{ id: 'primary', name: 'Primary', vendor: 'cursor' }] } as never)
    currentModelId.value = 'gone'
    setCurrentModel.mockClear()
    setCurrentModel.mockResolvedValue(true)
    actionError.value = ''
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(setCurrentModel).not.toHaveBeenCalled()
    expect(currentModelId.value).toBe('gone')
    expect(wrapper.get('[data-testid="solo-model-invalid-notice"]').text()).toContain('请重新选择')
    expect(wrapper.get('[data-testid="solo-send"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
    currentModelId.value = ''
    resetCliCatalog()
  })

  it('keeps the saved model when the directory requests fail', async () => {
    resetCliCatalog()
    const { api } = await import('@/lib/api/api')
    vi.mocked(api.listAgents).mockRejectedValueOnce(new Error('agents down'))
    vi.mocked(api.listModelConfigurations).mockRejectedValueOnce(new Error('configs down'))
    vi.mocked(api.listModelConnections).mockRejectedValueOnce(new Error('connections down'))
    currentModelId.value = 'aux2'
    setCurrentModel.mockClear()
    actionError.value = ''
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(setCurrentModel).not.toHaveBeenCalled()
    expect(actionError.value).not.toContain('已改回主模型')
    expect(wrapper.text()).not.toContain('当前 Agent 还没有可用模型')
    expect(wrapper.get('[data-testid="solo-model-catalog-notice"]').text()).toContain('模型目录没有加载出来')
    expect(wrapper.get('[data-testid="solo-model-select"]').text()).toContain('aux2')
    expect(wrapper.get('[data-testid="solo-model-select"] button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
    currentModelId.value = ''
    resetCliCatalog()
  })

  it('keeps a configured model when the CLI catalog request fails', async () => {
    resetCliCatalog()
    const { api } = await import('@/lib/api/api')
    vi.mocked(api.listAgents).mockResolvedValueOnce([
      { name: 'Coder', acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'c1' } },
    ] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValueOnce({
      items: [{
        id: 'c1',
        name: 'cfg',
        backend: 'cursor',
        state: 'active',
        revision: 1,
        binding: { kind: 'platform', credentialId: 'k', modelId: 'primary', auxiliaryModelIds: ['aux2'] },
      }],
    })
    vi.mocked(api.cliModels).mockRejectedValueOnce(new Error('catalog down'))
    currentModelId.value = 'aux2'
    setCurrentModel.mockClear()
    actionError.value = ''
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(setCurrentModel).not.toHaveBeenCalled()
    expect(actionError.value).not.toContain('已改回主模型')
    expect(wrapper.get('[data-testid="solo-model-catalog-notice"]').text()).toContain('模型目录没有加载出来')
    expect(wrapper.get('[data-testid="solo-model-select"]').text()).toContain('aux2')
    expect(wrapper.get('[data-testid="solo-model-select"] button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
    currentModelId.value = ''
    vi.mocked(api.cliModels).mockResolvedValue({ models: [] } as never)
    resetCliCatalog()
  })
})
