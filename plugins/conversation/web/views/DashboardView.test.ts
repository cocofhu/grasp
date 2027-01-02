// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/plugins/api/shared/i18n'
import { api as agentApi } from '@plugins/agent/web/contracts/client'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { api as projectsApi } from '@plugins/projects/web/contracts/client'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { getFeatures } from '@/plugins/api/features'
import { referenceSource } from '../contracts/referenceSources'
import { referenceLabel, rememberReferenceCopy, restoreTokens } from '../contracts/referenceTokens'
import { discardDrafts } from '../contracts/sessionDrafts'
import { resetProjects, useProjects } from '@plugins/projects/web/contracts/useProjects'
import type { Project, Space } from '@plugins/projects/web/contracts/client'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import ConversationModelSelect from '../components/conversation/ConversationModelSelect.vue'
import ChatComposer from '../components/chat/ChatComposer.vue'
import SideChatDraft from '../components/conversation/SideChatDraft.vue'
import DashboardView from './DashboardView.vue'
import ProjectTree from '@plugins/projects/web/contracts/ProjectTree.vue'
import ProjectManager from '@plugins/projects/web/contracts/ProjectManager.vue'

beforeAll(() => loadAppMessages())
const root: Space = { kind:'default',taskId:'baseline',revision:1,id: 'root', projectId: 'shop', name: 'main', ready: true, repos: [] }
const notes = { ...root, id: 'home', taskId:'notes',name: 'Notes', projectId: 'notes' }
const shop: Project = {
  revision: 1,
  id: 'shop',
  name: 'Shop',
  defaultSpaceId: root.id,
  spaces: [
    root,
    { ...root, id: 'mobile', taskId: 'mobile-task', name: 'Mobile' },
    { ...root, id: 'checkout', taskId:'checkout-task', name:'Checkout' },
  ],
}
const projects: Project[] = [
  { revision: 1, id: 'notes', name: 'Notes', defaultSpaceId: notes.id, spaces: [notes] },
  shop,
]
const chat = {
  id: 'chat',
  projectId: 'shop',
  spaceId: 'mobile', taskId:'mobile-task', workspaceKind:'default',
  title: 'Audit',
  agentName: 'Conversation',
  backend: 'opencode',
  status: 'running',
} as Conversation

async function render() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/dashboard', component: DashboardView },
      { path: '/conversations/:id?', component: { render: () => null } },
      { path: '/agents', component: { render: () => null } },
    ],
  })
  await router.push('/dashboard')
  const wrapper = mount(
    {
      components: { DashboardView, ProjectTree, ProjectManager },
      template: '<main><ProjectTree/><DashboardView/><ProjectManager/></main>',
    },
    {
      attachTo: document.body,
      global: { plugins: [i18n, router], stubs: { HomeYumeCharacter: true, teleport: true } },
    },
  )
  await flushPromises()
  return { wrapper, router }
}

