import { nextTick, ref, shallowReactive, watch, onBeforeUnmount, type Ref } from 'vue'
import type { Conversation, ConversationCreateBody } from '@/plugins/api/transport/apiTypes'
import type { ChatComposerDraft } from '../lib/chat/useChatComposerDraft'
import type { ClarifyImage, PreviewPick } from '@/plugins/api/shared/types'
import type { ReferenceToken } from './referenceTokens'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { newClientMessageId } from './clientMessageId'

export interface Draft {
  text: string
  tokens: ReferenceToken[]
  images: ClarifyImage[]
  picks: PreviewPick[]
  restoredId?: string
  expectedShared?: boolean
}
export interface Delivery {
  id: string
  draft: Draft
  unknown?: boolean
  error?: string
}

// User-entered text and attachments stay in memory, never in shared localStorage.
// Store the attachment array itself so pending FileReader callbacks finish on
// the original draft even after a navigation.
export const drafts = shallowReactive(new Map<string, Draft>())
export const deliveries = ref(new Map<string, Delivery[]>())
// The home composer can unmount while workspace creation, chat creation or delivery is in flight.
// A restored draft retains this ID only until its next edit.
export interface HomeSubmission {
  id: string
  snapshot: Draft
  pending: boolean
  workspace?: { name: string; requestId: string }
  attempt?: { body: ConversationCreateBody; modelRoute: string }
  session?: Conversation
  navigation?: Promise<unknown>
  userMsgId?: string
  error?: string
}
export const homeSubmissions = shallowReactive(new Map<string, HomeSubmission>())
// A new request can use the same home composer while an earlier one finishes.
// Keep failed background submissions separate from any newer draft.
export const failedHomeSubmissions = shallowReactive(new Map<string, { key: string; request: HomeSubmission }>())

export function detachSubmission(key: string) {
  const request = homeSubmissions.get(key)
  if (!request?.pending) return
  if (drafts.get(key)?.restoredId === request.id) drafts.delete(key)
  homeSubmissions.delete(key)
}

export function failSubmission(key: string, request: HomeSubmission, error: string) {
  const failed = { ...request, pending: false, error }
  if (homeSubmissions.get(key) === request) homeSubmissions.set(key, failed)
  else failedHomeSubmissions.set(request.id, { key, request: failed })
}

export function beginSubmission(key: string, draft: Draft): HomeSubmission {
  const previous = homeSubmissions.get(key)
  // File reads have finished. Copy the entries without serializing large base64 strings.
  const request: HomeSubmission = previous && previous.id === draft.restoredId
    ? { ...previous, pending: true, error: '' }
    : {
        id: newClientMessageId(),
        snapshot: {
          ...draft,
          tokens: draft.tokens.map(token => ({ ...token, ref: { ...token.ref } })),
          images: draft.images.map(image => ({ ...image })),
          picks: draft.picks.map(pick => ({ ...pick })),
        },
        pending: true,
      }
  homeSubmissions.set(key, request)
  return request
}

// Keep the snapshot through the route change or side-tab replacement. The
// old composer saves its last revision on unmount, before the new pane mounts.
export async function finishSubmission(key: string, request: HomeSubmission, session: Conversation) {
  if (homeSubmissions.get(key) !== request) return
  const ready: HomeSubmission = { ...request, session }
  homeSubmissions.set(key, ready)
  try {
    // The active view (possibly a different mount) takes over on this tick.
    await nextTick()
    if (ready.navigation) {
      await ready.navigation
      await nextTick()
    }
  } finally {
    if (drafts.get(key)?.restoredId === request.id) drafts.delete(key)
    if (homeSubmissions.get(key) === ready) homeSubmissions.delete(key)
  }
}

// Only an acknowledged send can seed a transcript. Never post it again.
export function takeFirstTurn(sessionId: string) {
  for (const request of homeSubmissions.values()) {
    if (request.session?.id !== sessionId || !request.userMsgId) continue
    const { session, userMsgId, snapshot, id } = request
    delete request.userMsgId
    return { session, userMsgId, snapshot, id }
  }
}

let epoch = 0
// Clear only the deleted chats after their composers have unmounted.
export function discardChatDrafts(ids: string[]) {
  for (const id of ids) {
    drafts.delete(id)
    drafts.delete('side:' + id)
    homeSubmissions.delete('side:' + id)
    deliveries.value.delete(id)
  }
}

export function discardDrafts() {
  epoch++
  drafts.clear()
  homeSubmissions.clear()
  failedHomeSubmissions.clear()
  deliveries.value.clear()
}
const { user } = useAuth()
watch(() => user.value?.username, discardDrafts, { flush: 'sync' })

export function useSessionDraft(
  key: Ref<string>,
  { input, mention, attach, textareaComponent }: ChatComposerDraft,
  picks = ref<PreviewPick[]>([]),
  audience?: Readonly<Ref<boolean>>,
) {
  const owner = epoch
  const restored = ref('')
  const draftShared = ref<boolean>()
  watch(
    [input, mention.refs, () => attach.attachments.value.slice(), () => picks.value.slice()],
    () => {
      restored.value = ''
      // Keep the audience from the first edit, including across project refreshes.
      if (audience) {
        if (input.value || mention.refs.value.length || attach.attachments.value.length || picks.value.length) {
          draftShared.value ??= audience.value
        } else draftShared.value = undefined
      }
    },
    { flush: 'sync', deep: true },
  )
  function capture(): Draft {
    return {
      text: input.value,
      tokens: mention.tokens.value.slice(),
      images: attach.attachments.value,
      picks: picks.value,
      restoredId: restored.value || undefined,
      expectedShared: draftShared.value,
    }
  }
  function preserve(id: string) {
    if (!id || owner !== epoch) return
    const row = capture()
    if (row.text || row.images.length || row.tokens.length || row.picks.length) drafts.set(id, row)
    else drafts.delete(id)
  }
  function restore(row?: Draft) {
    mention.trigger.value = null
    mention.set(row?.text ?? '', row?.tokens ?? [])
    attach.attachments.value = row?.images ?? []
    attach.notice.value = null
    picks.value = row?.picks ?? []
    restored.value = row?.restoredId ?? ''
    draftShared.value = row?.expectedShared
    textareaComponent.value?.resize()
  }
  watch(
    key,
    (id, previous) => {
      if (previous) preserve(previous)
      restore(drafts.get(id))
    },
    { immediate: true },
  )
  onBeforeUnmount(() => preserve(key.value))
  return { capture, restore, restored, draftShared, current: () => owner === epoch }
}

export function recordDelivery(sessionId: string, row: Delivery) {
  const list = deliveries.value.get(sessionId) || []
  deliveries.value.set(sessionId, [...list.filter((item) => item.id !== row.id), row])
}

export function clearDelivery(sessionId: string, id: string) {
  const list = (deliveries.value.get(sessionId) || []).filter((item) => item.id !== id)
  if (list.length) deliveries.value.set(sessionId, list)
  else deliveries.value.delete(sessionId)
}
