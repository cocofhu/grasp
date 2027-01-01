// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { computed, h, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ConversationTurn } from '../../lib/conversation/acpTurn'

const box = vi.hoisted(() => ({
  send: vi.fn(async (..._args: unknown[]) => true),
  search: vi.fn(),
  turns: undefined as undefined | import('vue').Ref<ConversationTurn[]>,
  queued: undefined as undefined | import('vue').Ref<unknown[]>,
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
  RouterLink: { props: ['to'], setup: (props: { to: string }, { slots }: { slots: { default?: () => unknown } }) => () => h('a', { href: props.to }, slots.default?.() as never) },
}))
vi.mock('@plugins/agent/web/contracts/client', () => ({
  api: {
    listAgents: vi.fn(async () => []),
    listModelConfigurations: vi.fn(async () => ({ items: [] })),
    listModelConnections: vi.fn(async () => ({ items: [] })),
    cliModels: vi.fn(async () => ({ models: [] })),
  },
}))
vi.mock('@plugins/reference/web/contracts/client', () => ({ client: { session: box.search } }))
vi.mock('../../lib/conversation/useSessionModelCatalog', () => ({
  useSessionModelCatalog: () => ({
    choices: ref([]),
    ready: ref(true),
    blocked: ref(false),
    configLoaded: ref(false),
    catalogConfirmed: ref(false),
    defaultConfigurationId: ref(''),
    modelInConfiguration: () => undefined,
  }),
}))
vi.mock('../../contracts/useConversations', () => ({ useConversations: () => ({ sessions: ref([]), loaded: ref(true), upsert: vi.fn(), remove: vi.fn() }) }))
vi.mock('../../lib/conversation/useConversationChat', () => ({
  useConversationChat: () => ({
    openingTitle: ref(''),
    openingId: ref(''),
    session: ref({
      id: 's1', title: 'Conversation', agentName: 'Coder', status: 'running', projectId: 'shop',
      repos: [{ position: 0, repositoryId: 'p1', name: 'web', repoUrl: 'https://github.com/acme/web.git', repoDirName: 'web', branch: 'main' }],
    }),
    turns: box.turns,
    queued: box.queued,
    displayQueued: box.queued,
    busy: ref(false),
    steerable: ref(false),
    phase: ref(''),
    link: ref('open'),
    loading: ref(false),
    loadError: ref(''),
    actionError: ref(''),
    status: ref('running'),
    sandboxPaused: ref(false),
    sandboxWaking: ref(false),
    closed: computed(() => false),
    canSend: computed(() => true),
    currentModelId: ref(''),
    currentReasoningEffort: ref(''),
    modelChangePending: ref(false),
    setCurrentReasoningEffort: vi.fn(),
    load: vi.fn(),
    send: box.send,
    setCurrentModel: vi.fn(),
    removeQueued: vi.fn(),
  }),
}))

import ConversationPane from './ConversationPane.vue'
import pages from '@/locales/zh-CN/pages.json'
import { referenceSource } from '../../contracts/referenceSources'
import { withoutReference } from '@/test/plugins'

box.turns = ref<ConversationTurn[]>([])
box.queued = ref<unknown[]>([])

function mountPane() {
  return mount(ConversationPane, {
    attachTo: document.body,
    props: { sessionId: 's1' },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': pages } })],
      stubs: {
        Icon: true,
        ReviewShell: { template: '<div><slot name="actions" /><slot name="sidebar" /></div>' },
        ConversationStage: true,
        AgentTimeline: true,
        ConversationStartupCard: true,
        ConversationLimitModal: true,
        AppModal: true,
        ChatImagePreviewModal: true,
        ConversationModelSelect: true,
        ChatMessageRail: true,
      },
    },
  })
}

async function type(w: ReturnType<typeof mountPane>, value: string, caret = value.length) {
  const ta = w.find('textarea')
  const el = ta.element as HTMLTextAreaElement
  await ta.setValue(value)
  el.setSelectionRange(caret, caret)
  await ta.trigger('input')
  await new Promise((r) => setTimeout(r, 160))
  await flushPromises()
}

function key(w: ReturnType<typeof mountPane>, k: string, extra: KeyboardEventInit = {}) {
  return w.find('textarea').trigger('keydown', { key: k, ...extra })
}

beforeEach(() => {
  box.send.mockClear()
  box.search.mockReset()
  box.search.mockImplementation(async (_id: string, p: { lane: string }) =>
    p.lane === 'conversation'
      ? { lane: 'conversation', items: [{ kind: 'conversation', target: 's2', title: '登录重构', status: 'closed' }] }
      : { lane: p.lane, items: p.lane === 'github' ? [{ kind: 'github_pr', target: 'acme/web#7', title: 'Fix', state: 'open', url: 'u', comments: 0, repo: 'acme/web', number: 7 }] : [] })
  Element.prototype.scrollIntoView = vi.fn()
  box.turns!.value = []
  box.queued!.value = []
})

