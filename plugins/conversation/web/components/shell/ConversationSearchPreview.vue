<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import ChatFileAttachment from '@/components/ui/ChatFileAttachment.vue'
import ChatImageThumb from '@/components/ui/ChatImageThumb.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { attachmentDisplayName, isImageAttachment } from '@/plugins/api/shared/attachments'
import { imgSrc } from '@/plugins/api/shared/imageSource'
import { codedErrorMessage } from '@/plugins/api/transport/apiErrors'
import type { ConversationMessage } from '@/plugins/api/transport/apiTypes'
import { api } from '../../contracts/client'
import { githubRepoOf } from '../../contracts/referenceDisplay'
import { turnsFromMessages } from '../../lib/conversation/acpTurn'
import ConversationTurns from '../conversation/ConversationTurns.vue'
import type { SearchResult } from './useConversationSearch'

const props = defineProps<{ result?: SearchResult; loading: boolean; pattern: RegExp | null; compact: boolean }>()
defineEmits<{ open: []; back: [] }>()
const { t, te } = useI18n()
const { user } = useAuth()
const session = computed(() => props.result?.session)
const matches = computed(() => props.result?.matches ?? [])
const index = ref(0)
const target = computed(() => matches.value[index.value]?.messageId)
const transcript = ref<HTMLElement>()
const image = ref<{ src: string; label: string }>()
const messages = shallowRef<ConversationMessage[]>([])
const pending = ref(false)
const failure = ref('')
const retry = ref(0)
const cache = new Map<string, ConversationMessage[]>()
const turns = computed(() => turnsFromMessages(messages.value, key => {
  const label = `pages.conversation.tools.${key}`
  return te(label) ? t(label) : ''
}, t('pages.conversation.toolFallback')))

watch([() => session.value?.id, () => props.pattern], () => { index.value = 0 })
watch([() => session.value?.id, target, retry], async ([id, around], _, onCleanup) => {
  failure.value = ''
  pending.value = false
  if (id && around && messages.value.some(m => m.sessionId === id && m.id === around)) return
  messages.value = []
  if (!id) return
  const key = JSON.stringify([id, session.value?.updatedAt, around])
  const saved = cache.get(key)
  if (saved) {
    messages.value = saved
    return
  }
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  pending.value = true
  try {
    const page = await api.previewConversation(id, around, controller.signal)
    if (controller.signal.aborted) return
    messages.value = page.messages
    cache.set(key, page.messages)
    if (cache.size > 8) cache.delete(cache.keys().next().value!)
  } catch (error) {
    if (!controller.signal.aborted) failure.value = codedErrorMessage(error) || t('common.loading.failed')
  } finally {
    if (!controller.signal.aborted) pending.value = false
  }
}, { immediate: true })

// Highlight ranges without rewriting Chat's Markdown nodes or their handlers.
function clearHighlights() {
  globalThis.CSS?.highlights?.delete('chat-match')
  globalThis.CSS?.highlights?.delete('chat-current')
}
onBeforeUnmount(clearHighlights)
watch([messages, () => props.pattern, target], async () => {
  clearHighlights()
  await nextTick()
  const root = transcript.value
  if (!root) return
  root.scrollTop = 0
  const anchor = [...root.querySelectorAll<HTMLElement>('[data-chat-message-id], [data-reply-id]')]
    .find(node => (node.dataset.chatMessageId || node.dataset.replyId)?.slice(2) === target.value)
  let current: Range | undefined
  if (props.pattern && globalThis.CSS?.highlights && typeof Highlight !== 'undefined') {
    const marks = new Highlight()
    for (const prose of root.querySelectorAll('.chat-prose')) {
      const walker = document.createTreeWalker(prose, NodeFilter.SHOW_TEXT)
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        for (const match of (node.textContent ?? '').matchAll(props.pattern)) {
          const range = new Range()
          range.setStart(node, match.index!)
          range.setEnd(node, match.index! + match[0].length)
          if (!current && anchor?.contains(node)) current = range
          else marks.add(range)
        }
      }
    }
    CSS.highlights.set('chat-match', marks)
    if (current) CSS.highlights.set('chat-current', new Highlight(current))
  }
  const rect = (current ?? anchor)?.getBoundingClientRect()
  if (rect) root.scrollTop = rect.top - root.getBoundingClientRect().top - Math.min(100, root.clientHeight / 4)
  else root.scrollTop = root.scrollHeight
}, { flush: 'post', immediate: true })
</script>

