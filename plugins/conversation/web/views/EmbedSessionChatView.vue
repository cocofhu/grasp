<script setup lang="ts">
import { getFeatures } from '@/plugins/api/features'
import { codedErrorMessage } from '@/plugins/api/transport/apiErrors'
import { onMounted, onUnmounted, provide, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPane from '../components/conversation/ConversationPane.vue'
import { conversationEmbedClient } from '../lib/conversation/conversationEmbedClient'
import {
  EMBED_PAGE_PICK_KEY, EMBED_PICK_REQUEST_MESSAGE, EMBED_LANG_MESSAGE, EMBED_READY_MESSAGE, EMBED_SESSION_MESSAGE,
  clearEmbedSession, loadEmbedSession, parseEmbedPickMessage, parseEmbedThemeFromHash, parseEmbedLocaleFromHash,
  parseEmbedThemeMessage, parseEmbedTicketFromHash, redeemEmbedTicket, saveEmbedSession,
} from '../contracts/embedChat'
import { setThemeOverride } from '@/plugins/api/shared/theme'
import { LOCALE_STORAGE_KEY, locale, setLocale } from '@/plugins/api/shared/locale'
import { createEmbedImagePreview, EMBED_IMAGE_PREVIEW_KEY } from '../lib/inbox/embedImagePreview'
import { createEmbedDemoPreview, EMBED_DEMO_PREVIEW_KEY } from '../lib/inbox/embedDemoPreview'

const { t } = useI18n()
const route = useRoute()
const sessionId = String(route.params.sessionId || '')

const phase = ref<'connecting' | 'ready' | 'expired' | 'network'>('connecting')
const connectionError = ref('')
const conversation = ref<ReturnType<typeof conversationEmbedClient>>()
const conversationChat = ref<InstanceType<typeof ConversationPane> | null>(null)
let announced = false
let disposed = false

function postToPage(msg: Record<string, unknown>) {
  if (window.parent !== window) window.parent.postMessage(msg, parentOrigin())
}

if (window.parent !== window) {
  provide(EMBED_PAGE_PICK_KEY, () => {
    if (phase.value === 'ready') postToPage({ type: EMBED_PICK_REQUEST_MESSAGE })
  })
}

const embedImagePreview = createEmbedImagePreview({
  sessionId,
  post: (msg) => postToPage(msg),
})
provide(EMBED_IMAGE_PREVIEW_KEY, embedImagePreview)

const embedDemoPreview = createEmbedDemoPreview({
  sessionId,
  post: (msg) => postToPage(msg),
})
provide(EMBED_DEMO_PREVIEW_KEY, embedDemoPreview)

function takeHash(): string {
  const hash = window.location.hash
  if (hash) history.replaceState(history.state, '', `${window.location.pathname}${window.location.search}`)
  return hash
}

async function connect() {
  phase.value = 'connecting'
  connectionError.value = ''
  const hash = takeHash()
  const theme = parseEmbedThemeFromHash(hash)
  if (theme) setThemeOverride(theme)
  const lang = parseEmbedLocaleFromHash(hash)
  if (lang) await setLocale(lang)
  if (disposed) return
  const ticket = parseEmbedTicketFromHash(hash)
  let session = loadEmbedSession(sessionId)
  if (ticket) {
    try {
      const next = await redeemEmbedTicket(ticket, sessionId)
      if (disposed) return
      if (next) {
        saveEmbedSession(sessionId, next)
        session = next
      }
    } catch (err) {
      if (!session) {
        connectionError.value = codedErrorMessage(err)
        phase.value = 'network'
        return
      }
    }
  }
  if (!session) return expire()
  conversation.value = conversationEmbedClient(sessionId, session.token, expire)
  phase.value = 'ready'
}

function expire() {
  if (disposed) return
  clearEmbedSession(sessionId)
  conversation.value = undefined
  phase.value = 'expired'
  postToPage({ type: EMBED_SESSION_MESSAGE, ok: false })
}

function ready() {
  if (announced || phase.value !== 'ready') return
  announced = true
  postToPage({ type: EMBED_READY_MESSAGE, artifacts: !!getFeatures().artifacts })
  postLang()
}

function parentOrigin(): string {
  return window.location.ancestorOrigins?.[0] || '*'
}

function postLang() {
  postToPage({ type: EMBED_LANG_MESSAGE, lang: locale.value })
}

watch(locale, () => {
  if (announced) postLang()
})

function onStorage(e: StorageEvent) {
  if (e.key !== LOCALE_STORAGE_KEY) return
  if (e.newValue === 'zh-CN' || e.newValue === 'en') void setLocale(e.newValue)
}

function onMessage(e: MessageEvent) {
  if (window.parent === window || e.source !== window.parent) return
  const origin = window.location.ancestorOrigins?.[0]
  if (origin && e.origin !== origin) return
  const theme = parseEmbedThemeMessage(e.data)
  if (theme) {
    setThemeOverride(theme)
    return
  }
  const pick = parseEmbedPickMessage(e.data)
  if (pick) conversationChat.value?.addPick(pick)
}

onMounted(() => {
  window.addEventListener('message', onMessage)
  window.addEventListener('storage', onStorage)
  void connect()
})
onUnmounted(() => {
  window.removeEventListener('message', onMessage)
  window.removeEventListener('storage', onStorage)
  disposed = true
  embedImagePreview.dispose()
  embedDemoPreview.dispose()
  setThemeOverride(null)
})
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-base text-txt" data-testid="embed-chat-root">
    <ConversationPane
      v-if="phase === 'ready' && conversation"
      ref="conversationChat"
      :session-id="sessionId"
      :embedded="conversation"
      @ready="ready"
    />
    <div
      v-else-if="phase === 'connecting'"
      class="flex flex-1 flex-col items-center justify-center gap-3 text-center"
      role="status"
      aria-busy="true"
      data-testid="embed-chat-connecting"
    >
      <Icon name="spinner" :size="24" class="text-accent" aria-hidden="true" />
      <p class="text-sm text-txt3">{{ t('pages.embedChat.connecting') }}</p>
    </div>
    <div
      v-else-if="phase === 'network'"
      class="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center"
      role="alert"
      data-testid="embed-chat-network"
    >
      <Icon name="alert" :size="24" class="text-warn" />
      <p class="max-w-[36ch] text-sm text-txt2">{{ connectionError || t('pages.embedChat.networkError') }}</p>
    </div>
    <div
      v-else
      class="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center"
      role="status"
      data-testid="embed-chat-expired"
    >
      <Icon name="alert" :size="24" class="text-warn" />
      <h1 class="text-base font-semibold">{{ t('pages.embedChat.expiredTitle') }}</h1>
      <p class="max-w-[36ch] text-sm text-txt3">{{ t('pages.embedChat.expiredHint') }}</p>
    </div>
  </div>
</template>
