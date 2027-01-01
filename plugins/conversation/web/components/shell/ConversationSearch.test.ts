// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { i18n } from '@/plugins/api/shared/i18n'
import { loadAppMessages } from '@/test/appMessages'
import { vHoverInk } from '@/plugins/api/shared/hoverInkDirective'
import type { Conversation, ConversationMessagePage } from '@/plugins/api/transport/apiTypes'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'
import { api } from '../../contracts/client'
import { useConversations } from '../../contracts/useConversations'
import ConversationSearch from './ConversationSearch.vue'

const sessions = useConversations()
const projects = useProjects()
const component = { render: () => null }
const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/dashboard', component }, { path: '/conversations/:id', component }],
})
const first: Conversation = {
  id: 'main', userId: 'test', projectId: 'p', taskId: 'task-345', title: 'First', agentName: 'agent',
  status: 'running', restarts: 0, createdAt: '', updatedAt: '', busy: false, waiting: 0,
}
function page(content: string): ConversationMessagePage {
  return { messages: [{ id: 'm', role: 'user', createdAt: '', sessionId: first.id, content }], hasMore: false }
}
function show() {
  return mount(ConversationSearch, {
    global: { plugins: [i18n, router], directives: { hoverInk: vHoverInk }, stubs: { teleport: true } },
    attachTo: document.body,
  })
}
const preview = '[data-testid="chat-search-preview"]'
const option = '[role="option"]'
const search = () => vi.spyOn(api, 'searchConversationMessages')
const history = () => vi.spyOn(api, 'previewConversation')

beforeAll(() => loadAppMessages())
beforeEach(async () => {
  await router.push('/dashboard')
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  projects.projects.value = [{
    id: 'p', name: 'Product', spaces: [{ kind: 'default', taskId: 'task-345', name: 'Payments' }],
  }] as typeof projects.projects.value
  projects.selection.value = 'p'
  sessions.sessions.value = [first, { ...first, id: 'side', title: 'Other', taskId: '42' }, { ...first, id: 'foreign', projectId: 'q' }]
  sessions.loaded.value = true
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
  document.body.innerHTML = ''
})

it('keeps the last selected preview when a slow chat returns, reuses saved history and opens with Enter', async () => {
  let finish!: (value: ConversationMessagePage) => void
  const load = history().mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    .mockResolvedValueOnce(page('second reply')).mockResolvedValueOnce(page('first reply'))
  const wrapper = show()
  await flushPromises()
  const items = wrapper.findAll(option)
  expect(items).toHaveLength(2)
  sessions.sessions.value[1].updatedAt = '2027-01-01T01:00:00Z'
  sessions.sessions.value[0].updatedAt = '2027-01-01T00:00:00Z'
  await flushPromises()
  expect(items[0].attributes('aria-selected')).toBe('true')
  expect(wrapper.find('[data-testid="chat-search-loading"]').exists()).toBe(true)
  await items[1].trigger('mouseenter')
  expect(load).toHaveBeenCalledTimes(1)
  await items[1].trigger('click')
  expect(load.mock.calls[0][2].aborted).toBe(true)
  finish(page('stale'))
  await flushPromises()
  expect(wrapper.get(preview).text()).toContain('second reply')
  await items[0].trigger('click')
  await flushPromises()
  await items[1].trigger('click')
  await flushPromises()
  expect(load).toHaveBeenCalledTimes(3)
  expect(wrapper.get(preview).text()).toContain('second reply')
  await wrapper.get('input').trigger('keydown', { key: 'Enter', isComposing: true })
  expect(wrapper.emitted('close')).toBeUndefined()
  await wrapper.get('input').trigger('keydown', { key: 'Enter' })
  await flushPromises()
  expect(router.currentRoute.value.path).toBe('/conversations/side')
  wrapper.unmount()
})

it('cancels superseded queries, escapes literal terms, paginates and moves between matching messages', async () => {
  history().mockResolvedValue(page('A+B'))
  const find = search().mockResolvedValueOnce({ matches: [] }).mockResolvedValueOnce({ matches: [], nextCursor: 'older' })
    .mockResolvedValueOnce({ matches: [
      { sessionId: 'side', messageId: 'second', snippet: 'A+B' },
      { sessionId: 'side', messageId: 'first', snippet: 'a+b' },
    ] })
  const wrapper = show()
  const input = wrapper.get('input')
  await input.setValue('paym')
  await input.setValue('PAYMENTS 345')
  expect(find).not.toHaveBeenCalled()
  expect(wrapper.get('[data-testid="chat-search-open"]').attributes('disabled')).toBeDefined()
  await vi.advanceTimersByTimeAsync(230)
  expect(wrapper.findAll(option)).toHaveLength(1)
  expect(wrapper.get(option).text()).toContain('First')
  await input.setValue('a+b')
  expect(find.mock.calls[0][1].aborted).toBe(true)
  await vi.advanceTimersByTimeAsync(230)
  expect(wrapper.findAll(option)).toHaveLength(0)
  expect(wrapper.text()).toContain('已查找的消息中没有匹配项')
  await wrapper.findAll('button').find(btn => btn.text().includes('查找更早'))!.trigger('click')
  await flushPromises()
  expect(find.mock.calls[2][0].cursor).toBe('older')
  expect(wrapper.get('mark').text()).toBe('A+B')
  expect(api.previewConversation).toHaveBeenLastCalledWith('side', 'second', expect.anything())
  await wrapper.get('[aria-label="下一条匹配消息"]').trigger('click')
  expect(api.previewConversation).toHaveBeenLastCalledWith('side', 'first', expect.anything())
  await wrapper.get('[aria-label="清空关键词"]').trigger('click')
  expect(wrapper.findAll(option)).toHaveLength(2)
  wrapper.unmount()
})

it('recovers independently from a failed preview and discards stale search responses', async () => {
  history().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(page('recovered'))
  let finish!: (value: { matches: [] }) => void
  search().mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    .mockResolvedValue({ matches: [{ sessionId: 'side', messageId: 'm', snippet: 'keyword' }] })
  const wrapper = show()
  await flushPromises()
  await wrapper.get('[role="alert"] button').trigger('click')
  await flushPromises()
  expect(wrapper.get(preview).text()).toContain('recovered')
  await wrapper.get('input').setValue('old')
  await vi.advanceTimersByTimeAsync(230)
  await wrapper.get('input').setValue('keyword')
  await vi.advanceTimersByTimeAsync(230)
  finish({ matches: [] })
  await flushPromises()
  expect(wrapper.get(option).text()).toContain('keyword')
  wrapper.unmount()
})