beforeEach(() => {
  localStorage.clear()
  useAuth().setUser({ username: 'alice', expiresAt: '2099-01-01T00:00:00Z' })
  resetProjects()
  discardDrafts()
  vi.spyOn(projectsApi, 'listProjects').mockResolvedValue({ projects: structuredClone(projects) })
  vi.spyOn(conversationApi, 'listConversations').mockResolvedValue({ sessions: [chat], maxSandboxes: 4, usedSandboxes: 1 })
  vi.spyOn(agentApi, 'cliModels').mockResolvedValue({ models: [] })
  vi.spyOn(agentApi, 'listAgents').mockResolvedValue([{ name: 'Conversation' }] as never)
  vi.spyOn(projectsApi, 'listRepositories').mockResolvedValue([])
  vi.spyOn(agentApi, 'listModelConfigurations').mockResolvedValue({ items: [] })
  vi.spyOn(agentApi, 'listModelConnections').mockResolvedValue({ items: [] })
  vi.spyOn(agentApi, 'listCredentials').mockResolvedValue({ items: [] })
  vi.spyOn(projectsApi, 'createSpace').mockImplementation(async (projectId, input) => ({
    projectId, id: 'isolated', name: input.name, kind:'default',taskId:'new-task',revision:1, ready: true, repos: [],
  }))
  vi.spyOn(conversationApi, 'createConversation').mockResolvedValue({ ...chat, id: 'new' })
  vi.spyOn(conversationApi, 'sendConversationTurn').mockResolvedValue({ userMsgId: 'queued' } as never)
})
afterEach(() => {
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

describe('project dashboard', () => {
  it.each(['task', 'workspace', 'side chat'])('shows the first message before %s creation and restores the draft on failure', async (source) => {
    const side = source === 'side chat'
    const { wrapper, router } = side
      ? { wrapper: mount(SideChatDraft, { attachTo: document.body, props: { parent: chat }, global: { plugins: [i18n], stubs: { RouterLink: true } } }), router: undefined }
      : await render()
    onTestFinished(() => wrapper.unmount())
    if (source === 'workspace') await router!.push('/dashboard?space=mobile')
    await flushPromises()
    let fail!: (error: Error) => void
    const pending = new Promise<never>((_, reject) => { fail = reject })
    const create = source === 'task' ? projectsApi.createSpace : conversationApi.createConversation
    vi.mocked(create).mockReturnValueOnce(pending)
    const prefix = side ? 'side-chat' : 'home'
    const input = wrapper.get<HTMLTextAreaElement>(`[data-testid="${prefix}-input"]`)
    const send = wrapper.get(`[data-testid="${prefix}-send"]`)
    await input.setValue('Review updates')
    await input.trigger('keydown', { key: 'Enter' })
    await send.trigger('click')
    expect(create).toHaveBeenCalledTimes(1)
    expect(input.isVisible()).toBe(false)
    const launching = wrapper.get('[data-testid="launching-conversation"]')
    expect(launching.get('.chat-user-message').text()).toBe('Review updates')
    expect(launching.get('[data-testid="conversation-agent-activity"]').text()).toBe(i18n.global.t('pages.conversation.phase.preparing'))
    expect(launching.find('.conversation-toolbar').exists()).toBe(!side)
    expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
    fail(new Error('offline'))
    await flushPromises()
    expect(wrapper.find('[data-testid="launching-conversation"]').exists()).toBe(false)
    expect(input.isVisible()).toBe(true)
    expect(input.element.value).toBe('Review updates')
    expect(send.attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[role="alert"]').text()).toContain('offline')
  })

  it('waits for confirmation after sharing changes while editing, including after navigation', async () => {
    const first = await render()
    expect(first.wrapper.getComponent(ChatComposer).props('scope')).not.toHaveProperty('projectId', 'notes')
    await first.wrapper.get('[data-testid="home-input"]').setValue('Private draft')
    first.wrapper.unmount()
    const updated = structuredClone(projects)
    updated[0]!.collaborative = true
    vi.mocked(projectsApi.listProjects).mockResolvedValue({ projects: updated })
    const { wrapper } = await render()
    expect(wrapper.getComponent(ChatComposer).props('scope')).toMatchObject({ projectId: 'notes' })
    expect(wrapper.get('[data-testid="home-send"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="home-input"]').trigger('keydown', { key: 'Enter' })
    expect(projectsApi.createSpace).not.toHaveBeenCalled()
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="confirm-chat-audience"]').trigger('click')
    expect(projectsApi.createSpace).not.toHaveBeenCalled()
    expect((wrapper.get('[data-testid="home-input"]').element as HTMLTextAreaElement).value).toBe('Private draft')
    vi.mocked(conversationApi.createConversation).mockResolvedValueOnce({ ...chat, shared: true })
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const workspace = vi.mocked(projectsApi.createSpace).mock.calls[0]![1]
    expect(workspace.name).toBe(`${i18n.global.t('projects.newTask')} ${workspace.requestId.slice(0, 8)}`)
    expect(projectsApi.createSpace).toHaveBeenCalledWith('notes', expect.objectContaining({ expectedShared: true }))
    expect(conversationApi.createConversation).toHaveBeenCalledWith(expect.objectContaining({ expectedShared: true }))
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledWith('chat', expect.objectContaining({ text: 'Private draft' }))
    wrapper.unmount()
  })

  it.skipIf(!referenceSource('conversation')).each(['restored draft', 'home paste', 'side-chat paste'])(
    'keeps an out-of-project mention editable before creating a shared chat (%s)',
    async (source) => {
      const text = 'Review @Audit'
      async function paste(input: HTMLTextAreaElement, target: string) {
        const clipboardData = new DataTransfer()
        const { tokens } = restoreTokens(text, [{ kind: 'conversation', target, title: 'Audit' }], referenceLabel)
        rememberReferenceCopy(text, tokens, clipboardData)
        rememberReferenceCopy('', [])
        input.select()
        input.dispatchEvent(new ClipboardEvent('paste', { clipboardData, cancelable: true }))
        await flushPromises()
      }

      if (source === 'restored draft') {
        const first = await render()
        await paste(first.wrapper.get<HTMLTextAreaElement>('[data-testid="home-input"]').element, chat.id)
        first.wrapper.unmount()
      }
      const updated = structuredClone(projects)
      updated[0]!.collaborative = true
      vi.mocked(projectsApi.listProjects).mockResolvedValue({ projects: updated })
      const parent = { ...chat, id: 'conversation-team-parent', projectId: 'notes', spaceId: notes.id, shared: true }
      vi.mocked(conversationApi.createConversation).mockResolvedValue({ ...parent, id: 'new' })
      const lookup = vi.spyOn(getFeatures().reference!.client, 'launch')
        .mockResolvedValueOnce({ lane: 'conversation', items: [] })
        .mockResolvedValueOnce({ lane: 'conversation', items: [{ kind: 'conversation', target: 'conversation-old', title: 'Audit', status: 'closed' }] })
      const side = source === 'side-chat paste'
      const wrapper = side
        ? mount(SideChatDraft, { props: { parent }, global: { plugins: [i18n], stubs: { RouterLink: true } } })
        : (await render()).wrapper
      await flushPromises()
      const prefix = side ? 'side-chat' : 'home'
      const input = wrapper.get<HTMLTextAreaElement>(`[data-testid="${prefix}-input"]`).element
      const submit = wrapper.get(`[data-testid="${prefix}-send"]`)
      if (source === 'restored draft') await wrapper.get('[data-testid="confirm-chat-audience"]').trigger('click')
      else await paste(input, chat.id)
      await submit.trigger('click')
      await flushPromises()
      expect(lookup.mock.calls[0]?.[0]).toMatchObject({ lane: 'conversation', projectId: 'notes', targets: [chat.id] })
      expect(projectsApi.createSpace).not.toHaveBeenCalled()
      expect(conversationApi.createConversation).not.toHaveBeenCalled()
      expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
      expect(wrapper.get('[role=alert]').text()).toContain(i18n.global.t('pages.conversation.home.invalidReference', { title: 'Audit' }))
      expect(input).toMatchObject({ value: text, disabled: false, readOnly: false })
      expect(wrapper.get('[data-testid="conversation-reference-chip"]').text()).toContain('Audit')

      // The owner's older personal chat has the same title but a different ID.
      await paste(input, 'conversation-old')
      await submit.trigger('click')
      await flushPromises()
      expect(lookup.mock.calls[1]?.[0]).toMatchObject({ projectId: 'notes', targets: ['conversation-old'] })
      expect(projectsApi.createSpace).toHaveBeenCalledTimes(side ? 0 : 1)
      expect(conversationApi.createConversation).toHaveBeenCalledTimes(1)
      expect(conversationApi.sendConversationTurn).toHaveBeenCalledTimes(1)
      expect(conversationApi.sendConversationTurn).toHaveBeenCalledWith('new', expect.objectContaining({
        text, references: [{ kind: 'conversation', target: 'conversation-old' }],
      }))
      wrapper.unmount()
    },
  )

  it.each(['space', 'chat', 'response'])('preserves a stale private draft on a %s audience mismatch', async (phase) => {
    const { wrapper } = await render()
    const changed = { status: 409, code: 'request_conflict', params: { reason: 'projectSharingChanged' } }
    const updated = structuredClone(projects)
    updated[0]!.collaborative = true
    vi.mocked(projectsApi.listProjects).mockResolvedValue({ projects: updated })
    if (phase === 'space') vi.mocked(projectsApi.createSpace).mockRejectedValueOnce(changed)
    if (phase === 'chat') vi.mocked(conversationApi.createConversation).mockRejectedValueOnce(changed)
    if (phase === 'response') vi.mocked(conversationApi.createConversation).mockResolvedValueOnce({ ...chat, shared: true })
    await wrapper.get('[data-testid="home-input"]').setValue('Keep private')
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(projectsApi.createSpace).toHaveBeenCalledWith('notes', expect.objectContaining({ expectedShared: false }))
    expect(conversationApi.createConversation).toHaveBeenCalledTimes(phase === 'space' ? 0 : 1)
    if (phase === 'chat') {
      // The workspace POST already succeeded. Its name becomes visible on a grant
      // even though the subsequent chat POST returned a sharing conflict.
      const firstWrite = vi.mocked(projectsApi.createSpace).mock.calls[0]![1]
      expect(firstWrite.name).not.toContain('Keep private')
    }
    expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
    expect((wrapper.get('[data-testid="home-input"]').element as HTMLTextAreaElement).value).toBe('Keep private')
    expect(wrapper.get('[data-testid="home-send"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-testid="confirm-chat-audience"]').trigger('click')
    expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
    vi.mocked(conversationApi.createConversation).mockResolvedValueOnce({ ...chat, shared: true })
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const calls = vi.mocked(conversationApi.createConversation).mock.calls
    expect(calls.at(-1)?.[0].expectedShared).toBe(true)
    if (phase !== 'space') {
      expect(calls[0]![0].requestId).not.toBe(calls[1]![0].requestId)
      expect(projectsApi.createSpace).toHaveBeenCalledTimes(1)
    }
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('shows tasks of the selected project and omits chat models and vendor logos', async () => {
    vi.spyOn(conversationApi, 'listConversations').mockResolvedValue({
      sessions: [{ ...chat, initialModelId: 'deepseek/deepseek-flash', currentModelId: 'openai/gpt-5' }],
      maxSandboxes: 4,
    })
    const { wrapper } = await render()
    const tree = wrapper.getComponent(ProjectTree)
    expect(tree.findAll('.space-heading')).toHaveLength(0)
    useProjects().selection.value='shop'
    await flushPromises()
    expect(tree.findAll('.space-name').map(el=>el.text())).toEqual(['Mobile','Checkout'])
    const link = wrapper.get('[data-testid="project-chat-chat"]')
    const home = wrapper.get('[data-testid="dashboard"]')
    expect(home.text()).not.toContain(chat.title)
    expect(home.find('a[href="/conversations"]').exists()).toBe(false)
    expect(home.find('.recent').exists()).toBe(false)
    expect(link.attributes('title')).toBe('Audit · Conversation · OpenCode')
    expect(link.html()).not.toMatch(/deepseek|flash|openai|gpt-5|vendor-mark/i)
    expect(link.find('.conversation-dot').exists()).toBe(true)
    wrapper.unmount()
  })

  it('groups isolated sessions by task and shows neither the baseline nor Git metadata', async () => {
    const copy: Space = {...shop.spaces[1],kind:'isolated',sourceSpaceId:'mobile',id:'review',repos:[{repositoryId:'web',repoDirName:'web',ready:true,name:'web',branch:'secret-branch'}]}
    vi.mocked(projectsApi.listProjects).mockResolvedValue({ projects:[{...shop,spaces:[...shop.spaces,copy]}] })
    vi.mocked(conversationApi.listConversations).mockResolvedValue({sessions:[chat,{...chat,id:'second',spaceId:'review',workspaceKind:'isolated'}],maxSandboxes:4})
    const { wrapper } = await render()
    const tree = wrapper.getComponent(ProjectTree)
    expect(tree.findAll('.space-name')).toHaveLength(2)
    expect(tree.find('[data-testid=space-toggle-root]').exists()).toBe(false)
    expect(tree.findAll('.workspace-run:first-child .chat-row')).toHaveLength(2)
    expect(tree.get('[data-testid=project-chat-second]').text()).toContain('Audit')
    expect(tree.text()).not.toContain('独立')
    expect(tree.html()).not.toContain('secret-branch')
    expect(tree.find('[data-testid=ws-tree-chat]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('offers to create the first project without creating one on page load', async () => {
    vi.mocked(projectsApi.listProjects).mockResolvedValue({ projects: [] })
    vi.mocked(conversationApi.listConversations).mockResolvedValue({ sessions: [], maxSandboxes: 4 })
    const create = vi.spyOn(projectsApi, 'createProject').mockResolvedValue(shop)
    const { wrapper } = await render()
    expect(create).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="home-input"]').exists()).toBe(false)
    expect(wrapper.findAll('.project-branch')).toHaveLength(0)
    await wrapper.get('[data-testid="home-new-project"]').trigger('click')
    await wrapper.get('[data-testid="workspace-name"]').setValue('Shop')
    await wrapper.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith({ name: 'Shop', repos: [], icon:expect.objectContaining({type:'preset'}), requestId: expect.any(String) })
    expect(wrapper.get('[data-testid="home-project-trigger"]').text()).toContain('Shop')
    expect(wrapper.get('[data-testid="home-input"]').attributes('disabled')).toBeUndefined()
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each(['mobile', 'checkout'])('leaves checkout assignment to the server regardless of cached chats for %s', async id => {
    const { wrapper, router } = await render()
    await router.push('/dashboard?space=' + id)
    await flushPromises()
    await wrapper.get('[data-testid="home-input"]').setValue('Start on this task')
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const input = vi.mocked(conversationApi.createConversation).mock.calls[0]?.[0]
    expect(input?.spaceId).toBe(id)
    expect(input?.workspaceMode).toBeUndefined()
    expect(projectsApi.createSpace).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps the destination of a draft when another tab creates a project', async () => {
    const { wrapper } = await render()
    const input = wrapper.get<HTMLInputElement>('[data-testid="home-input"]')
    await input.setValue('Notes draft')
    vi.mocked(projectsApi.listProjects).mockResolvedValue({ projects: [...projects].reverse() })
    await useProjects().refresh()
    await flushPromises()
    expect(useProjects().home.value?.id).toBe('notes')
    expect(input.element.value).toBe('Notes draft')
    wrapper.unmount()
  })

  it('marks the current chat and its workspace, keeping the tool name on the chat link', async () => {
    const { wrapper: w, router } = await render()
    useProjects().selection.value='shop'
    expect(w.find('.workspace-run.current').exists()).toBe(false)
    await router.push('/conversations/chat')
    await flushPromises()
    expect(w.get('.workspace-run.current .space-name').text()).toBe('Mobile')
    const link = w.get('[data-testid="project-chat-chat"]')
    expect(link.attributes('aria-current')).toBe('page')
    expect(link.attributes('title')).toBe('Audit · Conversation · OpenCode')
    w.unmount()
  })

  it('keeps project expansion independent of the send target and draft', async () => {
    const { wrapper: w, router } = await render()
    const input = w.get('[data-testid="home-input"]')
    useProjects().selection.value='shop'
    await flushPromises()
    await input.setValue('Check this')
    expect(w.get('[data-testid="project-chat-chat"]').text()).toContain('Audit')
    const toggle = w.get('[data-testid="space-expand-mobile"]')
    const checkout = w.get('[data-testid="space-toggle-checkout"]')
    expect(checkout.attributes('title')).toBe('Shop / Checkout')
    expect(w.find('.workspace-run .workspace-run').exists()).toBe(false)
    await toggle.trigger('click')
    expect(w.find('[data-testid="project-chat-chat"]').exists()).toBe(false)
    expect(useProjects().home.value?.id).toBe('shop')
    expect((input.element as HTMLTextAreaElement).value).toBe('Check this')
    await w.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const workspace = vi.mocked(projectsApi.createSpace).mock.calls[0]![1]
    expect(projectsApi.createSpace).toHaveBeenCalledWith('shop', {
      name: `${i18n.global.t('projects.newTask')} ${workspace.requestId.slice(0, 8)}`,
      requestId: expect.any(String), expectedShared: false,
    })
    expect(conversationApi.createConversation).toHaveBeenCalledWith(
      expect.objectContaining({
        projectId: 'shop',
        spaceId: 'isolated',
        agentName: 'Conversation',
        requestId: expect.any(String),
      }),
    )
    expect(vi.mocked(conversationApi.createConversation).mock.calls[0]?.[0]).not.toHaveProperty('text')
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledWith(
      'new',
      expect.objectContaining({ text: 'Check this', clientMessageId: expect.any(String) }),
    )
    expect(router.currentRoute.value.path).toBe('/conversations/new')
    w.unmount()
  })

  it.each([false, true])('keeps one submission through remount and preserves newer edits (%s)', async (edit) => {
    let finish!: () => void
    vi.mocked(conversationApi.sendConversationTurn).mockImplementationOnce(() => new Promise(resolve => {
      finish = () => resolve({ userMsgId: 'first' } as never)
    }))
    const first = await render()
    await first.wrapper.get('[data-testid="home-input"]').setValue('Original')
    await first.wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    first.wrapper.unmount()
    const { wrapper, router } = await render()
    const input = wrapper.get<HTMLTextAreaElement>('[data-testid="home-input"]')
    expect(wrapper.get('[data-testid="launching-conversation"]').isVisible()).toBe(true)
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    expect(conversationApi.createConversation).toHaveBeenCalledTimes(1)
    if (edit) {
      await router.push('/dashboard?new=1')
      await flushPromises()
      expect(input.isVisible()).toBe(true)
      expect(input.element.value).toBe('')
      await input.setValue('New draft')
      useProjects().selection.value = 'shop'
      await flushPromises()
    }
    finish()
    await flushPromises()
    useProjects().selection.value = 'notes'
    await flushPromises()
    expect(input.element.value).toBe(edit ? 'New draft' : '')
    expect(router.currentRoute.value.path).toBe(edit ? '/dashboard' : '/conversations/new')
    if (!edit) await wrapper.get('[data-testid="home-send"]').trigger('click')
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledTimes(1)
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledWith('new', expect.objectContaining({ text: 'Original' }))
    wrapper.unmount()
  })

  it('allows a second new request immediately and only follows the visible one', async () => {
    let first!: () => void
    let second!: () => void
    vi.mocked(conversationApi.createConversation)
      .mockImplementationOnce(() => new Promise(resolve => { first = () => resolve({ ...chat, id: 'first' }) }))
      .mockImplementationOnce(() => new Promise(resolve => { second = () => resolve({ ...chat, id: 'second' }) }))
    const { wrapper, router } = await render()
    onTestFinished(() => wrapper.unmount())
    const input = wrapper.get('[data-testid="home-input"]')
    const send = wrapper.get('[data-testid="home-send"]')
    await input.setValue('First')
    await send.trigger('click')
    await flushPromises()
    await router.push('/dashboard?new=1')
    await flushPromises()
    expect(document.activeElement).toBe(input.element)
    await input.setValue('Second')
    await send.trigger('click')
    await flushPromises()
    expect(conversationApi.createConversation).toHaveBeenCalledTimes(2)
    first()
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(wrapper.get('.chat-user-message').text()).toBe('Second')
    second()
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/conversations/second')
    expect(vi.mocked(conversationApi.sendConversationTurn).mock.calls.map(([id, body]) => [id, body.text]))
      .toEqual([['first', 'First'], ['second', 'Second']])
  })

  it('preserves a failed background request for retry without replacing the new draft', async () => {
    let fail!: () => void
    vi.mocked(conversationApi.createConversation).mockImplementationOnce(() => new Promise((_, reject) => {
      fail = () => reject(new Error('offline'))
    }))
    const { wrapper, router } = await render()
    onTestFinished(() => wrapper.unmount())
    const input = wrapper.get<HTMLTextAreaElement>('[data-testid="home-input"]')
    const send = wrapper.get('[data-testid="home-send"]')
    await input.setValue('First')
    await send.trigger('click')
    await flushPromises()
    await router.push('/dashboard?new=1')
    await flushPromises()
    await input.setValue('Second')
    fail()
    await flushPromises()
    expect(input.element.value).toBe('Second')
    const failure = wrapper.get('[data-testid="home-failed-draft"]')
    const recover = failure.get('button')
    expect(failure.text()).toContain('offline')
    expect(recover.attributes('disabled')).toBeDefined()
    await input.setValue('')
    await recover.trigger('click')
    expect(input.element.value).toBe('First')
    await send.trigger('click')
    await flushPromises()
    expect(projectsApi.createSpace).toHaveBeenCalledTimes(1)
    const creates = vi.mocked(conversationApi.createConversation).mock.calls
    expect(creates[1]).toEqual(creates[0])
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledTimes(1)
  })

  it.each([true, false])('recovers the selected model and create ID unless explicitly changed (change=%s)', async (change) => {
    vi.mocked(agentApi.listAgents).mockResolvedValue([{
      name: 'Conversation', acpBackend: 'codex', modelBinding: { kind: 'configuration', configurationId: 'config' },
    }] as never)
    vi.mocked(agentApi.listModelConfigurations).mockResolvedValue({ items: [{
      id: 'config', backend: 'codex', state: 'active', name: 'Example',
      binding: { kind: 'connection', connectionId: 'provider', modelId: 'primary', auxiliaryModelIds: ['aux'] },
    }] } as never)
    vi.mocked(agentApi.listCredentials).mockResolvedValue({ items: [{ id: 'key', configured: true }] } as never)
    vi.mocked(agentApi.listModelConnections).mockResolvedValue({ items: [{
      id: 'provider', state: 'active', credentialId: 'key', models: [{ id: 'primary' }, { id: 'aux', reasoningEfforts: ['low', 'high'] }],
      modelServiceTiers: { aux: ['fast'] },
    }] } as never)
    vi.mocked(conversationApi.createConversation).mockRejectedValueOnce(new Error('lost response'))
    const first = await render()
    const picker = first.wrapper.getComponent(ConversationModelSelect)
    picker.vm.$emit('update:modelValue', 'aux')
    picker.vm.$emit('update:reasoningEffort', 'low')
    picker.vm.$emit('update:serviceTier', 'fast')
    await first.wrapper.get('[data-testid="home-input"]').setValue('Original')
    await first.wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    first.wrapper.unmount()
    const { wrapper } = await render()
    const restored = wrapper.getComponent(ConversationModelSelect)
    expect(restored.props()).toMatchObject({ modelValue: 'aux', reasoningEffort: 'low', serviceTier: 'fast' })
    if (change) restored.vm.$emit('update:reasoningEffort', 'high')
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const calls = vi.mocked(conversationApi.createConversation).mock.calls
    expect(calls).toHaveLength(2)
    expect(calls[0]![0]).toMatchObject({ initialModelId: 'aux', reasoningEffort: 'low', serviceTier: 'fast' })
    if (change) {
      expect(calls[1]![0].requestId).not.toBe(calls[0]![0].requestId)
      expect(calls[1]![0].reasoningEffort).toBe('high')
    } else expect(calls[1]).toEqual(calls[0])
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('retries an unchanged home draft with its original creation ID after navigation', async () => {
    vi.mocked(conversationApi.createConversation).mockRejectedValueOnce(new Error('lost response'))
    const first = await render()
    await first.wrapper.get('[data-testid="home-input"]').setValue('Original')
    await first.wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    first.wrapper.unmount()
    const { wrapper } = await render()
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const calls = vi.mocked(conversationApi.createConversation).mock.calls
    expect(calls).toHaveLength(2)
    expect(calls[1]).toEqual(calls[0])
    expect(projectsApi.createSpace).toHaveBeenCalledTimes(1)
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('targets the selected workspace directly without creating an empty conversation', async () => {
    const { wrapper, router } = await render()
    const input = wrapper.get('[data-testid="home-input"]')
    await input.setValue('Independent draft')
    await router.push('/dashboard?new=1&space=mobile')
    await flushPromises()
    expect(wrapper.get('[data-testid="home-independent"]').text()).toContain('Shop')
    expect(wrapper.get('[data-testid="home-workspace-name"]').text()).toContain('Mobile')
    expect((input.element as HTMLTextAreaElement).value).toBe('')
    expect(document.activeElement).toBe(input.element)
    await input.setValue('Review this')
    await router.push('/dashboard?new=1&space=home')
    await flushPromises()
    expect(wrapper.get('[data-testid="home-project-trigger"]').text()).toContain('Notes')
    expect((input.element as HTMLTextAreaElement).value).toBe('')
    await router.push('/dashboard')
    await flushPromises()
    expect((input.element as HTMLTextAreaElement).value).toBe('Independent draft')
    await router.push('/dashboard?new=1&space=mobile')
    await flushPromises()
    expect((input.element as HTMLTextAreaElement).value).toBe('Review this')
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(projectsApi.createSpace).not.toHaveBeenCalled()
    expect(conversationApi.createConversation).toHaveBeenCalledWith(expect.objectContaining({ projectId: 'shop', spaceId: 'mobile' }))
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledWith('new', expect.objectContaining({ text: 'Review this' }))
    wrapper.unmount()
  })

  it('keeps a failed request separate from a new task opened via the project baseline', async () => {
    const { wrapper, router } = await render()
    vi.mocked(projectsApi.createSpace).mockRejectedValueOnce(new Error('offline'))
    const input = wrapper.get('[data-testid="home-input"]')
    await input.setValue('Independent request')
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(projectsApi.createSpace).toHaveBeenCalledTimes(1)
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    await router.push('/dashboard?new=1&space=home')
    await flushPromises()
    expect((input.element as HTMLTextAreaElement).value).toBe('')
    await input.setValue('Stay here')
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(projectsApi.createSpace).toHaveBeenCalledTimes(2)
    const requests = vi.mocked(projectsApi.createSpace).mock.calls
    expect(requests[0]![1].requestId).not.toBe(requests[1]![1].requestId)
    expect(conversationApi.createConversation).toHaveBeenCalledWith(expect.objectContaining({ projectId: 'notes', spaceId: 'isolated' }))
    expect(conversationApi.sendConversationTurn).toHaveBeenCalledWith('new', expect.objectContaining({ text: 'Stay here' }))
    wrapper.unmount()
  })

  it('never silently redirects a missing collaboration to a different workspace', async () => {
    const { wrapper, router } = await render()
    await router.push('/dashboard?new=1&space=removed')
    await flushPromises()
    expect(wrapper.find('[data-testid="home-send"]').exists()).toBe(false)
    expect(wrapper.get('[role=alert]').text()).toContain(i18n.global.t('projects.missingSpace'))
    expect(projectsApi.createSpace).not.toHaveBeenCalled()
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('retries the same workspace request after a lost response before starting a chat', async () => {
    vi.mocked(projectsApi.createSpace).mockRejectedValueOnce(new Error('lost response'))
    const { wrapper } = await render()
    await wrapper.get('[data-testid="home-input"]').setValue('Keep the draft')
    const submit = wrapper.get('[data-testid="home-send"]')
    await submit.trigger('click')
    await flushPromises()
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    await submit.trigger('click')
    await flushPromises()
    const calls = vi.mocked(projectsApi.createSpace).mock.calls
    expect(calls).toHaveLength(2)
    expect(calls[1]).toEqual(calls[0])
    expect(conversationApi.createConversation).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('returns to the correct draft when switching the composer between projects', async () => {
    const { wrapper: w } = await render()
    const input = w.get('[data-testid="home-input"]')
    await input.setValue('Notes')
    const picker = w.get('[data-testid="composer-shell-toolbar"] [data-testid="home-project-trigger"]')
    expect(picker.find('[data-icon="project"]').exists()).toBe(true)
    await picker.trigger('click')
    await flushPromises()
    const panel = () => w.get('[data-testid="home-project-panel"]')
    expect(panel().findAll('[aria-selected="true"]')).toHaveLength(1)
    await panel().get('input').setValue('absent')
    expect(panel().findAll('[role=option]')).toHaveLength(0)
    expect(panel().get('[role=status]').text()).toBe(i18n.global.t('projects.noMatch'))
    await panel().get('input').setValue('SHOP')
    expect(panel().findAll('[role=option]')).toHaveLength(1)
    expect(panel().get('[role=option]').text()).toContain(i18n.global.t('projects.count', { count: 1 }))
    await panel().get('input').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(picker.text()).toContain('Shop')
    expect(picker.find('[data-icon=project]').exists()).toBe(true)
    expect(picker.attributes('aria-expanded')).toBe('false')
    expect((input.element as HTMLTextAreaElement).value).toBe('')
    await input.setValue('Shop task')
    useProjects().selection.value = 'notes'
    await flushPromises()
    expect((input.element as HTMLTextAreaElement).value).toBe('Notes')
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    w.unmount()
  })

  it('creates an empty project independently of chat, preserving a retry key on disconnect', async () => {
    const create = vi
      .spyOn(projectsApi, 'createProject')
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue({ ...shop, id: 'empty', name: 'Empty' })
    const { wrapper: w } = await render()
    useProjects().manager.value={kind:'project'}
    await flushPromises()
    await w.get('[data-testid="workspace-name"]').setValue('Empty')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain('offline')
    vi.mocked(projectsApi.listProjects).mockResolvedValue({ projects: [{ ...shop, id: 'empty', name: 'Empty' }, ...projects] })
    await useProjects().refresh()
    expect(useProjects().selection.value).toBe('notes')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledTimes(2)
    expect(create.mock.calls[0]?.[0]).toEqual({ name: 'Empty', repos: [], icon:expect.objectContaining({type:'preset'}), requestId: expect.any(String) })
    expect(create.mock.calls[1]).toEqual(create.mock.calls[0])
    expect(useProjects().selection.value).toBe('empty')
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    w.unmount()
  })
})