<template>
  <section class="flex min-h-0 min-w-0 flex-col" :aria-label="t('shell.chatSearch.preview')" data-testid="chat-search-preview">
    <div class="chat-pane chat-thread flex min-h-0 flex-1 flex-col" :aria-busy="loading || pending">
      <div ref="transcript" class="chat-pane-transcript scroll-area min-h-0 flex-1 overflow-y-auto overscroll-contain">
        <div v-if="loading || pending" class="chat-pane-column app-skeleton" aria-hidden="true" data-testid="chat-search-loading">
          <div v-for="n in 2" :key="n" class="preview-placeholder">
            <div class="app-skeleton__block" />
            <AppSkeleton list :rows="4 - n" />
          </div>
        </div>
        <div v-else-if="failure" class="grid h-full place-content-center gap-2 text-center text-sm text-txt2" role="alert">
          {{ failure }}
          <button type="button" class="text-txt" @click="retry++">{{ t('common.loading.retry') }}</button>
        </div>
        <p v-else-if="session && !turns.length" class="grid h-full place-content-center text-sm text-txt3">
          {{ t('shell.chatSearch.noHistory') }}
        </p>
        <div v-else-if="session" :key="session.id" class="chat-pane-column space-y-6">
          <ConversationTurns
            :turns="turns" :online="false"
            :default-repo="githubRepoOf(session.repos?.[0]?.repoUrl)"
            :shared-chat-links-only="session.shared && session.userId !== user?.username"
          >
            <template #attachments="{ turn }">
              <div v-if="turn.images?.length" class="flex flex-wrap justify-end gap-1.5">
                <template v-for="(item, i) in turn.images" :key="i">
                  <ChatImageThumb
                    v-if="isImageAttachment(item)" lazy mode="previewable" size="md" thumb-class="rounded-md"
                    :src="imgSrc(item)" :label="attachmentDisplayName(item, i)" :alt="attachmentDisplayName(item, i)"
                    @preview="image = { src: imgSrc(item), label: attachmentDisplayName(item, i) }"
                  />
                  <ChatFileAttachment v-else :attachment="item" :src="imgSrc(item)" />
                </template>
              </div>
            </template>
          </ConversationTurns>
        </div>
      </div>
    </div>
    <footer class="flex h-[50px] shrink-0 items-center gap-1 border-t border-line px-3 text-xs text-txt3">
      <button v-if="compact" v-hover-ink type="button" class="control" :aria-label="t('shell.chatSearch.back')" @click="$emit('back')">
        <Icon name="arrow-left" :size="16" />
      </button>
      <div v-if="pending" role="status" class="flex min-w-0 items-center gap-1.5">
        <Icon name="spinner" :size="15" />
        <span class="truncate">{{ t(compact ? 'common.loading.inProgress' : 'pages.conversation.chat.loadingHistory') }}</span>
      </div>
      <template v-else-if="matches.length">
        <span aria-live="polite" class="whitespace-nowrap">{{ index + 1 }} / {{ matches.length }}</span>
        <button v-hover-ink type="button" class="control" :aria-label="t('shell.chatSearch.previous')" :disabled="matches.length < 2"
          @click="index = (index - 1 + matches.length) % matches.length">
          <Icon name="chevron-down" :size="14" class="rotate-180" />
        </button>
        <button v-hover-ink type="button" class="control" :aria-label="t('shell.chatSearch.next')" :disabled="matches.length < 2"
          @click="index = (index + 1) % matches.length">
          <Icon name="chevron-down" :size="14" />
        </button>
      </template>
      <button v-hover-ink type="button" :disabled="!session" class="ml-auto flex h-9 shrink-0 items-center gap-2 rounded-lg px-2 text-[13px] font-semibold text-txt disabled:opacity-40"
        data-testid="chat-search-open" @click="$emit('open')">
        {{ t('shell.chatSearch.open') }} <kbd v-if="!compact" class="rounded border border-line px-1 text-xs font-normal text-txt3">↵</kbd>
      </button>
    </footer>
    <ChatImagePreviewModal v-if="image" open v-bind="image" @close="image = undefined" />
  </section>
</template>

<style scoped>
.control { display: grid; place-items: center; width: 28px; height: 32px; border-radius: 8px; }
.control:disabled { opacity: .4; }
.preview-placeholder + .preview-placeholder { margin-top: 54px; }
.preview-placeholder > .app-skeleton__block {
  width: 64%; height: 47px; margin: 0 0 52px auto; border-radius: 18px 18px 7px 18px;
}
.preview-placeholder + .preview-placeholder > .app-skeleton__block { width: 40%; }
.preview-placeholder :deep(.app-skeleton) { animation: none; }
.preview-placeholder :deep(.app-skeleton__row) { height: 11px; margin-top: 12px; }
.preview-placeholder :deep(.app-skeleton__row:last-child) { width: 54%; }
:global(::highlight(chat-match)) { background: #ffd56880; color: inherit; }
:global(::highlight(chat-current)) { background: #ffcb53; color: #27200e; }
@media (pointer: coarse) {
  .control { width: 40px; height: 44px; }
}
</style>