describe('ConversationPane @ references', () => {
  it.skipIf(withoutReference)('opens the picker on @, picks with the keyboard and sends the reference', async () => {
    const w = mountPane()
    await type(w, '看看 @登')
    expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(true)
    expect(box.search).toHaveBeenCalledWith('s1', expect.objectContaining({ lane: 'conversation', q: '登' }), expect.anything())

    await key(w, 'Tab')
    await key(w, 'Tab', { shiftKey: true })
    await key(w, 'ArrowDown')
    await key(w, 'Enter')
    await flushPromises()
    const ta = w.find('textarea').element as HTMLTextAreaElement
    expect(ta.value).toBe('看看 @登录重构 ')
    expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(false)
    expect(w.findAll('[data-testid="conversation-composer-references"] [data-testid="conversation-reference-chip"]').length).toBe(1)

    await key(w, 'Enter')
    await flushPromises()
    expect(box.send).toHaveBeenCalledWith('看看 @登录重构 ', [], [{ kind: 'conversation', target: 's2', title: '登录重构' }], [], expect.any(Object))
    expect(ta.value).toBe('')
  })

  it('Enter without a highlight sends the typed text; Escape dismisses the picker', async () => {
    const w = mountPane()
    await type(w, 'mail me@x')
    expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(false)
    await type(w, 'a @b')
    await key(w, 'Escape')
    expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(false)
    await key(w, 'Enter')
    await flushPromises()
    expect(box.send).toHaveBeenCalledWith('a @b', [], [], [], expect.any(Object))
  })

  it.skipIf(withoutReference)('turns a pasted GitHub URL into a short #n token and drops it on edit', async () => {
    const w = mountPane()
    const ta = w.find('textarea')
    const el = ta.element as HTMLTextAreaElement
    el.setSelectionRange(0, 0)
    const paste = new Event('paste', { cancelable: true }) as ClipboardEvent
    Object.defineProperty(paste, 'clipboardData', { value: { getData: () => 'https://github.com/acme/web/pull/7', items: [], files: [] } })
    el.dispatchEvent(paste)
    await flushPromises()
    if (!referenceSource('github_pr')) {
      expect(paste.defaultPrevented).toBe(false)
      expect(w.find('[data-testid="conversation-reference-chip"]').exists()).toBe(false)
      return
    }
    expect(paste.defaultPrevented).toBe(true)
    expect(el.value).toBe('@#7 ')
    expect(w.find('[data-testid="conversation-reference-chip"]').text()).toContain('#7')

    el.setSelectionRange(3, 3)
    await key(w, 'Backspace')
    await flushPromises()
    expect(el.value).toBe(' ')
    expect(w.find('[data-testid="conversation-composer-references"]').exists()).toBe(false)
  })

  it.skipIf(withoutReference)('turns several pasted links into tokens and keeps those past the limit as text', async () => {
    const w = mountPane()
    const el = w.find('textarea').element as HTMLTextAreaElement
    el.setSelectionRange(0, 0)
    const urls = [184, 132, 135, 136, 137, 138].map((n) => `https://github.com/acme/web/pull/${n}`)
    const paste = new Event('paste', { cancelable: true }) as ClipboardEvent
    Object.defineProperty(paste, 'clipboardData', { value: { getData: () => urls.join('\n'), items: [], files: [] } })
    el.dispatchEvent(paste)
    await flushPromises()
    if (!referenceSource('github_pr')) {
      expect(paste.defaultPrevented).toBe(false)
      expect(el.value).toBe('')
      return
    }
    expect(paste.defaultPrevented).toBe(true)
    expect(el.value).toBe(`@#184 @#132 @#135 @#136 @#137 ${urls[5]}`)
    expect(w.findAll('[data-testid="conversation-reference-chip"]').map((c) => c.text())).toEqual(['#184', '#132', '#135', '#136', '#137'].map((n) => expect.stringContaining(n)))
  })

  it.skipIf(!referenceSource('artifact'))('sends a pasted Discussion and a selected artifact together', async () => {
    const defaultSearch = box.search.getMockImplementation()!
    box.search.mockImplementation(async (id, params) => params.lane === 'artifact'
      ? { lane: 'artifact', items: [{ kind: 'artifact', target: 'art-design', title: 'design.md', fileKind: 'markdown' }], total: 1 }
      : defaultSearch(id, params))
    const w = mountPane()
    const el = w.get('textarea').element as HTMLTextAreaElement
    const paste = new Event('paste', { cancelable: true }) as ClipboardEvent
    Object.defineProperty(paste, 'clipboardData', { value: { getData: () => 'https://github.com/acme/web/discussions/24#discussioncomment-7', items: [], files: [] } })
    el.dispatchEvent(paste)
    await flushPromises()
    await w.get('[data-testid="conversation-plus"]').trigger('click')
    await w.get('[data-testid="conversation-plus-artifact"]').trigger('click')
    await new Promise((resolve) => setTimeout(resolve, 160))
    await w.get('[data-testid="conversation-reference-option-art-design"]').trigger('click')
    await key(w, 'Enter')
    if (!referenceSource('github_discussion')) {
      expect(paste.defaultPrevented).toBe(false)
      expect(box.send).toHaveBeenCalledWith('@design.md ', [], [{ kind: 'artifact', target: 'art-design', title: 'design.md' }], [], expect.any(Object))
      return
    }
    expect(box.send).toHaveBeenCalledWith('@#24 @design.md ', [], [
      { kind: 'github_discussion', target: 'acme/web#24', title: '' },
      { kind: 'artifact', target: 'art-design', title: 'design.md' },
    ], [], expect.any(Object))
  })

  it.skipIf(withoutReference)('opens the picker from the + menu, and chips can be removed', async () => {
    const w = mountPane()
    await w.find('[data-testid="conversation-plus"]').trigger('click')
    const github = !!referenceSource('github_issue')
    expect(w.find('[data-testid="conversation-plus-github"]').exists()).toBe(github)
    await w.get(`[data-testid="conversation-plus-${github ? 'github' : 'session'}"]`).trigger('click')
    await flushPromises()
    expect(w.get(`[data-testid="conversation-reference-tab-${github ? 'issue' : 'conversation'}"]`).classes()).toContain('ref-picker__tab--on')
    if (github) await w.get('[data-testid="conversation-reference-tab-pr"]').trigger('click')
    const selector = `[data-testid="conversation-reference-option-${github ? 'acme/web#7' : 's2'}"]`
    await vi.waitFor(() => expect(w.find(selector).exists()).toBe(true))
    await w.get(selector).trigger('click')
    await flushPromises()
    const el = w.find('textarea').element as HTMLTextAreaElement
    expect(el.value).toBe(github ? '@#7 ' : '@登录重构 ')
    expect(w.find('[data-testid="conversation-send"]').attributes('disabled')).toBeUndefined()
    el.setSelectionRange(el.value.length - 1, el.value.length - 1)
    await key(w, 'Backspace')
    await flushPromises()
    expect(el.value).toBe(' ')
    expect(w.find('[data-testid="conversation-composer-references"]').exists()).toBe(false)
  })

  it.skipIf(withoutReference)('renders reference chips on history turns and queued rows', async () => {
    box.turns!.value = [{
      id: 'u1', role: 'user', text: '看看 @登录重构 和 @design.md', streaming: false, steps: [], plan: [],
      references: [{ id: 'ref-1', kind: 'conversation', target: 's2', title: '登录重构', messages: 4 }, { id: 'ref-2', kind: 'github_pr', target: 'acme/web#9', title: 'Fix', state: 'open' },
        { id: 'ref-3', kind: 'artifact', target: 'art-design', title: 'design.md', anchor: '2' }],
    } as unknown as ConversationTurn]
    box.queued!.value = [{ id: 'q1', text: '', images: [], references: [{ kind: 'github_issue', target: 'acme/web#3', title: 'Bug', access: 'denied', error: 'forbidden' }] }]
    const w = mountPane()
    await flushPromises()
    const chip = w.find('.chat-user-message [data-testid="conversation-reference-chip"]')
    expect(chip.attributes('href')).toBe('/conversations/s2')
    expect(chip.attributes('title')).toContain('4 条消息')
    if (referenceSource('artifact')) {
      expect(w.find('.chat-user-message').text()).toBe('看看 登录重构 和 design.md')
      expect(w.get('a.ref-chip--artifact').attributes('href')).toContain('/api/artifacts/art-design/raw?revision=2')
    } else {
      expect(w.find('.chat-user-message').text()).toBe('看看 登录重构 和 @design.md')
      expect(w.find('a.ref-chip--artifact').exists()).toBe(false)
    }
    const aside = w.findAll('[data-testid="conversation-turn-references"] [data-testid="conversation-reference-chip"]')
    if (!referenceSource('github_pr')) {
      expect(aside).toHaveLength(0)
      expect(w.get('[data-testid="conversation-queue"] [data-testid="conversation-reference-text"]').text()).toBe('@Bug')
      return
    }
    expect(aside.map((c) => c.text())).toEqual(['#9'])
    const queued = w.find('[data-testid="conversation-queue"] [data-testid="conversation-reference-chip"]')
    expect(queued.text()).toContain('#3')
    expect(queued.attributes('title')).toContain('无权访问')
  })
})
