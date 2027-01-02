// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/plugins/api/shared/i18n'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { api as projectsApi } from '@plugins/projects/web/contracts/client'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { useProjects } from './useProjects'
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
const auth = useAuth()
const tree = useProjects()

function renderSandbox() {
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

describe('side chat discovery', () => {
  it('keeps side chats in the chat picker without handoff actions or messages', async () => {
    const { wrapper, open } = renderSandbox()
    store.upsert(target)
    await open()
    expect(wrapper.find('[data-testid="handoff-conversation"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="manual-handoff"]').exists()).toBe(false)
    expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
    expect(router.currentRoute.value.params.id).toBe(source.id)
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
    expect(tree.manager.value).toEqual({ kind: 'inspect', projectId: 'f', spaceId: 's', chatId: 'source' })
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
    expect(tree.manager.value).toEqual({ kind: 'inspect', projectId: 'f', spaceId: 's', chatId: 'source' })
    wrapper.unmount()
  })

  it('requests confirmation for close or delete independently of sandbox actions', async () => {
    const { wrapper, open, visible, conversationActions } = renderSandbox()
    await open()
    expect(wrapper.find('[data-testid="conversation-delete"]').exists()).toBe(true)
    await wrapper.get('[data-testid="conversation-close"]').trigger('click')
    expect(visible()).toBe(false)
    expect(conversationActions.close).toHaveBeenCalledOnce()
    expect(conversationActions.remove).not.toHaveBeenCalled()
    await open()
    await wrapper.get('[data-testid="conversation-delete"]').trigger('click')
    expect(visible()).toBe(false)
    expect(conversationActions.remove).toHaveBeenCalledOnce()
    expect(conversationActions.close).toHaveBeenCalledOnce()
    await wrapper.setProps({ session: { ...source, status: 'closed' } })
    await open()
    expect(wrapper.find('[data-testid="conversation-close"]').exists()).toBe(false)
    await wrapper.get('[data-testid="conversation-delete"]').trigger('click')
    expect(visible()).toBe(false)
    expect(conversationActions.remove).toHaveBeenCalledTimes(2)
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
