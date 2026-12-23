// @vitest-environment happy-dom
import { defineComponent, nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/plugins/api/shared/i18n'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { api as identityApi } from '@plugins/identity/web/contracts/client'
import { api as projectsApi } from '@plugins/projects/web/contracts/client'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { useToast } from '@/plugins/api/composables/useToast'
import { drafts } from '@plugins/conversation/web/contracts/sessionDrafts'
import { useProjects } from './useProjects'
import { useHandoffNotifications } from '@plugins/conversation/web/contracts/useHandoffNotifications'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import { sandboxInfoToolbarEntry } from '@plugins/sandbox/web/contracts/sandboxInfoToolbar'

const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/conversations/:id', component: { render: () => null } }],
})
const global = { plugins: [i18n, router], stubs: { teleport: true } }
const source: Conversation = {
  id: 'source', projectId: 'f', spaceId: 's', userId: 'alice', title: 'Initial chat',
  agentName: 'Owner', status: 'running', restarts: 0, createdAt: '', updatedAt: '', busy: true, waiting: 0,
}
const target = { ...source, id: 'target', title: 'Code review', agentName: 'Reviewer', sourceSessionId: source.id }
const store = useConversations()
const toast = useToast()
const auth = useAuth()
const tree = useProjects()

function renderSandbox() {
  vi.spyOn(identityApi, 'sshGateway').mockResolvedValue({ enabled: false })
  const conversationActions = { close: vi.fn(), remove: vi.fn() }
  const wrapper = mount(sandboxInfoToolbarEntry.component, {
    props: { session: source, busy: false, paused: false, waking: false, conversationActions },
    global,
  })
  const open = () => wrapper.get('[data-testid="sandbox-info-toggle"]').trigger('click')
  const visible = () => wrapper.find('[data-testid="sandbox-info-panel"]').exists()
  return { wrapper, conversationActions, open, visible }
}

beforeAll(() => loadAppMessages())
beforeEach(async () => {
  auth.setUser({ username: 'alice', expiresAt: '2099-01-01T00:00:00Z' })
  await router.push('/conversations/source')
  vi.spyOn(conversationApi, 'sendConversationTurn')
  tree.save({
    id: 'f', revision: 1, name: 'Project', defaultSpaceId: 's',
    spaces: [{ id: 's', revision: 1, taskId: 'root', kind: 'default', projectId: 'f', name: 'Workspace', ready: true, repos: [] }],
  })
})
afterEach(() => {
  auth.clearUser()
  vi.restoreAllMocks()
})

