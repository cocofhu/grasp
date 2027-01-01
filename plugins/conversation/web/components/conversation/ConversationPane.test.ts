// @vitest-environment happy-dom
import { catalogText } from '@/test/catalogText'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { getFeatures } from '@/plugins/api/features'
import { flushPromises, mount } from '@vue/test-utils'
import { computed, defineComponent, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { discardDrafts } from '../../contracts/sessionDrafts'
beforeEach(discardDrafts)
import type { ConversationTurn } from '../../lib/conversation/acpTurn'
import { applySubagent, settleSubagents } from '../../lib/conversation/subagents'
import { emptyAgentTurn, turnsFromMessages } from '../../lib/conversation/acpTurn'
import { bindTurnIdentity, reconcileTranscript } from '../../lib/conversation/conversationMessageSync'
import { api as sandboxApi } from '@plugins/sandbox/web/contracts/client'
import type { ConversationResources, ConversationSandboxInfo } from '@/plugins/api/transport/apiTypes'
import { artifactPanel } from '../../lib/chat/conversationPanelRegistry'
import ConversationStage from './ConversationStage.vue'

const box = vi.hoisted(() => ({
  getResources: vi.fn<(id: string, signal: AbortSignal) => Promise<ConversationResources>>(),
  turns: undefined as undefined | import('vue').Ref<ConversationTurn[]>,
  session: undefined as undefined | import('vue').Ref<{
    id: string
    title: string
    agentName: string
    status: string
    shared?: boolean
    userId?: string
    workspaceDeleted?: boolean
    projectId: string
    spaceId?: string
    sandboxId?: number
    sandbox?: ConversationSandboxInfo
    repos: Array<{ position: number; repositoryId: string; name: string; repoUrl: string; repoDirName: string; branch: string }>
    initialModelId?: string
    initialConfigurationId?: string
    currentConfigurationId?: string
    currentModelId?: string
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
  setCurrentReasoningEffort: undefined as undefined | ReturnType<typeof vi.fn<(...args: unknown[]) => unknown>>,
  loadError: undefined as undefined | import('vue').Ref<string>,
  actionError: undefined as undefined | import('vue').Ref<string>,
  setCurrentModel: undefined as undefined | ReturnType<typeof vi.fn<(...args: unknown[]) => unknown>>,
  close: vi.fn(async () => true),
  send: vi.fn(async (..._args: unknown[]) => true),
  restartConversation: vi.fn(),
  requestDelete: vi.fn(),
  updateSandbox: vi.fn(),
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
vi.mock('@plugins/agent/web/contracts/client', () => ({
  api: {
    listAgents: vi.fn(async () => []),
    listModelConfigurations: vi.fn(async () => ({ items: [] })),
    listModelConnections: vi.fn(async () => ({ items: [] })),
    cliModels: vi.fn(async () => ({ models: [] })),
  },
}))
vi.mock('@plugins/conversation/web/contracts/client', () => ({
  api: {
    getConversationResources: box.getResources,
    restartConversation: (...args: unknown[]) => box.restartConversation(...args),
  },
}))
vi.mock('../../contracts/useConversations', () => ({ useConversations: () => ({ sessions: ref([]), loaded: ref(true), upsert: vi.fn(), updateSandbox: box.updateSandbox, requestDelete: box.requestDelete, refresh: vi.fn(async () => undefined) }) }))
vi.mock('../../lib/conversation/useConversationChat', () => ({
  useConversationChat: () => ({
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
    loadError: box.loadError = ref(''),
    actionError: box.actionError,
    status: box.status,
    closed: computed(() => box.status?.value === 'closed'),
    canSend: computed(() => box.status?.value === 'starting' || box.status?.value === 'running'),
    currentModelId: box.currentModelId,
    currentReasoningEffort: box.currentReasoningEffort,
    modelChangePending: box.modelChangePending,
    setCurrentReasoningEffort: (...args: unknown[]) => box.setCurrentReasoningEffort?.(...args),
    load: box.load,
    refreshSession: vi.fn(),
    close: box.close,
    send: (...args: unknown[]) => box.send(...args),
    setCurrentModel: (...args: unknown[]) => box.setCurrentModel?.(...args),
    removeQueued: vi.fn(),
    hasOlder: box.hasOlder,
    loadingOlder: ref(false),
    loadOlder: () => box.loadOlder(),
  }),
}))

import ConversationPane from './ConversationPane.vue'
import pages from '@/locales/zh-CN/pages.json'
import { resetCliCatalog } from '@plugins/agent/web/contracts/cliCatalog'
import { withoutWorkspaceChanges } from '@/test/plugins'

const turns = (box.turns = ref<ConversationTurn[]>([]))
const sessionState = (box.session = ref<NonNullable<typeof box.session>['value']>({
  id: 's1',
  title: 'Conversation',
  agentName: 'Coder',
  status: 'running',
  projectId: 'shop',
  repos: [] as Array<{ position: number; repositoryId: string; name: string; repoUrl: string; repoDirName: string; branch: string }>,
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

function mountPane(messages: Partial<typeof pages> = {}, stubs: Record<string, unknown> = {}) {
  return mount(ConversationPane, {
    attachTo: document.body,
    props: { sessionId: 's1' },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': messages } })],
      stubs: {
        Icon: true,
        ReviewShell: { template: '<div><slot name="actions" /><slot name="stage" /><slot name="sidebar" /></div>' },
        ConversationStage: true,
        AgentTimeline: true,
        ConversationStartupCard: true,
        ConversationLimitModal: true,
        AppModal: true,
        ChatImagePreviewModal: true,
        ...stubs,
      },
    },
  })
}

function turn(id: string, role: ConversationTurn['role'], text: string): ConversationTurn {
  const steps: ConversationTurn['steps'] = role === 'agent' ? [{ kind: 'message', text }] : []
  return { id, role, text, tools: [], steps, plan: [], streaming: false }
}

describe('ConversationPane', () => {
  it('labels the author of a saved project message and displays the shared audience', async () => {
    const previous = sessionState.value
    const originalTurns = turns.value
    sessionState.value = { ...previous, shared: true }
    turns.value = turnsFromMessages([{
      id: 'member', sessionId: 's1', role: 'user', content: 'continue', sender: 'bob', createdAt: '',
    }], () => '', 'Tool')
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      expect(wrapper.find('[data-testid="project-chat-notice"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="project-chat-sender"]').text()).toBe('bob')
    } finally {
      wrapper.unmount()
      turns.value = originalTurns
      sessionState.value = previous
    }
  })

  it.runIf(getFeatures().reference?.sources.some(source => source.kind === 'conversation'))(
    'links shared chats for everyone and keeps private mentions reusable without a broken link for members',
    async () => {
      const auth = useAuth()
      const previousUser = auth.user.value
      const previous = sessionState.value
      const originalTurns = turns.value
      auth.setUser({ username: 'bob', expiresAt: '' })
      sessionState.value = { ...previous, shared: true, userId: 'alice' }
      turns.value = turnsFromMessages([{
        id: 'sent', sessionId: 's1', role: 'user', content: 'Read @Design', sender: 'alice', createdAt: '',
        references: [
          { kind: 'conversation', target: 'conversation-old', title: 'Design', messages: 2 },
          { kind: 'conversation', target: 'conversation-notes', title: 'Notes' },
          { kind: 'conversation', target: 'conversation-team-review', title: 'Review' },
        ],
      }], () => '', 'Tool')
      const wrapper = mountPane(pages)
      const chips = () => wrapper.findAll('[data-testid="conversation-reference-chip"]')
      const links = () => chips().map(chip => chip.attributes('href')).filter(Boolean).sort()
      try {
        await flushPromises()
        expect(links()).toEqual(['/conversations/conversation-team-review'])
        const personal = chips().filter(chip => !chip.attributes('href'))
        expect(personal.map(chip => chip.text()).sort()).toEqual(['Design', 'Notes'])
        for (const chip of personal) {
          expect(chip.attributes('draggable')).toBe('true')
          expect(chip.attributes('title')).toContain(catalogText(pages, 'pages.conversation.reference.privateChat'))
        }
        auth.setUser({ username: 'alice', expiresAt: '' })
        await flushPromises()
        expect(links()).toEqual(['/conversations/conversation-notes', '/conversations/conversation-old', '/conversations/conversation-team-review'])
      } finally {
        wrapper.unmount()
        turns.value = originalTurns
        sessionState.value = previous
        auth.setUser(previousUser)
      }
    },
  )

  it.skipIf(withoutWorkspaceChanges)('keeps the workspace, sandbox and sidebar controls in toolbar order', async () => {
    const previous = sessionState.value
    sessionState.value = {
      ...previous,
      repos: [{ position: 0, repositoryId: 'p1', name: 'Example', repoUrl: 'https://example.com/repo.git', repoDirName: 'repo', branch: 'main' }],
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
        artifactPanel ? 'conversation-panel-toggle' : 'conversation-resource-toggle',
      ])
      const entry = () => wrapper.getComponent({ name: 'WorkspaceChangesEntry' })
      expect(entry().props('target')).toEqual({ kind: 'conversation', id: 's1' })
      expect(entry().props('revision')).toMatch(/^running:/)
      await wrapper.setProps({ sessionId: 's2' })
      expect(entry().props('target')).toEqual({ kind: 'conversation', id: 's2' })
      sessionState.value = { ...sessionState.value, repos: [] }
      await flushPromises()
      expect(toolbarIds()).toEqual([
        'sandbox-info-toggle',
        artifactPanel ? 'conversation-panel-toggle' : 'conversation-resource-toggle',
      ])
    } finally {
      wrapper.unmount()
      sessionState.value = previous
    }
  })

  it.runIf(!artifactPanel)('keeps historical filenames but never offers an unavailable preview', async () => {
    turns.value = [{ ...turn('r1', 'agent', 'old'), files: [{ artifactId: 'a', name: 'report.md', revision: 1, kind: 'markdown', sizeBytes: 20 }] }]
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const fallback = wrapper.get('[data-testid="historical-file-names"]')
      expect(fallback.text()).toBe('report.md')
      expect(fallback.find('a,button,img,iframe').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })

  it('offers a retry for failed history and removes the prompt after an empty result', async () => {
    historyState.value = 'loading'
    const wrapper = mountPane(pages)
    try {
      const transcript = wrapper.get('[data-testid="conversation-transcript"]')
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
      const error = wrapper.get('[data-testid="conversation-history-sync-error"]')
      expect(error.text()).toContain('最新消息同步失败')
      expect(wrapper.get('[data-testid="conversation-transcript"]').attributes('aria-busy')).toBe('false')
      await error.get('button').trigger('click')
      expect(box.retryHistory).toHaveBeenCalledOnce()
      historySyncFailed.value = false
      await flushPromises()
      expect(wrapper.find('[data-testid="conversation-history-sync-error"]').exists()).toBe(false)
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
      expect(wrapper.find('[data-testid="conversation-load-older"]').exists()).toBe(false)
      hasOlder.value = true
      await flushPromises()
      const button = wrapper.get('[data-testid="conversation-load-older"]')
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
      const transcript = wrapper.get('[data-testid="conversation-transcript"]')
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
    const { api } = await import('@plugins/agent/web/contracts/client')
    vi.mocked(api.listAgents).mockResolvedValueOnce([
      { name: 'Coder', acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'c1' } },
    ] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValueOnce({
      items: [{ id: 'c1', name: 'cfg', backend: 'cursor', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'k', modelId: 'primary' } }],
    })
    vi.mocked(api.cliModels).mockResolvedValueOnce({ models: [{ id: 'primary', name: 'Primary', vendor: 'cursor' }] } as never)
    currentModelId.value = 'primary'
  }

  it('keeps the unsent draft available to copy after the conversation is deleted', async () => {
    await prepareComposerModel()
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      await wrapper.get('[data-testid="conversation-input"]').setValue('draft to keep')
      box.loadError!.value = 'Missing conversation'
      await flushPromises()
      expect(wrapper.get<HTMLTextAreaElement>('textarea[readonly]').element.value).toBe('draft to keep')
      expect(wrapper.find('[data-testid="conversation-input"]').exists()).toBe(false)
    } finally { wrapper.unmount() }
  })

  it.each(['before', 'after', 'attachment', 'unchanged', 'session'])('protects the draft across a network error and late confirmation (%s)', async change => {
    await prepareComposerModel()
    let fail!: () => void
    let observer!: import('../../lib/conversation/useConversationChat').ConversationSendObserver
    box.send.mockImplementationOnce((...args) => new Promise<boolean>(resolve => {
      observer = args[4] as typeof observer
      fail = () => resolve(false)
    }))
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const input = wrapper.get<HTMLTextAreaElement>('[data-testid="conversation-input"]')
      const draft = wrapper.getComponent({ name: 'ChatComposer' }).props('draft') as import('../../lib/chat/useChatComposerDraft').ChatComposerDraft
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
      const input = wrapper.get<HTMLTextAreaElement>('[data-testid="conversation-input"]')
      await input.trigger('focus')
      await input.setValue('/')
      const menu = wrapper.get('[data-testid="conversation-commands"]')
      expect(menu.findAll('code')).toHaveLength(0)
      expect(menu.get('[aria-selected="true"]').attributes('data-command')).toBe('new')
      await input.trigger('keydown', { key: 'ArrowDown' })
      expect(menu.get('[aria-selected="true"]').attributes('data-command')).toBe('compact')
      await input.trigger('keydown', { key: 'ArrowUp' })
      await input.trigger('keydown', { key: 'Enter' })
      expect(input.element.value).toBe('/new')
      expect(box.send).not.toHaveBeenCalled()
      expect(wrapper.find('[data-testid="conversation-commands"]').exists()).toBe(false)

      await input.setValue('/skill')
      await wrapper.get('[data-testid="conversation-commands"] [role="option"]').trigger('click')
      expect(input.element.value).toBe('/skill ')
      await wrapper.get('[data-testid="conversation-commands"] [role="option"]').trigger('click')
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

  it('shows the question card only on the latest reply and sends the choice as a message', async () => {
    const question = { id: 'q1', prompt: '用哪个?', options: [{ id: 'a', label: 'A', recommended: true }, { id: 'b', label: 'B' }] }
    const earlier = { ...turn('a:a0', 'agent', 'old'), questions: [question] }
    const latest = { ...turn('a:a1', 'agent', 'pick'), questions: [question] }
    turns.value = [turn('u:u0', 'user', 'hi'), earlier, turn('u:u1', 'user', 'again'), latest,
      { ...turn('s:compact', 'system', '/compact'), contextCommand: 'compact' }]
    box.send.mockClear()
    resetCliCatalog()
    const { api } = await import('@plugins/agent/web/contracts/client')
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
      expect(wrapper.findAll('[data-testid="conversation-ask-card"]')).toHaveLength(1)
      expect(wrapper.get('[data-testid="clarify-submit-choices"]').attributes('disabled')).toBeUndefined()
      await wrapper.get('[data-testid="clarify-submit-choices"]').trigger('click')
      expect(box.send).toHaveBeenCalledWith('我的选择:\n- 用哪个? → A')
      turns.value = [...turns.value, turn('u:u2', 'user', '我的选择:\n- 用哪个? → A')]
      await flushPromises()
      expect(wrapper.find('[data-testid="conversation-ask-card"]').exists()).toBe(false)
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

  it('passes only the current session’s preview resources to the stage', async () => {
    const initial = sessionState.value
    let finishOld!: (value: ConversationResources) => void
    const oldRequest = new Promise<ConversationResources>((resolve) => { finishOld = resolve })
    const port = { sessionId: 'conversation-new', kind: 'port', port: 8899, proxyUrl: '/preview/new/', healthy: true }
    box.getResources
      .mockReturnValueOnce(oldRequest)
      .mockResolvedValueOnce({ sessionId: 'conversation-new', artifacts: [], previewArtifact: { artifactId: 'demo', revision: 1 }, preview: port })
    sessionState.value = { ...initial, id: 's1' }
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      await wrapper.setProps({ sessionId: 'conversation-new' })
      sessionState.value = { ...initial, id: 'conversation-new', shared: true }
      await flushPromises()
      finishOld({ sessionId: 's1', artifacts: [], previewArtifact: { artifactId: 'old' }, preview: null })
      await flushPromises()
      expect(box.getResources.mock.calls[0]?.[1].aborted).toBe(true)
      const stage = wrapper.getComponent(ConversationStage)
      expect(stage.props('sessionId')).toBe('conversation-new')
      expect(stage.props('shared')).toBe(true)
      expect(stage.props('previewArtifact')).toEqual({ artifactId: 'demo', revision: 1 })
      expect(stage.props('registeredPreview')).toEqual(port)
    } finally {
      wrapper.unmount()
      sessionState.value = initial
      box.getResources.mockReset()
    }
  })

  it.runIf(getFeatures().desktop)('sends a confirmed app preview selection once through the active stage', async () => {
    await prepareComposerModel()
    const previous = sessionState.value
    sessionState.value = { ...previous, shared: false, sandboxId: 7 }
    const preview = { sessionId: 's1', kind: 'port', port: 5173, proxyUrl: '/preview/s1/5173/', healthy: true }
    box.getResources.mockResolvedValue({ sessionId: 's1', artifacts: [], previewArtifact: null, preview })
    box.send.mockClear()
    const status = vi.spyOn(getFeatures().desktop!, 'status').mockResolvedValue({ mode: 'browser' })
    const desktop = defineComponent({ emits: ['pick', 'staged-pick'], template: '<div />' })
    const wrapper = mountPane(pages, { ConversationStage: false, NovncPreviewPanel: desktop })
    try {
      const card = artifactPanel ? 'react-artifact-card-app' : 'resource-card-app'
      const button = await vi.waitFor(() => wrapper.get(`[data-testid="${card}"]`), { timeout: 10000 })
      await button.trigger('click')
      const panel = await vi.waitFor(() => wrapper.getComponent(desktop))
      const pick = { selector: '#save', tagName: 'button', outerHTML: '<button>Save</button>' }
      const chips = () => wrapper.findAll('[data-testid="conversation-preview-pick"]')
      panel.vm.$emit('staged-pick', pick)
      await flushPromises()
      expect(chips()).toHaveLength(0)
      panel.vm.$emit('pick', pick)
      panel.vm.$emit('pick', pick)
      await flushPromises()
      expect(chips()).toHaveLength(1)
      const input = wrapper.get('[data-testid="conversation-input"]')
      await input.setValue('Update this button')
      await input.trigger('keydown', { key: 'Enter' })
      expect(box.send).toHaveBeenCalledWith('Update this button', [], [], [expect.objectContaining(pick)], expect.any(Object))
      expect(chips()).toHaveLength(0)
    } finally {
      wrapper.unmount()
      status.mockRestore()
      box.getResources.mockReset()
      sessionState.value = previous
      currentModelId.value = ''
      resetCliCatalog()
    }
  }, 15000)

  it('leaves a running empty transcript blank with the composer available', async () => {
    turns.value = []
    statusState.value = 'running'
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(wrapper.get('[data-testid="conversation-transcript"]').text()).toBe('')
    expect(wrapper.find('.conversation-empty').exists()).toBe(false)
    expect(wrapper.find('textarea').exists()).toBe(true)
    expect(wrapper.find('[data-testid="conversation-model-switch-notice"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it.each(['failed', 'refusal'])('shows a fallback for a history reply that ended with %s but was saved as ok', async (stopReason) => {
    turns.value = turnsFromMessages([{
      id: 'failed', sessionId: 's1', role: 'assistant', content: '', status: 'ok', createdAt: '',
      events: [{ op: 'event', data: { type: 'prompt_done', stopReason } }],
    }], () => '', 'Tool')
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      expect(wrapper.text()).toContain('本轮执行失败')
      expect(wrapper.find('[data-testid="conversation-agent-activity"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('reports connection recovery without guessing the execution phase or hiding partial output', async () => {
    turns.value = [{ ...turn('live', 'agent', ''), steps: [], streaming: true }]
    phaseState.value = 'preparing'
    linkState.value = 'reconnecting'
    const wrapper = mountPane(pages, { AgentTimeline: false })
    try {
      await flushPromises()
      expect(wrapper.text()).toContain('连接已断开，正在重连…')
      expect(wrapper.text()).not.toContain('等待沙箱就绪…')
      expect(wrapper.text()).not.toContain('正在准备回复…')
      turns.value[0]!.steps.push({ kind: 'message', text: 'Hello' })
      await flushPromises()
      await vi.waitFor(() => expect(wrapper.text()).toContain('Hello'))
      expect(wrapper.find('[data-testid="conversation-agent-activity"]').exists()).toBe(false)
      linkState.value = 'open'
      phaseState.value = 'running'
      await flushPromises()
      expect(wrapper.text()).toContain('Agent 正在处理')
    } finally {
      wrapper.unmount()
      linkState.value = 'open'
      phaseState.value = ''
    }
  })

  it('switches the preparation cue to processing when output arrives, even before the phase catches up', async () => {
    turns.value = [{ ...turn('live', 'agent', ''), steps: [], streaming: true }]
    phaseState.value = 'preparing'
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      const activity = () => wrapper.get('[data-testid="conversation-agent-activity"]')
      expect(activity().attributes('role')).toBe('status')
      expect(activity().text()).toBe('正在准备回复…')
      sandboxWaking.value = true
      await flushPromises()
      expect(activity().text()).toBe('等待沙箱就绪…')
      sandboxWaking.value = false
      await flushPromises()
      expect(activity().text()).toBe('正在准备回复…')
      expect(activity().find('[data-testid="thinking-lamp"]').exists()).toBe(true)

      turns.value[0]!.tools.push({ id: 't1', title: 'Shell', status: 'completed' })
      turns.value[0]!.steps.push({ kind: 'tool', tool: 0 })
      await flushPromises()
      expect(activity().get('[data-testid="thinking-sheen"]').text()).toBe('Agent 正在处理')
    } finally {
      wrapper.unmount()
      phaseState.value = ''
      sandboxWaking.value = false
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
        const cues = wrapper.findAll('[data-testid="conversation-agent-activity"]')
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
      expect(wrapper.find('[data-testid="conversation-agent-activity"]').exists()).toBe(false)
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
      title: 'Conversation',
      agentName: 'Coder',
      status: 'error',
      projectId: 'shop',
      repos: [
        { position: 0, repositoryId: 'web', name: 'webapp', repoUrl: 'https://github.com/acme/webapp.git', repoDirName: 'webapp', branch: 'main' },
        { position: 1, repositoryId: 'api', name: 'api', repoUrl: 'https://github.com/acme/api.git', repoDirName: 'api', branch: 'main' },
      ],
    }
    const wrapper = mountPane(pages)
    await flushPromises()

    expect(wrapper.find('[data-testid="conversation-env-toggle"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('会话环境')

    const links = wrapper.findAll('[data-testid^="conversation-error-edit-"]')
    expect(links.map((link) => link.attributes('href'))).toEqual([
      '/settings/repositories?edit=web',
      '/settings/repositories?edit=api',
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
      expect(wrapper.find('[data-testid="conversation-env-toggle"]').exists()).toBe(false)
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
    const select = toolbar.get('[data-testid="conversation-model-select"]')
    expect(plus.element.compareDocumentPosition(select.element) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(wrapper.find('[data-testid="conversation-model-switch-notice"]').exists()).toBe(false)
    expect(select.text()).toContain('当前 Agent 还没有可用模型')
    expect(select.get('button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('shows the default group after clearing the initial selection', async () => {
    const { api } = await import('@plugins/agent/web/contracts/client')
    resetCliCatalog()
    vi.mocked(api.listAgents).mockResolvedValueOnce([
      { name: 'Coder', acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'current' } },
    ] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValueOnce({
      items: [{ id: 'current', name: 'Default', backend: 'cursor', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'k', modelId: 'primary' } }],
    } as never)
    vi.mocked(api.cliModels).mockResolvedValueOnce({ models: [{ id: 'primary', name: 'Primary', vendor: 'cursor' }] })
    const previous = sessionState.value
    const model = currentModelId.value
    sessionState.value = { ...previous, initialConfigurationId: 'removed', currentConfigurationId: '' }
    currentModelId.value = ''
    const wrapper = mountPane(pages)
    try {
      await flushPromises()
      expect(wrapper.get('[data-testid="conversation-model-select-trigger"]').text()).toContain('Primary')
    } finally {
      wrapper.unmount()
      sessionState.value = previous
      currentModelId.value = model
    }
  })

  it('shows the real model name instead of the configuration name and uses only the active session effort capabilities', async () => {
    resetCliCatalog()
    const { api } = await import('@plugins/agent/web/contracts/client')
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
    expect(wrapper.get('[data-testid="conversation-model-select-trigger"]').text()).toContain('Kimi K3.1 Pro')
    expect(wrapper.get('[data-testid="conversation-model-select-trigger"]').text()).not.toContain('TokenHub')
    expect(wrapper.get('[data-testid="conversation-model-select-trigger"]').text()).not.toContain('kimi-k3.1-pro')
    expect(wrapper.find('[data-testid="conversation-model-select-trigger"] [data-vendor-mark="kimi"] img').exists()).toBe(true)
    expect(wrapper.find('[data-testid="conversation-model-select-trigger"] [data-vendor-mark="deepseek_harness"]').exists()).toBe(false)
    await wrapper.get('[data-testid="conversation-model-select-trigger"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="conversation-effort-panel"]')).not.toBeNull()
    expect(document.activeElement).toBe(document.querySelector('[data-testid="conversation-effort-slider"]'))
    ;(document.querySelector('[data-testid="conversation-effort-back"]') as HTMLButtonElement).click()
    await flushPromises()
    const modelOption = document.querySelector('[data-testid="conversation-model-option-kimi-k3.1-pro"]')
    expect(modelOption?.textContent).toContain('Kimi')
    expect(modelOption?.textContent).not.toContain('kimi-k3.1-pro')
    expect(modelOption?.querySelector('[data-vendor-mark="kimi"] img')).not.toBeNull()
    ;(document.querySelector('[data-testid="conversation-effort-open"]') as HTMLButtonElement).click()
    await flushPromises()
    const slider = document.querySelector<HTMLInputElement>('[data-testid="conversation-effort-slider"]')!
    expect(slider.max).toBe('1')
    expect(slider.value).toBe('1')
    expect(document.activeElement).toBe(slider)
    slider.value = '0'
    slider.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()
    expect(setCurrentReasoningEffort).toHaveBeenCalledWith('low')
    currentReasoningEffort.value = 'low'
    await flushPromises()
    ;(document.querySelector('[data-testid="conversation-effort-reset"]') as HTMLButtonElement).click()
    await flushPromises()
    expect(setCurrentReasoningEffort).toHaveBeenLastCalledWith('high')
    expect(setCurrentModel).not.toHaveBeenCalled()
    // A model write must not expose the previous model's levels on its target.
    modelChangePending.value = true
    await flushPromises()
    expect(wrapper.find('[data-testid="conversation-model-effort-label"]').exists()).toBe(false)
    expect(document.querySelector('[data-testid="conversation-effort-panel"]')).toBeNull()
    wrapper.unmount()
    sessionState.value = { ...sessionState.value, reasoningEffort: undefined, reasoningEfforts: undefined }
    currentReasoningEffort.value = ''
    modelChangePending.value = false
    resetCliCatalog()
  })

  it('confirms closing a running conversation from the sandbox panel', async () => {
    turns.value = []
    statusState.value = 'running'
    box.close.mockClear()
    const wrapper = mountPane(pages, {
      ReviewShell: false,
      AppModal: { props: ['open'], template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
    })
    try {
      await flushPromises()
      await wrapper.get('[data-testid="sandbox-info-toggle"]').trigger('click')
      await flushPromises()
      document.querySelector<HTMLButtonElement>('[data-testid="conversation-close"]')!.click()
      await flushPromises()
      expect(wrapper.text()).toContain(catalogText(pages, 'pages.conversation.close.body'))
      await wrapper.get('[data-testid="conversation-close-confirm"]').trigger('click')
      await flushPromises()
      expect(box.close).toHaveBeenCalledTimes(1)
      expect(wrapper.find('[data-testid="conversation-close-modal"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('offers wake only while the project sandbox is paused', async () => {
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
    expect(wrapper.find('.conversation-banner').exists()).toBe(false)
    const wake = wrapper.get('[data-testid="conversation-wake-sandbox"]')
    expect(wake.classes()).toContain('conversation-wake-env')
    expect(wake.text()).toContain(catalogText(pages, 'pages.conversation.wake.action'))
    expect(wake.attributes('title')).toBe(catalogText(pages, 'pages.conversation.wake.hint'))
    // Busy turns and queued messages do not block resuming.
    expect(wake.attributes('disabled')).toBeUndefined()
    expect(wrapper.find('textarea').attributes('disabled')).toBeUndefined()
    await wake.trigger('click')
    expect(box.wake).toHaveBeenCalledTimes(1)
    const waking = wrapper.get('[data-testid="conversation-wake-sandbox"]')
    expect(waking.text()).toContain(catalogText(pages, 'pages.conversation.wake.waking'))
    expect(waking.attributes('disabled')).toBeDefined()
    finish(sessionState.value)
    sandboxPaused.value = false
    await flushPromises()
    expect(wrapper.find('[data-testid="conversation-wake-sandbox"]').exists()).toBe(false)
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
      await wrapper.get('[data-testid="conversation-wake-sandbox"]').trigger('click')
      await flushPromises()
      expect(wrapper.text()).toContain(catalogText(pages, 'pages.conversation.pausedStage.saving'))
      expect(wrapper.find('[role="alert"]').exists()).toBe(false)

      box.wake.mockImplementationOnce(async () => {
        sandboxPaused.value = false
        return sessionState.value
      })
      await wrapper.get('[data-testid="conversation-wake-sandbox"]').trigger('click')
      await flushPromises()
      expect(box.wake).toHaveBeenCalledTimes(2)
      expect(wrapper.text()).not.toContain(catalogText(pages, 'pages.conversation.pausedStage.saving'))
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
      ConversationLimitModal: { props: ['open'], template: '<div v-if="open" data-testid="conversation-limit-open" />' },
    })
    await flushPromises()
    await wrapper.get('[data-testid="conversation-wake-sandbox"]').trigger('click')
    await flushPromises()
    expect(actionError.value).toContain('gateway down')
    expect(wrapper.get('[role="alert"]').text()).toContain('gateway down')
    expect(wrapper.get('[data-testid="conversation-wake-sandbox"]').text()).toContain(catalogText(pages, 'pages.conversation.wake.action'))

    box.wake.mockRejectedValueOnce(Object.assign(new Error('limit'), { code: 'sandbox_limit' }))
    await wrapper.get('[data-testid="conversation-wake-sandbox"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="conversation-limit-open"]').exists()).toBe(true)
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
    const stage = wrapper.findComponent(ConversationStage)
    expect(stage.props('sandboxPaused')).toBe(true)
    expect(stage.props('sandboxWaking')).toBe(true)
    sandboxWaking.value = false
    stage.vm.$emit('resume')
    await flushPromises()
    expect(box.wake).toHaveBeenCalledTimes(1)
    wrapper.unmount()
    sandboxPaused.value = false
  })

  it('lets a member send to a paused shared chat without offering owner-only wake or keep-alive controls', async () => {
    await prepareComposerModel()
    const auth = useAuth()
    const previousUser = auth.user.value
    const previous = sessionState.value
    auth.setUser({ username: 'bob', expiresAt: '' })
    sessionState.value = {
      ...previous, userId: 'alice', shared: true, sandboxId: 12, spaceId: 'space',
      sandbox: {
        id: 12, name: 'shared', status: 'running', containerStatus: 'exited', paused: true,
        keepAlive: false, connected: false, hasCodeServer: false, recoveryKind: 'snapshot',
      },
    }
    sandboxPaused.value = true
    box.wake.mockClear()
    box.send.mockClear()
    const save = vi.spyOn(sandboxApi, 'setSandboxKeepAlive').mockRejectedValue(new Error('unexpected keep-alive'))
    const wrapper = mountPane(pages, { ReviewShell: false })
    try {
      await flushPromises()
      const stage = wrapper.getComponent(ConversationStage)
      expect(stage.props('sandboxPaused')).toBe(false)
      expect(stage.props('sandboxUnavailable')).toEqual({ id: 12, kind: 'stopped' })
      expect(wrapper.find('[data-testid="conversation-wake-sandbox"]').exists()).toBe(false)
      stage.vm.$emit('resume')
      wrapper.getComponent({ name: 'SandboxInfoButton' }).vm.$emit('keepAlive', true)
      const input = wrapper.get('[data-testid="conversation-input"]')
      await input.setValue('continue')
      await input.trigger('keydown', { key: 'Enter' })
      expect(box.send).toHaveBeenCalledWith('continue', [], [], [], expect.any(Object))
      expect(box.wake).not.toHaveBeenCalled()
      expect(save).not.toHaveBeenCalled()
      sandboxWaking.value = true
      await flushPromises()
      expect(stage.props('sandboxUnavailable')).toEqual({ id: 12, kind: 'waking' })
      sandboxWaking.value = false
      auth.setUser({ username: 'alice', expiresAt: '' })
      await flushPromises()
      expect(stage.props('sandboxPaused')).toBe(true)
      expect(wrapper.find('[data-testid="conversation-wake-sandbox"]').exists()).toBe(true)
    } finally {
      wrapper.unmount()
      save.mockRestore()
      auth.setUser(previousUser)
      sessionState.value = previous
      sandboxPaused.value = sandboxWaking.value = false
      currentModelId.value = ''
      resetCliCatalog()
    }
  })

  it('detaches live surfaces on close but still saves the idle policy for the project', async () => {
    const previous = sessionState.value
    const sandbox = {
      id: 12, name: 'shared', status: 'running', containerStatus: 'running', keepAlive: false,
      connected: true, hasCodeServer: true, recoveryKind: 'snapshot',
    }
    const saved = { ...sandbox, keepAlive: true, hasAcp: true, busy: false, createdAt: '', updatedAt: '' }
    const save = vi.spyOn(sandboxApi, 'setSandboxKeepAlive').mockResolvedValue(saved)
    const summary = { ...previous, sandboxId: sandbox.id, spaceId: 'space' }
    const row = { ...summary, sandbox }
    sessionState.value = summary
    statusState.value = 'running'
    const wrapper = mountPane(pages, { ReviewShell: false })
    try {
      await flushPromises()
      const stage = wrapper.getComponent(ConversationStage)
      expect(stage.props('sandbox')).toEqual({ id: 12 })
      sessionState.value = row
      await flushPromises()
      expect(stage.props('sandbox')).toEqual({ id: 12, hasCodeServer: true })
      sessionState.value = { ...row, sandbox: { ...sandbox, containerStatus: 'unknown' } }
      await flushPromises()
      expect(stage.props('sandbox')).toBeNull()
      expect(stage.props('sandboxUnavailable')).toEqual({ id: 12, kind: 'unknown' })
      sessionState.value = { ...row, sandbox: { ...sandbox, containerStatus: 'not_found' } }
      await flushPromises()
      expect(stage.props('sandbox')).toBeNull()
      expect(stage.props('sandboxUnavailable')).toBeUndefined()
      statusState.value = 'closed'
      sessionState.value = { ...row, status: 'closed' }
      await flushPromises()
      expect(stage.props('sandbox')).toBeNull()
      expect(stage.props('sandboxUnavailable')).toBeUndefined()
      const info = wrapper.getComponent({ name: 'SandboxInfoButton' })
      info.vm.$emit('keepAlive', true)
      await flushPromises()
      expect(save).toHaveBeenCalledWith(12, true)
      expect(box.updateSandbox).toHaveBeenCalledWith(saved)
      sessionState.value = { ...summary, status: 'closed' }
      await flushPromises()
      expect(stage.props('sandbox')).toBeNull()
      sessionState.value = { ...row, status: 'closed', workspaceDeleted: true }
      info.vm.$emit('keepAlive', false)
      await flushPromises()
      expect(save).toHaveBeenCalledTimes(1)
      expect(wrapper.find('[data-testid="sandbox-info-toggle"]').exists()).toBe(false)
    } finally {
      save.mockRestore()
      wrapper.unmount()
      sessionState.value = previous
      statusState.value = 'running'
    }
  })

  it('waits for closing to finish before offering to restart the chat', async () => {
    turns.value = []
    const initial = sessionState.value
    statusState.value = 'closing'
    const closing = mountPane(pages)
    await flushPromises()
    expect(closing.get('[data-testid="conversation-closed-bar"]').text()).toContain(catalogText(pages, 'pages.conversation.closedBar.closing'))
    expect(closing.find('[data-testid="conversation-restart"]').exists()).toBe(false)
    expect(closing.find('[data-testid="conversation-model-select"]').exists()).toBe(false)
    closing.unmount()

    statusState.value = 'closed'
    sessionState.value = { ...initial, status: 'closed', backupAt: new Date().toISOString(), backupSize: 3 * 1024 * 1024 } as typeof initial
    box.restartConversation.mockResolvedValueOnce({ ...initial, status: 'starting' })
    box.load.mockClear()
    const closed = mountPane(pages)
    await flushPromises()
    expect(closed.get('[data-testid="conversation-closed-bar"]').text()).toContain('3.0 MiB')
    await closed.get('[data-testid="conversation-restart"]').trigger('click')
    await flushPromises()
    expect(box.restartConversation).toHaveBeenCalledWith('s1')
    expect(box.load).toHaveBeenCalled()
    closed.unmount()

    sessionState.value = { ...initial, status: 'closed', error: '恢复失败，工作区备份仍保留，可重试：boom' } as typeof initial
    box.restartConversation.mockRejectedValueOnce(new Error('nope'))
    const failed = mountPane(pages)
    await flushPromises()
    expect(failed.get('[data-testid="conversation-closed-error"]').text()).toContain('boom')
    await failed.get('[data-testid="conversation-restart"]').trigger('click')
    await flushPromises()
    expect(actionError.value).not.toBe('')
    failed.unmount()
    actionError.value = ''
    sessionState.value = initial
    statusState.value = 'running'
  })

  it('restarts a closed chat in its project workspace', async () => {
    turns.value = []
    const initial = sessionState.value
    statusState.value = 'closed'
    sessionState.value = { ...initial, status: 'closed' } as typeof initial
    box.restartConversation.mockResolvedValue({ ...initial, status: 'starting' })
    box.restartConversation.mockClear()
    const wrapper = mountPane(pages)
    await flushPromises()
    expect(wrapper.find('[data-testid="sandbox-backup-select"]').exists()).toBe(false)
    await wrapper.get('[data-testid="conversation-restart"]').trigger('click')
    await flushPromises()
    expect(box.restartConversation).toHaveBeenLastCalledWith('s1')
    wrapper.unmount()
    sessionState.value = initial
    statusState.value = 'running'
  })

  it.skipIf(withoutWorkspaceChanges)('keeps the saved changes entry for a retained repository without sandbox actions', async () => {
    const previous = sessionState.value
    sessionState.value = {
      ...previous, status: 'closed', workspaceDeleted: true,
      repos: [{ position: 0, repositoryId: 'p1', name: 'Example', repoUrl: 'https://example.com/repo.git', repoDirName: 'repo', branch: 'main' }],
    }
    const wrapper = mountPane(pages, { ReviewShell: false })
    try {
      await flushPromises()
      expect(wrapper.find('[data-testid="workspace-changes"]').exists()).toBe(true)
      for (const id of ['sandbox-info-toggle', 'conversation-restart', 'conversation-panel-toggle', 'conversation-resource-toggle']) {
        expect(wrapper.find(`[data-testid="${id}"]`).exists()).toBe(false)
      }
    } finally {
      wrapper.unmount()
      sessionState.value = previous
    }
  })

  it('shows retained history without repositories with deletion available and no sandbox or restart controls', async () => {
    const initial = sessionState.value
    sessionState.value = { ...initial, status: 'closed', workspaceDeleted: true, repos: [] }
    statusState.value = 'closed'
    turns.value = [turn('u:1', 'user', 'Saved request')]
    const wrapper = mountPane(pages, {
      ReviewShell: false,
      AppModal: { props: ['open'], template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
    })
    try {
      await flushPromises()
      expect(wrapper.get('[data-testid="conversation-closed-bar"]').text()).toContain(catalogText(pages, 'pages.conversation.closedBar.workspaceDeleted'))
      expect(wrapper.get('[data-testid="conversation-transcript"]').text()).toContain('Saved request')
      for (const id of ['conversation-send', 'conversation-restart', 'sandbox-info-toggle', 'conversation-panel-toggle', 'workspace-changes']) {
        expect(wrapper.find(`[data-testid="${id}"]`).exists()).toBe(false)
      }
      expect(wrapper.find('[data-testid="conversation-closed-bar"] button').exists()).toBe(false)
      await wrapper.get('[data-testid="conversation-options-trigger"]').trigger('click')
      await flushPromises()
      const remove = Array.from(document.body.querySelectorAll('button[data-picker-opt]')).find(button =>
        button.textContent?.includes(catalogText(pages, 'pages.conversation.delete.title')),
      )
      expect(remove).toBeTruthy()
      ;(remove as HTMLButtonElement).click()
      await flushPromises()
      expect(box.requestDelete).toHaveBeenCalledWith(expect.objectContaining({ id: 's1', workspaceDeleted: true }), false)
    } finally {
      wrapper.unmount()
      sessionState.value = initial
      statusState.value = 'running'
      turns.value = []
    }
  })

  it('hides the selector on a closed session and disables it when sending is blocked', async () => {
    turns.value = []
    statusState.value = 'closed'
    const closed = mountPane(pages)
    await flushPromises()
    expect(closed.find('[data-testid="conversation-closed-bar"]').exists()).toBe(true)
    expect(closed.find('[data-testid="conversation-model-select"]').exists()).toBe(false)
    closed.unmount()

    statusState.value = 'error'
    const errored = mountPane(pages)
    await flushPromises()
    const select = errored.get('[data-testid="conversation-model-select"]')
    expect(select.get('button').attributes('disabled')).toBeDefined()
    errored.unmount()
    statusState.value = 'running'
  })

  it('keeps an unavailable selection and blocks sending until explicitly replaced', async () => {
    resetCliCatalog()
    const { api } = await import('@plugins/agent/web/contracts/client')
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
    expect(wrapper.get('[data-testid="conversation-model-invalid-notice"]').text()).toContain('请重新选择')
    expect(wrapper.get('[data-testid="conversation-send"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
    currentModelId.value = ''
    resetCliCatalog()
  })

  it('keeps the saved model when the directory requests fail', async () => {
    resetCliCatalog()
    const { api } = await import('@plugins/agent/web/contracts/client')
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
    expect(wrapper.get('[data-testid="conversation-model-catalog-notice"]').text()).toContain('模型目录没有加载出来')
    expect(wrapper.get('[data-testid="conversation-model-select"]').text()).toContain('aux2')
    expect(wrapper.get('[data-testid="conversation-model-select"] button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
    currentModelId.value = ''
    resetCliCatalog()
  })

  it('keeps a configured model when the CLI catalog request fails', async () => {
    resetCliCatalog()
    const { api } = await import('@plugins/agent/web/contracts/client')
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
    expect(wrapper.get('[data-testid="conversation-model-catalog-notice"]').text()).toContain('模型目录没有加载出来')
    expect(wrapper.get('[data-testid="conversation-model-select"]').text()).toContain('aux2')
    expect(wrapper.get('[data-testid="conversation-model-select"] button').attributes('disabled')).toBeDefined()
    wrapper.unmount()
    currentModelId.value = ''
    vi.mocked(api.cliModels).mockResolvedValue({ models: [] } as never)
    resetCliCatalog()
  })
})

describe('subagent transcripts', () => {
  it.each([true, false])('waits for the parent to finish collecting child replies (answer delivered: %s)', async (delivered) => {
    turns.value = [emptyAgentTurn('live:parent', true)]
    const parent = turns.value[0]!
    const completed = { version: 1, id: 'check', name: 'Check', backend: 'codex', status: 'completed' }
    applySubagent(parent, completed)
    const wrapper = mountPane(pages, { ReviewShell: false, AgentTimeline: false })
    const pending = catalogText(pages, 'pages.conversation.subagents.awaitingReply')
    const missing = catalogText(pages, 'pages.conversation.subagents.noReply')
    try {
      await flushPromises()
      await wrapper.get('[data-testid="subagents-inline"]').trigger('click')
      const row = () => wrapper.get('[data-testid="subagent-row"]')
      expect(row().text()).toContain(pending)
      await row().trigger('click')
      const detail = () => wrapper.get('[data-testid="subagent-chat"]')
      expect(detail().text()).toContain(pending)
      expect(detail().text()).not.toContain(missing)
      expect(detail().find('[data-testid="chat-message-info"]').exists()).toBe(false)
      if (delivered) {
        applySubagent(parent, { ...completed, result: 'Verified' })
        await flushPromises()
        expect(detail().text()).toContain('Verified')
        expect(detail().text()).not.toContain(pending)
      }
      parent.streaming = false
      settleSubagents(parent)
      await flushPromises()
      expect(detail().text()).toContain(delivered ? 'Verified' : missing)
      expect(detail().text()).not.toContain(pending)
      expect(detail().findAll('[data-testid="chat-message-info"]')).toHaveLength(1)
      await detail().get('[data-testid="subagent-back"]').trigger('click')
      expect(row().text()).toContain(delivered ? 'Verified' : missing)
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })

  it('keeps the current turn separate from loaded history and reuses the timeline without a composer', async () => {
    const latest = turn('parent2', 'agent', 'Parent answer')
    const older = turn('parent1', 'agent', 'Earlier answer')
    applySubagent(latest, { version: 1, id: 'shared', name: 'Check assets', status: 'completed', prompt: 'Compare paths', result: 'Use relative paths.', toolId: 't', toolTitle: 'Compare routes', toolStatus: 'completed', toolOutput: '200 OK' })
    applySubagent(older, { version: 1, id: 'shared', name: 'Prior check', status: 'failed', result: 'No such file.' })
    hasOlder.value = true
    turns.value = [older, latest]
    const wrapper = mountPane(pages, { ReviewShell: false, AgentTimeline: false })
    try {
      await flushPromises()
      const rows = () => wrapper.findAll('[data-testid="subagent-row"]')
      const detail = () => wrapper.get('[data-testid="subagent-chat"]')
      const summaries = wrapper.findAll('[data-testid="subagents-inline"]')
      expect(summaries).toHaveLength(2)
      await summaries[1]!.trigger('click')
      expect(rows()).toHaveLength(1)
      expect(rows()[0]!.text()).toContain('Check assets')
      await wrapper.get('[data-testid="subagents-all"]').trigger('click')
      expect(rows()).toHaveLength(2)
      expect(wrapper.find('[data-testid="subagents-older"]').exists()).toBe(true)
      await rows()[0]!.trigger('click')
      expect(detail().text()).toContain('Compare paths')
      expect(detail().get('[data-testid="conversation-agent-message"]').text()).toContain('Use relative paths.')
      expect(detail().find('textarea, input, [contenteditable="true"]').exists()).toBe(false)
      expect(wrapper.findAll('[data-testid="conversation-input"]')).toHaveLength(1)
      await detail().get('[data-testid="agent-timeline-elapsed"]').trigger('click')
      await detail().get('[data-testid="agent-tool-row-toggle"]').trigger('click')
      expect(detail().get('[data-testid="agent-tool-output"]').text()).toBe('200 OK')
      await detail().trigger('keydown', { key: 'Escape' })
      expect(rows()).toHaveLength(2)
      await rows()[1]!.trigger('click')
      expect(detail().text()).toContain('No such file.')
      expect(detail().find('[data-testid="agent-timeline-elapsed"]').exists()).toBe(false)
      expect(detail().find('[data-chat-message-id]').exists()).toBe(false)
      await detail().get('[data-testid="subagent-back"]').trigger('click')
      await rows()[0]!.trigger('click')
      expect(detail().get('[data-testid="agent-tool-output"]').text()).toBe('200 OK')
      expect(wrapper.emitted('selectSide')?.every(args => args[0] === '')).toBe(true)
      turns.value = []
      await flushPromises()
      expect(wrapper.find('[data-testid="subagent-chat"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="subagents-inline"]').exists()).toBe(false)
    } finally {
      hasOlder.value = false
      turns.value = []
      wrapper.unmount()
    }
  })

  it('keeps the switcher and return list scoped when opening another turn’s tab, with distinct labels', async () => {
    const older = turn('before', 'agent', 'First reply')
    const latest = turn('after', 'agent', 'Last reply')
    for (const parent of [older, latest]) {
      applySubagent(parent, { version: 1, id: 'shared', name: 'Check', status: 'running' })
      applySubagent(parent, { version: 1, id: 'other', status: 'running' })
    }
    turns.value = [older, latest]
    const wrapper = mountPane(pages, { ReviewShell: false, teleport: true })
    try {
      await flushPromises()
      const summaries = wrapper.findAll('[data-testid="subagents-inline"]')
      const rows = () => wrapper.findAll('[data-testid="subagent-row"]')
      const tabs = () => wrapper.findAll('[data-testid="subagent-tab"]')
      const options = () => wrapper.findAll('[data-testid="subagent-switch-option"]').map(item => item.text())
      const unnamed = catalogText(pages, 'pages.conversation.subagents.unnamed')
      await summaries[0]!.trigger('click')
      expect(rows().map(row => row.text())).toEqual(['Check · 1', unnamed + ' · 1'])
      await rows()[0]!.trigger('click')
      await wrapper.get('[data-testid="subagent-switch-trigger"]').trigger('click')
      expect(options()).toEqual(['Check · 1', unnamed + ' · 1'])
      await wrapper.get('[data-testid="subagent-switch-trigger"]').trigger('click')
      await summaries[1]!.trigger('click')
      await rows()[0]!.trigger('click')
      expect(tabs().map(tab => tab.text())).toEqual(['Check · 1', 'Check · 2'])
      await tabs()[0]!.trigger('click')
      await wrapper.get('[data-testid="subagent-back"]').trigger('click')
      expect(rows().map(row => row.text())).toEqual(['Check · 1', unnamed + ' · 1'])
      await tabs()[1]!.trigger('click')
      await wrapper.get('[data-testid="subagent-switch-trigger"]').trigger('click')
      expect(options()).toEqual(['Check · 2', unnamed + ' · 2'])
      expect(wrapper.emitted('selectSide')?.every(args => args[0] === '')).toBe(true)
    } finally {
      turns.value = []
      wrapper.unmount()
    }
  })

  it('keeps subagents launched from a side conversation scoped to that conversation', async () => {
    const side = turn('side-turn', 'agent', 'Working')
    applySubagent(side, { version: 1, id: 'checker', name: 'Review', status: 'running' })
    turns.value = [side]
    const wrapper = mountPane(pages, { ReviewShell: false })
    try {
      await wrapper.setProps({ side: true })
      await wrapper.get('[data-testid="subagents-inline"]').trigger('click')
      await wrapper.get('[data-testid="subagent-row"]').trigger('click')
      const status = () => wrapper.get('[data-testid="subagent-status"]').text()
      expect(status()).toBe(catalogText(pages, 'pages.conversation.subagents.status.running'))
      applySubagent(turns.value[0]!, { version: 1, id: 'checker', status: 'cancelled' })
      await flushPromises()
      expect(status()).toBe(catalogText(pages, 'pages.conversation.subagents.status.cancelled'))
      await wrapper.get('[data-testid="subagent-back"]').trigger('click')
      await wrapper.get('[data-testid="subagents-back"]').trigger('click')
      expect(wrapper.find('[data-testid="subagents-list"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="conversation-input"]').exists()).toBe(true)
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })

  it('keeps the open detail and its turn filter through a receipt and history refresh', async () => {
    const draft = emptyAgentTurn('live:local', true)
    const previous = emptyAgentTurn('a:reply:older', false)
    applySubagent(previous, { version: 1, id: 'child', name: 'Older', status: 'completed', result: 'Past' })
    applySubagent(draft, { version: 1, id: 'child', name: 'Active', status: 'running', prompt: 'Review' })
    turns.value = [previous, draft]
    const wrapper = mountPane(pages, { ReviewShell: false, AgentTimeline: false })
    try {
      await flushPromises()
      await wrapper.findAll('[data-testid="subagents-inline"]')[1]!.trigger('click')
      await wrapper.get('[data-testid="subagent-row"]').trigger('click')
      const detail = () => wrapper.get('[data-testid="subagent-chat"]')
      const original = detail().element
      expect(detail().text()).toContain('Active')
      turns.value = bindTurnIdentity(turns.value, 'local', { localId: 'local', serverId: 'server', started: true, images: [] }).turns
      await flushPromises()
      expect(detail().element).toBe(original)
      const saved = { ...emptyAgentTurn('a:reply:server', false), turnId: 'server', finalized: true }
      applySubagent(saved, { version: 1, id: 'child', name: 'Active', status: 'completed', result: 'Finished' })
      for (let i = 0; i < 2; i++) {
        turns.value = reconcileTranscript([previous, saved], turns.value, [], '', '').turns
        await flushPromises()
        expect(detail().element).toBe(original)
        expect(detail().text()).toContain('Finished')
      }
      await wrapper.get('[data-testid="subagent-back"]').trigger('click')
      expect(wrapper.findAll('[data-testid="subagent-row"]')).toHaveLength(1)
      expect(wrapper.get('[data-testid="subagent-row"]').text()).toContain('Active')
    } finally {
      wrapper.unmount()
      turns.value = []
    }
  })
})
