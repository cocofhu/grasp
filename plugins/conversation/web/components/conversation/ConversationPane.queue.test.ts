// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { computed, h, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import { referenceSource } from '../../contracts/referenceSources'
import { toReferenceInput } from '../../contracts/referenceTokens'
import type { ConversationQueueItem } from '../../lib/conversation/useConversationChat'

const box = vi.hoisted(() => ({
  calls: [] as string[],
  busy: true,
  openingId: '',
  confirmed: undefined as undefined | import('vue').Ref<string>,
  cancel: vi.fn(),
  send: vi.fn(async (..._args: unknown[]) => true),
  removeQueued: vi.fn(async (_id: string) => undefined),
  reorderQueued: vi.fn(async (_from: number, _to: number) => undefined),
  takeQueued: vi.fn(async (_id: string): Promise<unknown> => null),
  queued: undefined as undefined | import('vue').Ref<ConversationQueueItem[]>,
  displayQueued: undefined as undefined | import('vue').Ref<ConversationQueueItem[]>,
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
  RouterLink: { props: ['to'], setup: (props: { to: string }, { slots }: { slots: { default?: () => unknown } }) => () => h('a', { href: props.to }, slots.default?.() as never) },
}))
vi.mock('@plugins/conversation/web/contracts/client', () => ({
  blobContentUrl: (ref: string) => `/api/blobs/${ref.slice(5)}`,
  api: {},
}))
vi.mock('@plugins/reference/web/contracts/client', () => ({
  client: { session: vi.fn(async () => ({ lane: 'conversation', items: [] })) },
}))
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
    openingId: ref(box.openingId),
    session: ref({
      id: 's1', title: 'Conversation', agentName: 'Coder', status: 'running', projectId: 'shop',
      repos: [{ position: 0, repositoryId: 'p1', name: 'web', repoUrl: 'https://github.com/acme/web.git', repoDirName: 'web', branch: 'main' }],
    }),
    turns: ref([]),
    queued: box.queued,
    displayQueued: box.displayQueued,
    busy: ref(box.busy),
    confirmedActiveId: box.confirmed,
    cancel: box.cancel,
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
    removeQueued: box.removeQueued,
    reorderQueued: box.reorderQueued,
    takeQueued: box.takeQueued,
  }),
}))

import ConversationPane from './ConversationPane.vue'
import pages from '@/locales/zh-CN/pages.json'
import { withoutReference } from '@/test/plugins'
import { discardDrafts } from '../../contracts/sessionDrafts'

box.queued = ref<ConversationQueueItem[]>([])
box.displayQueued = ref<ConversationQueueItem[]>([])

const issue: MessageReference = referenceSource('github_issue')
  ? { kind: 'github_issue', target: 'acme/web#3', title: 'Bug', id: 'ref-1', access: 'ok' }
  : { kind: 'conversation', target: 's3', title: '#3', id: 'ref-1', access: 'ok' }
const image = { mimeType: 'image/png', ref: 'blob:abc', name: 'shot.png' }
const qa: ConversationQueueItem = { id: 'qa', text: '修一下 @#3', images: [image], references: [issue] }
const qb: ConversationQueueItem = { id: 'qb', text: 'second', images: [] }
const local: ConversationQueueItem = { id: 'local-1', text: 'not yet', images: [], local: true }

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

const rows = (w: ReturnType<typeof mountPane>) => w.findAll('[data-testid="conversation-queue"] [data-testid="clarify-queue-item"]')
const textarea = (w: ReturnType<typeof mountPane>) => w.find('textarea').element as HTMLTextAreaElement

beforeEach(() => {
  discardDrafts()
  box.calls = []
  box.busy = true
  box.openingId = ''
  box.confirmed = ref('active')
  box.cancel.mockClear()
  box.send.mockReset()
  box.send.mockImplementation(async (text: unknown) => {
    box.calls.push(`send:${String(text)}`)
    return true
  })
  box.removeQueued.mockClear()
  box.reorderQueued.mockClear()
  box.takeQueued.mockReset()
  box.takeQueued.mockImplementation(async (id: string) => {
    box.calls.push(`take:${id}`)
    const item = box.queued!.value.find((q) => q.id === id)
    return item ? { ...item, images: item.images.slice() } : null
  })
  box.queued!.value = [qa, qb, local]
  // A drag not yet confirmed by the server: display order differs from queued.
  box.displayQueued!.value = [qb, qa, local]
  document.body.innerHTML = ''
})