describe('one-way agent handoffs', () => {
  it('baselines the first successful response and ignores returning or older history', async () => {
    const wrapper = mount(defineComponent({ setup() { useHandoffNotifications(); return () => null } }), { global })
    const old = { ...target, id: 'old', createdAt: '2025-01-01T00:00:00Z' }
    const recent = { ...target, id: 'recent', createdAt: '2025-01-02T00:00:00Z' }
    vi.spyOn(conversationApi, 'listConversations').mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ sessions: [old, recent], maxSandboxes: 1 })
    await store.refresh()
    expect(store.loaded.value).toBe(false)
    await store.refresh()
    await nextTick()
    expect(toast.toasts.value).toEqual([])
    store.remove(old.id)
    await nextTick()
    store.upsert(old)
    store.upsert({ ...old, id: 'archived' })
    store.upsert({ ...recent, id: 'closed', status: 'closed' })
    await nextTick()
    expect(toast.toasts.value).toEqual([])
    const fresh = { ...target, createdAt: '2025-01-03T00:00:00Z' }
    store.upsert(fresh)
    await nextTick()
    expect(toast.toasts.value).toHaveLength(1)
    store.remove(fresh.id)
    await nextTick()
    store.upsert(fresh)
    await nextTick()
    expect(toast.toasts.value).toEqual([])
    wrapper.unmount()
  })

  it('announces a new destination once, without navigation, sending or modifying a draft', async () => {
    const wrapper = mount(defineComponent({ setup() { useHandoffNotifications(); return () => null } }), { global })
    const previous = { ...target, id: 'old' }
    vi.spyOn(conversationApi, 'listConversations').mockResolvedValueOnce({ sessions: [source, previous], maxSandboxes: 1 })
    await store.refresh()
    expect(toast.toasts.value).toEqual([])
    drafts.set(source.id, { text: 'my draft', tokens: [], images: [], picks: [] })
    store.upsert(target)
    await nextTick()
    store.upsert({ ...target, busy: false })
    store.upsert({ ...target, sourceSessionId: undefined, id: 'manual' })
    await nextTick()
    expect(router.currentRoute.value.params.id).toBe(source.id)
    expect(toast.toasts.value).toHaveLength(1)
    const notice = toast.toasts.value[0]!
    expect(notice.message).toContain(target.agentName)
    toast.runAction(notice.id)
    await flushPromises()
    expect(router.currentRoute.value.params.id).toBe(target.id)
    expect(drafts.get(source.id)?.text).toBe('my draft')
    expect(drafts.has(target.id)).toBe(false)
    expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
    store.upsert({ ...target, id: 'another' })
    await nextTick()
    expect(toast.toasts.value).toHaveLength(1)
    auth.clearUser()
    expect(toast.toasts.value).toEqual([])
    wrapper.unmount()
  })

  it('opens handoff destinations from sandbox info and dismisses the panel without resending', async () => {
    const { wrapper, open, visible } = renderSandbox()
    expect(wrapper.find('[data-testid="handoff-target"]').exists()).toBe(false)
    store.upsert({ ...target, id: 'earlier' })
    store.upsert(target)
    store.upsert({ ...target, id: 'other', sourceSessionId: 'other-source' })
    await nextTick()
    expect(wrapper.findAll('button')).toHaveLength(1)
    expect(wrapper.find('[data-testid="handoff-target"]').exists()).toBe(false)
    await open()
    expect(wrapper.find('[data-testid="manual-handoff"]').exists()).toBe(false)
    const targets = wrapper.findAll('[data-testid="handoff-conversation"]')
    expect(targets).toHaveLength(2)
    await targets[0]!.trigger('click')
    await flushPromises()
    expect(visible()).toBe(false)
    expect(router.currentRoute.value.params.id).toBe(target.id)
    await open()
    await wrapper.findAll('[data-testid="handoff-conversation"]')[1]!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.params.id).toBe('earlier')
    await wrapper.setProps({ session: target })
    await open()
    expect(wrapper.find('[data-testid="handoff-conversation"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="handoff-return"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="handoff-recover"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="handoff-target"]').exists()).toBe(false)
    expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})

describe('conversation actions in sandbox info', () => {
  it('loads a missing workspace once when opening a chat directly without the sidebar', async () => {
    const projects = tree.projects.value
    tree.projects.value = []
    const list = vi.spyOn(projectsApi, 'listProjects').mockResolvedValue({ projects })
    const { wrapper, open } = renderSandbox()
    await open()
    await flushPromises()
    await wrapper.get('[data-testid="conversation-inspect"]').trigger('click')
    expect(tree.manager.value).toEqual({ kind: 'inspect', projectId: 'f', spaceId: 's' })
    await open()
    expect(wrapper.find('[data-testid="conversation-child"]').exists()).toBe(false)
    expect(list).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('dismisses the panel before managing the current workspace', async () => {
    const { wrapper, open, visible } = renderSandbox()
    await open()
    await wrapper.get('[data-testid="conversation-inspect"]').trigger('click')
    expect(visible()).toBe(false)
    expect(tree.manager.value).toEqual({ kind: 'inspect', projectId: 'f', spaceId: 's' })
    wrapper.unmount()
  })

  it('requests confirmation for close or delete independently of sandbox actions', async () => {
    const { wrapper, open, visible, conversationActions } = renderSandbox()
    await open()
    expect(wrapper.find('[data-testid="conversation-delete"]').exists()).toBe(false)
    await wrapper.get('[data-testid="conversation-close"]').trigger('click')
    expect(visible()).toBe(false)
    expect(conversationActions.close).toHaveBeenCalledOnce()
    expect(conversationActions.remove).not.toHaveBeenCalled()
    await wrapper.setProps({ session: { ...source, status: 'closed' } })
    await open()
    expect(wrapper.find('[data-testid="conversation-close"]').exists()).toBe(false)
    await wrapper.get('[data-testid="conversation-delete"]').trigger('click')
    expect(visible()).toBe(false)
    expect(conversationActions.remove).toHaveBeenCalledOnce()
    expect(wrapper.emitted('action')).toBeUndefined()
    wrapper.unmount()
  })

  it('closes on session change and hides conversation actions in read-only views', async () => {
    const { wrapper, open, visible } = renderSandbox()
    await open()
    await wrapper.setProps({ session: target, readonly: true })
    expect(visible()).toBe(false)
    await open()
    expect(visible()).toBe(true)
    expect(wrapper.find('.conversation-actions').exists()).toBe(false)
    wrapper.unmount()
  })
})
