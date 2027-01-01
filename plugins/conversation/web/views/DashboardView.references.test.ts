// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  createConversation: vi.fn(),
  searchLaunchReferences: vi.fn(),
  sendConversationTurn: vi.fn(),
}))

vi.mock('@plugins/identity/web/contracts/useInstallationContext', async () => {
  const { ref } = await import('vue')
  const installation = ref({ name: '工作区', description: '', variables: [] })
  return {
    useInstallationContext: () => ({
      installation,
      ensureLoaded: async () => installation.value,
      reload: async () => installation.value,
    }),
  }
})
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/dashboard', meta: {} }),
  useRouter: () => ({ push: mocks.push, resolve: (path: string) => ({ path }) }),
  loadRouteLocation: vi.fn(async () => undefined),
  RouterLink: { props: ['to'], template: '<a><slot /></a>' },
}))
vi.mock('@/plugins/api/composables/useToast', () => ({ useToast: () => ({ warn: vi.fn(), error: vi.fn(), success: vi.fn() }) }))
vi.mock('@plugins/agent/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/agent/web/contracts/client')>('@plugins/agent/web/contracts/client')
  return {
    ...actual,
    api: {
      listAgents: vi.fn(async () => [
        { name: 'Conversation', acpBackend: 'cursor' },
        { name: 'clarifier', capabilities: { interaction: 'clarify', tools: ['ask_question'] } },
      ]),
      listModelConfigurations: vi.fn(async () => ({ items: [] })),
      listModelConnections: vi.fn(async () => ({ items: [] })),
      listCredentials: vi.fn(async () => ({ items: [] })),
      cliModels: vi.fn(async () => ({ models: [] })),
    },
  }
})
vi.mock('@plugins/conversation/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/conversation/web/contracts/client')>('@plugins/conversation/web/contracts/client')
  return {
    ...actual,
    api: {
      sendConversationTurn: mocks.sendConversationTurn,
      listConversations: vi.fn(async () => ({ items: [], maxSandboxes: 5 })),
      createConversation: mocks.createConversation,
    },
  }
})
vi.mock('@plugins/reference/web/contracts/client', () => ({ client: { launch: mocks.searchLaunchReferences } }))
vi.mock('@plugins/projects/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/projects/web/contracts/client')>('@plugins/projects/web/contracts/client')
  return {
    ...actual,
    api: {
      listProjects: vi.fn(async () => ({
        projects: [
          {
            id: 'f',
            name: 'web',
            defaultSpaceId: 's',
            spaces: [{ id: 's', kind:'default',taskId:'baseline',revision:1,projectId: 'f', ready: true, repos: [{ repositoryId: 'p1' }] }],
          },
        ],
      })),
      listRepositories: vi.fn(async () => [
        { id: 'p1', name: 'web', repoUrl: 'https://github.com/acme/web.git', defaultBranch: 'main' },
      ]),
      createSpace: vi.fn(async () => ({ id: 'independent', projectId: 'f', name: 'Task', kind:'default',taskId:'independent',revision:1, ready: true, repos: [] })),
    },
  }
})

import { referenceSource } from '../contracts/referenceSources'
import { discardDrafts } from '../contracts/sessionDrafts'
import DashboardView from './DashboardView.vue'
import { withoutReference } from '@/test/plugins'

function mountDashboard() {
  return mount(DashboardView, {
    attachTo: document.body,
    global: {
      plugins: [
        createI18n({
          legacy: false,
          locale: 'zh-CN',
          missingWarn: false,
          fallbackWarn: false,
          messages: { 'zh-CN': { ...common, ...pages } },
        }),
      ],
      stubs: { AppModal: true, Teleport: false, HomeYumeCharacter: true },
    },
  })
}

async function typeAt(w: ReturnType<typeof mountDashboard>, value: string) {
  const ta = w.get('[data-testid="home-input"]')
  await ta.setValue(value)
  ;(ta.element as HTMLTextAreaElement).setSelectionRange(value.length, value.length)
  await ta.trigger('input')
  await new Promise((r) => setTimeout(r, 300))
  await flushPromises()
}

beforeEach(() => {
  discardDrafts()
  localStorage.clear()
  localStorage.setItem('grasp.home.lastConversationAgent', 'Conversation')
  Element.prototype.scrollIntoView = vi.fn()
  mocks.createConversation.mockReset()
  mocks.createConversation.mockResolvedValue({
    id: 'new',
    agentName: 'Conversation',
    status: 'starting',
    title: '',
    createdAt: '',
    updatedAt: '',
  })
  mocks.searchLaunchReferences.mockReset()
  mocks.searchLaunchReferences.mockImplementation(async (p: { lane: string }) =>
    p.lane === 'conversation'
      ? { lane: 'conversation', items: [{ kind: 'conversation', target: 's2', title: '登录重构', status: 'closed' }] }
      : {
          lane: p.lane,
          items:
            p.lane === 'github'
              ? [
                  {
                    kind: 'github_issue',
                    target: 'acme/web#3',
                    title: 'Bug',
                    state: 'open',
                    url: 'u',
                    comments: 0,
                    repo: 'acme/web',
                    number: 3,
                  },
                ]
              : [],
        },
  )
})
afterEach(() => {
  document.body.innerHTML = ''
})

