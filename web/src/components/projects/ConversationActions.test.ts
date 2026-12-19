// @vitest-environment happy-dom
import { defineComponent, nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/lib/shared/i18n'
import { api } from '@/lib/api/api'
import type { SoloSession } from '@/lib/api/apiTypes'
import { useAuth } from '@/lib/composables/useAuth'
import { useToast } from '@/lib/composables/useToast'
import { drafts } from '@/lib/solo/sessionDrafts'
import { useProjects } from '@/lib/solo/useProjects'
import { useHandoffNotifications } from '@/lib/solo/useHandoffNotifications'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import ConversationActions from './ConversationActions.vue'

const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/solo/:id', component: { render: () => null } }],
})
const global = { plugins: [i18n, router], stubs: { teleport: true } }
const source: SoloSession = {
  id: 'source', projectId: 'f', spaceId: 's', userId: 'alice', title: 'Initial chat',
  agentName: 'Owner', status: 'running', restarts: 0, createdAt: '', updatedAt: '', busy: true, waiting: 0,
}
const target = { ...source, id: 'target', title: 'Code review', agentName: 'Reviewer', sourceSessionId: source.id }
const store = useSoloSessions()
const toast = useToast()
const auth = useAuth()
const tree = useProjects()

beforeAll(() => loadAppMessages())
beforeEach(async () => {
  auth.setUser({ username: 'alice', expiresAt: '2099-01-01T00:00:00Z' })
  await router.push('/solo/source')
  vi.spyOn(api, 'sendSoloTurn')
  tree.save({
    id: 'f', name: 'Project', defaultSpaceId: 's',
    spaces: [{ id: 's', projectId: 'f', name: 'Workspace', ready: true, repos: [] }],
  })
})
afterEach(() => {
  auth.clearUser()
  vi.restoreAllMocks()
})

describe('one-way agent handoffs', () => {
  it('announces a new destination once, without navigation, sending or modifying a draft', async () => {
    const wrapper = mount(defineComponent({ setup() { useHandoffNotifications(); return () => null } }), { global })
    const previous = { ...target, id: 'old' }
    vi.spyOn(api, 'listSoloSessions').mockResolvedValueOnce({ sessions: [source, previous], maxSandboxes: 1 })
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
    expect(api.sendSoloTurn).not.toHaveBeenCalled()
    store.upsert({ ...target, id: 'another' })
    await nextTick()
    expect(toast.toasts.value).toHaveLength(1)
    auth.clearUser()
    expect(toast.toasts.value).toEqual([])
    wrapper.unmount()
  })

  it('keeps all destinations in More actions without a separate toolbar button', async () => {
    const wrapper = mount(ConversationActions, { props: { session: source }, global })
    expect(wrapper.find('[data-testid="handoff-target"]').exists()).toBe(false)
    store.upsert({ ...target, id: 'earlier' })
    store.upsert(target)
    store.upsert({ ...target, id: 'other', sourceSessionId: 'other-source' })
    await nextTick()
    expect(wrapper.findAll('button')).toHaveLength(1)
    expect(wrapper.find('[data-testid="handoff-target"]').exists()).toBe(false)
    await wrapper.get('[data-testid="conversation-options-trigger"]').trigger('click')
    expect(wrapper.find('[data-testid="manual-handoff"]').exists()).toBe(false)
    const targets = wrapper.findAll('[data-testid="handoff-conversation"]')
    expect(targets).toHaveLength(2)
    await targets[0]!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.params.id).toBe(target.id)
    await wrapper.get('[data-testid="conversation-options-trigger"]').trigger('click')
    await wrapper.findAll('[data-testid="handoff-conversation"]')[1]!.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.params.id).toBe('earlier')
    await wrapper.setProps({ session: target })
    await wrapper.get('[data-testid="conversation-options-trigger"]').trigger('click')
    expect(wrapper.find('[data-testid="handoff-return"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="handoff-recover"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="handoff-target"]').exists()).toBe(false)
    await wrapper.get('[data-picker-opt]').trigger('click')
    expect(tree.manager.value).toEqual({ kind: 'child', projectId: 'f', spaceId: 's' })
    expect(api.sendSoloTurn).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