describe('ConversationPane queue', () => {
  it.each(['edit', 'cancel'])('offers %s on the queued first message without repeating it in the panel', async action => {
    box.busy = false
    box.openingId = qb.id
    box.confirmed!.value = ''
    box.queued!.value = [qb]
    box.displayQueued!.value = [qb]
    const w = mountPane()
    try {
      await flushPromises()
      expect(w.get('.chat-user-message').text()).toContain(qb.text)
      expect(w.find('[data-testid="conversation-queue"]').exists()).toBe(false)
      const queue = w.get('[data-testid="conversation-opening-queued"]')
      await queue.get('[data-testid="clarify-queue-' + action + '"]').trigger('click')
      await flushPromises()
      if (action === 'edit') {
        expect(box.takeQueued).toHaveBeenCalledWith(qb.id)
        expect(textarea(w).value).toBe(qb.text)
      } else expect(box.removeQueued).toHaveBeenCalledWith(qb.id)
      expect(box.send).not.toHaveBeenCalled()
    } finally {
      w.unmount()
    }
  })

  it.skipIf(withoutReference)('renders the shared queue panel in display order with locked local rows and reference chips', async () => {
    const w = mountPane()
    await flushPromises()
    expect(w.find('[data-testid="conversation-queue-panel"]').exists()).toBe(true)
    const list = rows(w)
    expect(list.map((row) => row.text())).toEqual([expect.stringContaining('second'), expect.stringContaining('修一下'), expect.stringContaining('not yet')])
    expect(list[1]!.find('[data-testid="conversation-reference-chip"]').text()).toContain('#3')
    expect(list[2]!.attributes('draggable')).toBe('false')
    expect(list[2]!.findAll('button')).toHaveLength(0)
    expect(list[0]!.find('[data-testid="clarify-queue-edit"]').exists()).toBe(true)
  })

  it('only enables stop while a running turn has a confirmed ID', async () => {
    const w = mountPane()
    await flushPromises()
    const stop = w.get('[data-testid="conversation-stop"]')
    await stop.trigger('click')
    expect(box.cancel).toHaveBeenCalledOnce()
    box.confirmed!.value = ''
    await flushPromises()
    expect(stop.attributes('disabled')).toBeDefined()
    await stop.trigger('click')
    expect(box.cancel).toHaveBeenCalledOnce()
    box.confirmed!.value = 'resumed'
    await flushPromises()
    await stop.trigger('click')
    expect(box.cancel).toHaveBeenCalledTimes(2)
    w.unmount()
  })

  it('keeps stop disabled while only waiters have been acknowledged', async () => {
    box.busy = false
    box.confirmed!.value = ''
    const w = mountPane()
    await flushPromises()
    await w.get('[data-testid="conversation-stop"]').trigger('click')
    expect(w.get('[data-testid="conversation-stop"]').attributes('disabled')).toBeDefined()
    expect(box.cancel).not.toHaveBeenCalled()
    box.queued!.value = [local]
    await flushPromises()
    expect(w.find('[data-testid="conversation-stop"]').exists()).toBe(false)
    w.unmount()
  })

  it('hides the queue panel when nothing is queued', async () => {
    box.queued!.value = []
    box.displayQueued!.value = []
    const w = mountPane()
    await flushPromises()
    expect(w.find('[data-testid="conversation-queue"]').exists()).toBe(false)
  })

  it('reorders and removes by display position', async () => {
    const w = mountPane()
    await flushPromises()
    const list = rows(w)
    await list[1]!.trigger('dragstart', { dataTransfer: { setData() {}, getData: () => '1' } })
    await list[0]!.trigger('drop', { dataTransfer: { getData: () => '1' } })
    expect(box.reorderQueued).toHaveBeenCalledWith(1, 0)
    await list[0]!.find('[data-testid="clarify-queue-cancel"]').trigger('click')
    expect(box.removeQueued).toHaveBeenCalledWith('qb')
  })

  it.skipIf(withoutReference)('withdraws a queued message into the composer with its text, images, references and picks', async () => {
    const pick = { selector: '#headline', label: 'Headline' }
    box.takeQueued.mockResolvedValueOnce({ id: 'qa', text: '修一下 @#3', images: [image], references: [issue], annotations: [pick] })
    const w = mountPane()
    await flushPromises()
    await rows(w)[1]!.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    expect(box.takeQueued).toHaveBeenCalledWith('qa')
    expect(box.send).not.toHaveBeenCalled()
    expect(textarea(w).value).toBe('修一下 @#3')
    expect(w.findAll('[data-testid="conversation-composer-references"] [data-testid="conversation-reference-chip"]')).toHaveLength(1)
    expect(w.find('.pending-attach-remove').exists()).toBe(true)
    expect(w.get('[data-testid="conversation-preview-pick"]').text()).toBe('#headline')
    await w.find('[data-testid="conversation-send"]').trigger('click')
    await flushPromises()
    expect(box.send).toHaveBeenCalledWith('修一下 @#3', [image], [issue], [pick], expect.any(Object))
  })

  it.skipIf(!referenceSource('artifact'))('retains a saved file revision when resending a withdrawn queue item', async () => {
    const file = { kind: 'artifact', target: 'file1', title: 'report.pdf', anchor: '2' }
    box.takeQueued.mockResolvedValueOnce({ id: 'qa', text: 'check @report.pdf', images: [], references: [file] })
    const w = mountPane()
    await flushPromises()
    await rows(w)[1]!.get('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="conversation-send"]').trigger('click')
    await flushPromises()
    const refs = box.send.mock.calls[0]![2] as MessageReference[]
    expect(refs.map(toReferenceInput)).toEqual([{ kind: 'artifact', target: 'file1', revision: 2 }])
    w.unmount()
  })

  it.skipIf(!referenceSource('artifact')).each([
    { count: 5, target: 'extra' },
    { count: 1, target: 'file1' },
  ])('keeps an intervening draft recoverable when withdrawing $count references alongside $target', async ({ count, target }) => {
    const files = Array.from({ length: count }, (_, i) => ({
      kind: 'artifact' as const, target: 'file' + (i + 1), title: 'report' + i + '.md', anchor: '2',
    }))
    const item = { id: 'qa', text: files.map(file => '@' + file.title).join(' '), references: files, images: [] }
    box.queued!.value = box.displayQueued!.value = [item]
    let release!: () => void
    box.takeQueued.mockImplementationOnce(() => new Promise(resolve => { release = () => resolve(item) }))
    const w = mountPane()
    await flushPromises()
    await rows(w)[0]!.get('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    const draft = w.getComponent({ name: 'ChatComposer' }).props('draft') as import('../../lib/chat/useChatComposerDraft').ChatComposerDraft
    const newer = { kind: 'artifact' as const, target, title: 'new.md', revision: 3 }
    expect(draft.mention.insert(newer)).toBe('ok')
    draft.attach.attachments.value = [image]
    release()
    await flushPromises()
    expect(box.send).not.toHaveBeenCalled()
    expect(textarea(w).value).toBe(item.text)
    expect(draft.mention.refs.value).toEqual(files)
    expect(draft.attach.attachments.value).toEqual([])
    expect(w.get('[data-testid="conversation-recover-draft"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="conversation-send"]').trigger('click')
    await flushPromises()
    expect(box.send).toHaveBeenCalledWith(item.text, [], files, [], expect.any(Object))
    await w.get('[data-testid="conversation-recover-draft"]').trigger('click')
    expect(textarea(w).value).toBe('@new.md ')
    expect(draft.mention.refs.value).toEqual([newer])
    expect(draft.attach.attachments.value).toEqual([image])
    await w.get('[data-testid="conversation-send"]').trigger('click')
    await flushPromises()
    expect(box.send).toHaveBeenLastCalledWith('@new.md ', [image], [newer], [], expect.any(Object))
    w.unmount()
  })

  it('preserves a literal selector example when editing a queued message', async () => {
    const text = 'Example\n\nSelected page elements:\n/page · #title'
    box.takeQueued.mockResolvedValueOnce({ id: 'qa', text, images: [] })
    const w = mountPane()
    await flushPromises()
    await rows(w)[1]!.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    expect(textarea(w).value).toBe(text)
    expect(w.find('[data-testid="conversation-preview-pick"]').exists()).toBe(false)
    w.unmount()
  })

  it('queues an unsent draft before withdrawing the target', async () => {
    const w = mountPane()
    await flushPromises()
    await w.find('textarea').setValue('draft first')
    await rows(w)[0]!.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    expect(box.calls).toEqual(['send:draft first', 'take:qb'])
    expect(textarea(w).value).toBe('second')
  })

  it('keeps the draft and skips the withdrawal when the draft fails to send', async () => {
    box.send.mockImplementation(async () => false)
    const w = mountPane()
    await flushPromises()
    await w.find('textarea').setValue('draft first')
    await rows(w)[0]!.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    expect(box.takeQueued).not.toHaveBeenCalled()
    expect(textarea(w).value).toBe('draft first')
  })

  it.skipIf(withoutReference)('keeps the entire earlier draft available after another send and an edit', async () => {
    const pick = { selector: '#headline', label: 'Headline' }
    const w = mountPane()
    await flushPromises()
    let reject!: () => void
    box.send.mockImplementationOnce((...args) => new Promise<boolean>(resolve => {
      const observer = args[4] as import('../../lib/conversation/useConversationChat').ConversationSendObserver
      reject = () => {
        observer.failed('A', 'queue full', false)
        resolve(false)
      }
    }))
    const draft = w.getComponent({ name: 'ChatComposer' }).props('draft') as import('../../lib/chat/useChatComposerDraft').ChatComposerDraft
    box.takeQueued.mockResolvedValueOnce({ ...qa, annotations: [pick] })
    await rows(w)[1]!.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="conversation-send"]').trigger('click')
    await w.find('textarea').setValue('B')
    await w.get('[data-testid="conversation-send"]').trigger('click')
    await w.find('textarea').setValue('C')
    const later = { ...image, name: 'C.png' }
    draft.attach.attachments.value = [later]
    reject()
    await flushPromises()
    const restore = w.get('[data-testid="conversation-recover-draft"]')
    expect(restore.attributes('disabled')).toBeDefined()
    expect(textarea(w).value).toBe('C')
    expect(draft.attach.attachments.value).toEqual([later])
    await w.find('textarea').setValue('')
    expect(restore.attributes('disabled')).toBeDefined()
    draft.attach.clearAttachments()
    await flushPromises()
    await restore.trigger('click')
    expect(textarea(w).value).toBe(qa.text)
    expect(draft.mention.refs.value).toEqual([issue])
    expect(draft.attach.attachments.value).toEqual([image])
    expect(w.get('[data-testid="conversation-preview-pick"]').text()).toBe('#headline')
    expect(box.send).toHaveBeenCalledTimes(2)
    await w.setProps({ sessionId: 's2' })
    expect(w.find('[data-testid="conversation-send-failure"]').exists()).toBe(false)
    expect(textarea(w).value).toBe('')
    w.unmount()
  })

  it('leaves the composer untouched when the withdrawal fails', async () => {
    box.takeQueued.mockImplementation(async () => null)
    const w = mountPane()
    await flushPromises()
    await rows(w)[1]!.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await flushPromises()
    expect(box.takeQueued).toHaveBeenCalledWith('qa')
    expect(textarea(w).value).toBe('')
    expect(w.find('[data-testid="conversation-composer-references"]').exists()).toBe(false)
    expect(w.find('.pending-attach-remove').exists()).toBe(false)
  })
})