describe('home Conversation composer @ references', () => {
  it.skipIf(withoutReference)(
    'searches with the picked agent and repositories and starts the session with the references',
    async () => {
      const w = mountDashboard()
      await flushPromises()
      await typeAt(w, '参考 @登')
      expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(true)
      expect(mocks.searchLaunchReferences).toHaveBeenCalledWith(
        expect.objectContaining({ lane: 'conversation', q: '登', agent: 'Conversation', repositories: ['p1'] }),
        expect.anything(),
      )
      const ta = w.get('[data-testid="home-input"]')
      await ta.trigger('keydown', { key: 'ArrowDown' })
      await ta.trigger('keydown', { key: 'Enter' })
      await flushPromises()
      expect((ta.element as HTMLTextAreaElement).value).toBe('参考 @登录重构 ')
      expect(w.findAll('[data-testid="home-composer-references"] [data-testid="conversation-reference-chip"]').length).toBe(1)

      await w.get('[data-testid="home-send"]').trigger('click')
      await flushPromises()
      expect(mocks.createConversation).toHaveBeenCalledWith(
        expect.objectContaining({ agentName: 'Conversation', projectId: 'f', spaceId: 'independent' }),
      )
      expect(mocks.sendConversationTurn).toHaveBeenCalledWith(
        'new',
        expect.objectContaining({ text: '参考 @登录重构 ', references: [{ kind: 'conversation', target: 's2' }] }),
      )
      expect((ta.element as HTMLTextAreaElement).value).toBe('')
    },
  )

  it.skipIf(withoutReference)('opens the picker once an IME composition that typed @ ends', async () => {
    const w = mountDashboard()
    await flushPromises()
    const ta = w.get('[data-testid="home-input"]')
    await ta.trigger('compositionstart')
    await ta.setValue('参考 @')
    ;(ta.element as HTMLTextAreaElement).setSelectionRange(4, 4)
    await ta.trigger('input')
    await new Promise((r) => setTimeout(r, 300))
    await flushPromises()
    expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(false)

    await ta.trigger('compositionend')
    await new Promise((r) => setTimeout(r, 300))
    await flushPromises()
    expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(true)
  })

  it.skipIf(withoutReference)('opens right after Chinese text and keeps the prefix when picking', async () => {
    const w = mountDashboard()
    await flushPromises()
    await typeAt(w, '打完@')
    expect(w.find('[data-testid="conversation-reference-picker"]').exists()).toBe(true)
    const ta = w.get('[data-testid="home-input"]')
    await ta.trigger('keydown', { key: 'ArrowDown' })
    await ta.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect((ta.element as HTMLTextAreaElement).value).toBe('打完 @登录重构 ')
    expect(w.findAll('[data-testid="home-composer-references"] [data-testid="conversation-reference-chip"]').length).toBe(1)

    await w.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(mocks.sendConversationTurn).toHaveBeenCalledWith(
      'new',
      expect.objectContaining({ text: '打完 @登录重构 ', references: [{ kind: 'conversation', target: 's2' }] }),
    )
  })

  it.skipIf(withoutReference)(
    'offers references from the + menu and turns pasted links into #n for the picked repo',
    async () => {
      const w = mountDashboard()
      await flushPromises()
      await w.get('[data-testid="home-plus"]').trigger('click')
      if (!referenceSource('github_issue')) {
        expect(w.find('[data-testid="home-plus-github"]').exists()).toBe(false)
        await w.get('[data-testid="home-plus-session"]').trigger('click')
        await vi.waitFor(() => expect(w.find('[data-testid="conversation-reference-option-s2"]').exists()).toBe(true))
        expect(mocks.searchLaunchReferences.mock.calls.map(([params]) => params.lane)).not.toContain('github')
        return
      }
      await w.get('[data-testid="home-plus-github"]').trigger('click')
      await new Promise((r) => setTimeout(r, 300))
      await flushPromises()
      await w.get('[data-testid="conversation-reference-option-acme/web#3"]').trigger('click')
      await flushPromises()
      const el = w.get('[data-testid="home-input"]').element as HTMLTextAreaElement
      expect(el.value).toBe('@acme/web#3 ')

      el.setSelectionRange(el.value.length, el.value.length)
      const paste = new Event('paste', { cancelable: true }) as ClipboardEvent
      Object.defineProperty(paste, 'clipboardData', {
        value: { getData: () => 'https://github.com/acme/web/pull/9', items: [], files: [] },
      })
      el.dispatchEvent(paste)
      await flushPromises()
      expect(el.value).toBe('@acme/web#3 @acme/web#9 ')

      await w.get('[data-testid="home-send"]').trigger('click')
      await flushPromises()
      expect(mocks.sendConversationTurn).toHaveBeenCalledWith(
        'new',
        expect.objectContaining({
          references: [
            { kind: 'github_issue', target: 'acme/web#3' },
            { kind: 'github_pr', target: 'acme/web#9' },
          ],
        }),
      )
    },
  )
})
