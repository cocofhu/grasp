// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  createSoloSession: vi.fn(),
  searchLaunchReferences: vi.fn(),
  sendSoloTurn: vi.fn(),
}))

vi.mock('@/lib/composables/useWorkspaceContext', async () => {
  const { ref } = await import('vue')
  const workspace = ref({ name: '工作区', description: '', variables: [] })
  return {
    useWorkspaceContext: () => ({
      workspace,
      ensureLoaded: async () => workspace.value,
      reload: async () => workspace.value,
    }),
  }
})
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/dashboard', meta: {} }),
  useRouter: () => ({ push: mocks.push }),
  RouterLink: { props: ['to'], template: '<a><slot /></a>' },
}))
vi.mock('@/lib/composables/useToast', () => ({ useToast: () => ({ warn: vi.fn(), error: vi.fn(), success: vi.fn() }) }))
vi.mock('@/lib/api/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api/api')>('@/lib/api/api')
  return {
    ...actual,
    api: {
      sendSoloTurn: mocks.sendSoloTurn,
      listProjects: vi.fn(async () => ({
        projects: [
          {
            id: 'f',
            name: 'web',
            defaultSpaceId: 's',
            spaces: [{ id: 's', projectId: 'f', ready: true, repos: [{ repositoryId: 'p1' }] }],
          },
        ],
      })),
      listAgents: vi.fn(async () => [
        { name: 'Solo', acpBackend: 'cursor' },
        { name: 'clarifier', capabilities: { interaction: 'clarify', tools: ['ask_question'] } },
      ]),
      listRepositories: vi.fn(async () => [
        { id: 'p1', name: 'web', repoUrl: 'https://github.com/acme/web.git', defaultBranch: 'main' },
      ]),
      listSoloSessions: vi.fn(async () => ({ items: [], maxSandboxes: 5 })),
      listModelConfigurations: vi.fn(async () => ({ items: [] })),
      listModelConnections: vi.fn(async () => ({ items: [] })),
      listCredentials: vi.fn(async () => ({ items: [] })),
      cliModels: vi.fn(async () => ({ models: [] })),
      createSoloSession: mocks.createSoloSession,
      searchLaunchReferences: mocks.searchLaunchReferences,
    },
  }
})

import { discardDrafts } from '@/lib/solo/sessionDrafts'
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
  localStorage.setItem('grasp.home.lastSoloAgent', 'Solo')
  Element.prototype.scrollIntoView = vi.fn()
  mocks.createSoloSession.mockReset()
  mocks.createSoloSession.mockResolvedValue({
    id: 'new',
    agentName: 'Solo',
    status: 'starting',
    title: '',
    createdAt: '',
    updatedAt: '',
  })
  mocks.searchLaunchReferences.mockReset()
  mocks.searchLaunchReferences.mockImplementation(async (p: { lane: string }) =>
    p.lane === 'solo'
      ? { lane: 'solo', items: [{ kind: 'solo', target: 's2', title: '登录重构', status: 'closed' }] }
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

describe('home Solo composer @ references', () => {
  it.skipIf(withoutReference)(
    'searches with the picked agent and repositories and starts the session with the references',
    async () => {
      const w = mountDashboard()
      await flushPromises()
      await typeAt(w, '参考 @登')
      expect(w.find('[data-testid="solo-reference-picker"]').exists()).toBe(true)
      expect(mocks.searchLaunchReferences).toHaveBeenCalledWith(
        expect.objectContaining({ lane: 'solo', q: '登', agent: 'Solo', repositories: ['p1'] }),
        expect.anything(),
      )
      const ta = w.get('[data-testid="home-input"]')
      await ta.trigger('keydown', { key: 'ArrowDown' })
      await ta.trigger('keydown', { key: 'Enter' })
      await flushPromises()
      expect((ta.element as HTMLTextAreaElement).value).toBe('参考 @登录重构 ')
      expect(w.findAll('[data-testid="home-composer-references"] [data-testid="solo-reference-chip"]').length).toBe(1)

      await w.get('[data-testid="home-send"]').trigger('click')
      await flushPromises()
      expect(mocks.createSoloSession).toHaveBeenCalledWith(
        expect.objectContaining({ agentName: 'Solo', projectId: 'f', spaceId: 's' }),
      )
      expect(mocks.sendSoloTurn).toHaveBeenCalledWith(
        'new',
        expect.objectContaining({ text: '参考 @登录重构 ', references: [{ kind: 'solo', target: 's2' }] }),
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
    expect(w.find('[data-testid="solo-reference-picker"]').exists()).toBe(false)

    await ta.trigger('compositionend')
    await new Promise((r) => setTimeout(r, 300))
    await flushPromises()
    expect(w.find('[data-testid="solo-reference-picker"]').exists()).toBe(true)
  })

  it.skipIf(withoutReference)('opens right after Chinese text and keeps the prefix when picking', async () => {
    const w = mountDashboard()
    await flushPromises()
    await typeAt(w, '打完@')
    expect(w.find('[data-testid="solo-reference-picker"]').exists()).toBe(true)
    const ta = w.get('[data-testid="home-input"]')
    await ta.trigger('keydown', { key: 'ArrowDown' })
    await ta.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect((ta.element as HTMLTextAreaElement).value).toBe('打完 @登录重构 ')
    expect(w.findAll('[data-testid="home-composer-references"] [data-testid="solo-reference-chip"]').length).toBe(1)

    await w.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(mocks.sendSoloTurn).toHaveBeenCalledWith(
      'new',
      expect.objectContaining({ text: '打完 @登录重构 ', references: [{ kind: 'solo', target: 's2' }] }),
    )
  })

  it.skipIf(withoutReference)(
    'offers references from the + menu and turns pasted links into #n for the picked repo',
    async () => {
      const w = mountDashboard()
      await flushPromises()
      await w.get('[data-testid="home-plus"]').trigger('click')
      await w.get('[data-testid="home-plus-github"]').trigger('click')
      await new Promise((r) => setTimeout(r, 300))
      await flushPromises()
      await w.get('[data-testid="solo-reference-option-acme/web#3"]').trigger('click')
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
      expect(mocks.sendSoloTurn).toHaveBeenCalledWith(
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
