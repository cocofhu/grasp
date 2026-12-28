// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/plugins/api/shared/i18n'
import { loadAppMessages } from '@/test/appMessages'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { api } from '../../contracts/client'
import { useConversations } from '../../contracts/useConversations'
import { deliveries, drafts, homeSubmissions } from '../../contracts/sessionDrafts'
import { useSidebarPins } from '../../contracts/sidebarPins'
import ConversationShell from './ConversationShell.vue'

const component = { render: () => null }
const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/conversations/:id', name: 'conversation-session', component }, { path: '/dashboard', component }],
})
const main: Conversation = {
  id: 'main', userId: 'test', projectId: 'p', spaceId: 'w', title: 'Main', agentName: 'agent',
  status: 'running', restarts: 0, createdAt: '', updatedAt: '', busy: false, waiting: 0,
}
const side = { ...main, id: 'side', title: 'Review', sourceSessionId: main.id }
const other = { ...main, id: 'other', spaceId: 'other' }
const store = useConversations()
const auth = useAuth()
const confirm = '[data-testid="conversation-delete-confirm"]'
function show(session: Conversation, isSide = false) {
  store.requestDelete(session, isSide)
  return mount(ConversationShell, { global: { plugins: [i18n, router], stubs: { teleport: true } } })
}

beforeAll(() => loadAppMessages())
beforeEach(async () => {
  auth.setUser({ username: main.userId, expiresAt: '2099-01-01T00:00:00Z' })
  store.sessions.value = [main, side, other]
  await router.push('/conversations/main')
})
afterEach(() => {
  vi.restoreAllMocks()
  auth.clearUser()
})

describe('conversation deletion', () => {
  it('closes once and removes only confirmed sessions, drafts, pending deliveries and pins', async () => {
    const close = vi.spyOn(api, 'closeConversation').mockResolvedValue({ ...main, status: 'closed' })
    const remove = vi.spyOn(api, 'deleteConversation').mockResolvedValue({ ok: true, deletedSessionIds: ['main', 'side'] })
    const draft = { text: 'unsent', tokens: [], images: [], picks: [] }
    for (const id of ['main', 'side', 'side:main', 'other']) drafts.set(id, draft)
    deliveries.value.set('side', [{ id: 'pending', draft }])
    homeSubmissions.set('side:main', { id: 'attempt', snapshot: draft, pending: false })
    const pins = useSidebarPins()
    pins.pin('conversation:main')
    const wrapper = show(main)
    try {
      await Promise.all([wrapper.get(confirm).trigger('click'), wrapper.get(confirm).trigger('click')])
      await flushPromises()
      expect(close).toHaveBeenCalledExactlyOnceWith('main')
      expect(remove).toHaveBeenCalledExactlyOnceWith('main')
      expect(store.sessions.value.map(row => row.id)).toEqual(['other'])
      expect([...drafts.keys()]).toEqual(['other'])
      expect(deliveries.value.has('side')).toBe(false)
      expect(homeSubmissions.has('side:main')).toBe(false)
      expect(pins.isPinned('conversation:main')).toBe(false)
      expect(router.currentRoute.value.path).toBe('/dashboard')
      expect(store.deleteTarget.value).toBeNull()
    } finally {
      wrapper.unmount()
    }
  })

  it('leaves the current route alone when a different row is deleted', async () => {
    const close = vi.spyOn(api, 'closeConversation')
    vi.spyOn(api, 'deleteConversation').mockResolvedValue({ ok: true, deletedSessionIds: ['other'] })
    const closed = { ...other, status: 'closed' as const }
    store.upsert(closed)
    const wrapper = show(closed)
    try {
      await wrapper.get(confirm).trigger('click')
      await flushPromises()
      expect(close).not.toHaveBeenCalled()
      expect(router.currentRoute.value.path).toBe('/conversations/main')
      expect(store.sessions.value.map(row => row.id)).toEqual(['main', 'side'])
    } finally {
      wrapper.unmount()
    }
  })

  it('keeps the dialog open on failure and never deletes a side whose close failed', async () => {
    const close = vi.spyOn(api, 'closeConversation').mockRejectedValueOnce(new Error('busy')).mockResolvedValue({ ...side, status: 'closed' })
    const remove = vi.spyOn(api, 'deleteConversation').mockResolvedValue({ ok: true, deletedSessionIds: ['side'] })
    vi.spyOn(api, 'listConversations').mockResolvedValue({ sessions: [main, side, other], maxSandboxes: 5 })
    const wrapper = show(side, true)
    try {
      await wrapper.get(confirm).trigger('click')
      await flushPromises()
      expect(wrapper.get('[role="alert"]').text()).toBeTruthy()
      expect(remove).not.toHaveBeenCalled()
      expect(store.sessions.value).toHaveLength(3)
      await wrapper.get(confirm).trigger('click')
      await flushPromises()
      expect(close).toHaveBeenCalledTimes(2)
      expect(remove).toHaveBeenCalledExactlyOnceWith('side')
      expect(store.sessions.value.map(row => row.id)).toEqual(['main', 'other'])
      expect(router.currentRoute.value.path).toBe('/conversations/main')
    } finally {
      wrapper.unmount()
    }
  })
})
