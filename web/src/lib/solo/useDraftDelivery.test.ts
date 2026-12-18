// @vitest-environment happy-dom
import { ref, defineComponent } from 'vue'
import { mount, flushPromises } from '@vue/test-utils'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/lib/shared/i18n'
import { api } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'
import { useChatComposerDraft } from '@/lib/chat/useChatComposerDraft'
import { loadAppMessages } from '@/test/appMessages'
import { composeInto, deliveries, discardDrafts, drafts } from './sessionDrafts'
import { useDraftDelivery } from './useDraftDelivery'
import type { ReactAnnotation } from '@/lib/shared/types'
import type { useSoloChat } from './useSoloChat'

type Send = ReturnType<typeof useSoloChat>['send']
const send = vi.fn<Send>()
function render(id = 's1') {
  let state!: ReturnType<typeof setup>
  function setup() {
    const session = ref(id)
    const draft = useChatComposerDraft()
    const picks = ref<ReactAnnotation[]>([])
    const link = ref('open')
    const delivery = useDraftDelivery(session, draft, picks, { send, link } as never, false)
    return { session, draft, picks, link, delivery }
  }
  const wrapper = mount(
    defineComponent({
      setup() {
        state = setup()
        return () => null
      },
    }),
    { global: { plugins: [i18n] } },
  )
  return { ...state, wrapper }
}
beforeAll(() => loadAppMessages())
beforeEach(() => {
  useAuth().setUser({ username: 'alice', expiresAt: '2099-01-01T00:00:00Z' })
  discardDrafts()
  send.mockReset()
  vi.spyOn(api, 'deliveryReceipt').mockResolvedValue({ state: 'unknown' })
})
afterEach(() => vi.restoreAllMocks())

describe('session composer and delivery recovery', () => {
  it('preserves attachments, references and preview selections by chat across navigation', async () => {
    const { session, draft, picks, wrapper } = render()
    draft.mention.set('Read @notes', [{ start: 5, end: 11, ref: { kind: 'solo', target: 's3', title: 'notes' } }])
    draft.attach.attachments.value = [{ name: 'report.pdf' } as never]
    picks.value = [{ label: 'header' } as never]
    session.value = 's2'
    await flushPromises()
    expect(draft.input.value).toBe('')
    expect(draft.mention.refs.value).toEqual([])
    expect(draft.attach.attachments.value).toEqual([])
    expect(picks.value).toEqual([])
    composeInto('s1', 'Additional feedback')
    draft.input.value = 'Separate notes'
    session.value = 's1'
    await flushPromises()
    expect(draft.input.value).toBe('Read @notes\n\nAdditional feedback')
    expect(draft.mention.refs.value[0]?.target).toBe('s3')
    expect(draft.attach.attachments.value[0]?.name).toBe('report.pdf')
    expect(picks.value[0]?.label).toBe('header')
    wrapper.unmount()
    expect(drafts.get('s2')?.text).toBe('Separate notes')
    useAuth().clearUser()
    expect(drafts.size).toBe(0)
  })

  it('delivers indentation and the final newline exactly as edited', async () => {
    send.mockResolvedValueOnce(true)
    const { draft, delivery, wrapper } = render()
    const text = '    return total  \n'
    draft.input.value = text
    await delivery.submit()
    expect(send.mock.calls[0]?.[0]).toBe(text)
    wrapper.unmount()
  })

  it('keeps an explicit rejection visible until the restored draft is edited', async () => {
    send.mockImplementationOnce(async (_text, _images, _refs, _picks, obs) => {
      obs!.failed(obs!.clientMessageId, 'Queue full', false)
      return false
    })
    const { draft, delivery, wrapper } = render()
    draft.input.value = 'Review'
    await delivery.submit()
    expect(draft.input.value).toBe('Review')
    expect(delivery.sendError.value).toBe('Queue full')
    expect(delivery.blocked.value).toBe(false)
    draft.input.value = 'Corrected'
    expect(delivery.sendError.value).toBe('')
    wrapper.unmount()
  })

  it('keeps unknown sends and checks the receipt before permitting an explicit resend', async () => {
    send.mockImplementationOnce(async (_text, _images, _refs, _picks, obs) => {
      obs!.failed(obs!.clientMessageId, 'offline', true)
      return false
    })
    const { draft, delivery, wrapper } = render()
    draft.input.value = 'Review'
    await delivery.submit()
    await flushPromises()
    const id = delivery.failed.value[0]!.id
    expect(api.deliveryReceipt).toHaveBeenCalledWith('s1', id)
    expect(delivery.blocked.value).toBe(true)
    expect(draft.input.value).toBe('Review')
    await delivery.submit()
    expect(send).toHaveBeenCalledTimes(1)
    vi.mocked(api.deliveryReceipt)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ state: 'absent' })
    await delivery.check(id)
    expect(delivery.blocked.value).toBe(true)
    await delivery.check(id)
    expect(delivery.blocked.value).toBe(false)
    expect(send).toHaveBeenCalledTimes(1)
    send.mockResolvedValueOnce(true)
    await delivery.submit()
    expect(send).toHaveBeenCalledTimes(2)
    expect(deliveries.value.size).toBe(0)
    wrapper.unmount()
  })

  it('clears only an acknowledged recovery, even while viewing a different chat', async () => {
    send.mockResolvedValue(false)
    const { session, draft, delivery, wrapper } = render()
    draft.input.value = 'A'
    await delivery.submit()
    await flushPromises()
    const id = delivery.failed.value[0]!.id
    session.value = 's2'
    await flushPromises()
    draft.input.value = 'B'
    const obs = send.mock.calls[0]![4]!
    obs.confirmed(id)
    expect(draft.input.value).toBe('B')
    session.value = 's1'
    await flushPromises()
    expect(draft.input.value).toBe('')
    expect(delivery.failed.value).toEqual([])
    wrapper.unmount()
  })

  it('protects a newer draft against delayed rejections and account changes', async () => {
    let release!: () => void
    send.mockImplementation(
      () =>
        new Promise((resolve) => {
          release = () => resolve(false)
        }),
    )
    const { draft, delivery, wrapper } = render()
    draft.input.value = 'Previous'
    const pending = delivery.submit()
    draft.input.value = 'New text'
    release()
    await pending
    expect(draft.input.value).toBe('New text')
    const id = delivery.failed.value[0]!.id
    delivery.recover(id)
    expect(draft.input.value).toBe('New text')
    vi.mocked(api.deliveryReceipt).mockResolvedValueOnce({ state: 'accepted' })
    await delivery.check(id)
    expect(draft.input.value).toBe('New text')
    const other = delivery.submit()
    useAuth().clearUser()
    release()
    await other
    wrapper.unmount()
    expect(deliveries.value.size).toBe(0)
    expect(drafts.size).toBe(0)
  })
})
