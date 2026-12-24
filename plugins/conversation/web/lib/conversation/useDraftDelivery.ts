import { computed, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/projects/web/contracts/client'
import { newClientMessageId } from '../../contracts/clientMessageId'
import type { ChatComposerDraft } from '../chat/useChatComposerDraft'
import type { ReactAnnotation } from '@/plugins/api/shared/types'
import type { useConversationChat } from './useConversationChat'
import { clearDelivery, deliveries, drafts, recordDelivery, useSessionDraft, type Draft } from '../../contracts/sessionDrafts'

/**
 * The composer belongs to a session. Every outgoing snapshot belongs to its
 * own delivery until acknowledged or explicitly recovered. A late response
 * can clear only the exact revision restored from that delivery.
 */
export function useDraftDelivery(
  sessionId: Ref<string>,
  draft: ChatComposerDraft,
  picks: Ref<ReactAnnotation[]>,
  chat: Pick<ReturnType<typeof useConversationChat>, 'send' | 'link'>,
  embedded: boolean,
) {
  const { t } = useI18n()
  const { input, attach, mention } = draft
  const key = computed(() => (embedded ? 'embed:' : '') + sessionId.value)
  const { capture, restore, restored, current } = useSessionDraft(key, draft, picks)
  let revision = 0
  const sendError = ref('')
  const checking = ref(new Set<string>())
  const failed = computed(() => deliveries.value.get(key.value) || [])
  const occupied = computed(
    () => !!(input.value || attach.attachments.value.length || mention.refs.value.length || picks.value.length),
  )
  const blocked = computed(() => {
    if (embedded) return false
    return failed.value.some(({ unknown, draft: sent }) =>
      unknown && sent.text === input.value &&
      JSON.stringify(sent.tokens) === JSON.stringify(mention.tokens.value) &&
      JSON.stringify(sent.picks) === JSON.stringify(picks.value) &&
      JSON.stringify(sent.images) === JSON.stringify(attach.attachments.value),
    )
  })

  watch(
    [key, input, mention.refs, () => attach.attachments.value.slice(), () => picks.value.slice()],
    () => {
      revision++
      sendError.value = ''
    },
    { flush: 'sync' },
  )

  /** Keep a concurrently edited draft intact if combining it with a withdrawn message would lose attachments. */
  function setAside() {
    const snapshot = capture()
    const id = snapshot.restoredId || newClientMessageId()
    if (!failed.value.some(item => item.id === id)) {
      recordDelivery(key.value, { id, draft: snapshot, error: t('pages.conversation.chat.draftKeptSeparate') })
    }
    restore()
  }

  function recover(id: string) {
    const failure = failed.value.find((item) => item.id === id)
    if (!failure || occupied.value) return
    restore({ ...failure.draft, restoredId: id, images: [...failure.draft.images], picks: [...failure.draft.picks] })
    if (!failure.unknown) clearDelivery(key.value, id)
  }

  function confirmed(owner: string, id: string) {
    if (!current()) return
    clearDelivery(owner, id)
    if (drafts.get(owner)?.restoredId === id) drafts.delete(owner)
    if (key.value === owner && restored.value === id) restore()
  }

  async function check(id: string) {
    const owner = key.value
    if (embedded || checking.value.has(id)) return
    checking.value.add(id)
    try {
      const receipt = await api.deliveryReceipt(sessionId.value, id)
      if (!current()) return
      if (receipt.state === 'accepted') confirmed(owner, id)
      if (receipt.state !== 'absent') return
      const row = deliveries.value.get(owner)?.find((item) => item.id === id)
      if (!row) return
      if (key.value === owner && restored.value === id) clearDelivery(owner, id)
      else recordDelivery(owner, { ...row, unknown: false })
    } catch {
      // A failed receipt check still leaves delivery unknown. No resend.
    } finally {
      checking.value.delete(id)
    }
  }

  watch(
    [
      () =>
        failed.value
          .filter((row) => row.unknown)
          .map((row) => row.id)
          .join(','),
      chat.link,
    ],
    () => {
      for (const row of failed.value) if (row.unknown) void check(row.id)
    },
    { immediate: true },
  )

  function title(row: Draft) {
    return (
      row.text || row.images[0]?.name || row.tokens[0]?.ref.title || row.picks[0]?.label || t('pages.conversation.chat.unsent')
    )
  }

  async function submit() {
    if (!occupied.value || blocked.value || attach.blockSendIfOversized()) return
    const owner = key.value
    const snapshot = capture()
    const references = mention.refs.value
    // An absent receipt can race the original POST. An unedited recovery
    // must replay the same id, including after navigation to another chat.
    const clientMessageId = snapshot.restoredId || newClientMessageId()
    drafts.delete(owner)
    restore()
    const sendingRevision = revision
    let failure = false
    function rejected(id: string, error: string, unknown: boolean) {
      if (!current()) return
      failure = true
      recordDelivery(owner, { id, draft: snapshot, unknown, error })
      if (sendingRevision === revision && owner === key.value) {
        recover(id)
        if (!unknown) sendError.value = error
      }
    }
    const ok = await chat.send(snapshot.text, snapshot.images, references, snapshot.picks, {
      clientMessageId,
      failed: rejected,
      confirmed: (id) => confirmed(owner, id),
    })
    if (ok && snapshot.restoredId) confirmed(owner, clientMessageId)
    if (!ok && !failure) rejected(clientMessageId, t('projects.unknown'), true)
  }
  return {
    submit,
    sendError,
    failed,
    checking,
    check,
    recover,
    setAside,
    restored,
    occupied,
    blocked,
    title,
    dismiss: (id: string) => clearDelivery(key.value, id),
  }
}
