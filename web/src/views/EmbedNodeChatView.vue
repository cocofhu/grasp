<script setup lang="ts">
import { codedErrorMessage } from '@/lib/api/apiErrors'
import { computed, onMounted, onUnmounted, provide, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import AppSwitch from '@/components/ui/AppSwitch.vue'
import PageControlStatus from '@/components/run/PageControlStatus.vue'
import PublicGateApprovalView from '@/views/PublicGateApprovalView.vue'
import SoloSessionPane from '@/components/solo/SoloSessionPane.vue'
import { soloEmbedClient } from '@/lib/solo/soloEmbedClient'
import SharedAppPreviewChat from '@/components/run/SharedAppPreviewChat.vue'
import type { VisitModelTransport } from '@/components/run/VisitModelSelect.vue'
import { referenceQuery, type ReferenceSearchParams } from '@/lib/api/clients/soloClient'
import type { ReferenceSearchResult } from '@/lib/api/apiTypes'
import type { ScopedReferenceSearch } from '@/lib/solo/useReferenceSearch'
import type { VisitModelChoice } from '@/lib/api/clients/runsClient'
import type { ScopedSessionModelCatalog } from '@/lib/solo/useSessionModelCatalog'
import {
  EMBED_PAGE_PICK_KEY,
  EMBED_PICK_REQUEST_MESSAGE,
  EMBED_LANG_MESSAGE,
  EMBED_READY_MESSAGE,
  EMBED_SESSION_MESSAGE,
  clearEmbedSession,
  loadEmbedSession,
  parseEmbedCmdResult,
  parseEmbedControlMessage,
  parseEmbedPickMessage,
  parseEmbedThemeFromHash,
  parseEmbedLocaleFromHash,
  previewSessionRequest,
  parseEmbedThemeMessage,
  parseEmbedTicketFromHash,
  redeemEmbedTicket,
  saveEmbedSession,
  type EmbedSession,
} from '@/lib/inbox/embedChat'
import type { AppPreviewPickPayload } from '@/lib/shared/previewPickUrl'
import { setThemeOverride } from '@/lib/shared/theme'
import { applyPublicLocale, LOCALE_STORAGE_KEY, locale, setLocale, type AppLocale } from '@/lib/shared/locale'
import { createEmbedImagePreview, EMBED_IMAGE_PREVIEW_KEY } from '@/lib/inbox/embedImagePreview'
import { createEmbedDemoPreview, EMBED_DEMO_PREVIEW_KEY } from '@/lib/inbox/embedDemoPreview'
import { createEmbedLiveContext } from '@/lib/inbox/embedLiveContext'
import { usePageControl } from '@/lib/inbox/embedPageControl'
import {
  EMBED_LIVE_ACK_MESSAGE,
  EMBED_LIVE_CAPS_MESSAGE,
  EMBED_LIVE_CMD_MESSAGE,
  EMBED_LIVE_SESSIONS_MESSAGE,
  isLiveOpen,
  parseEmbedLiveMessage,
  type LiveCmd,
  type LiveEvent,
  type LiveSession,
  type LiveStore,
  type LiveView,
} from '@/lib/inbox/liveVariants'

type ChatRef = {
  addPick?: (payload: AppPreviewPickPayload) => void
  sendEventsFrame?: (frame: Record<string, unknown>) => boolean
  sendLive?: (ev: LiveEvent) => Promise<LiveSession | null>
  loadLiveSessions?: () => Promise<{ enabled: boolean; sessions: LiveSession[] }>
  discardAllLive?: () => Promise<number>
  setLiveView?: (sid: string, view: LiveView) => void
  liveStore?: LiveStore
}

const { t } = useI18n()
const props = defineProps<{ shared?: boolean }>()
const route = useRoute()
const runId = String(route.params.runId || '')
const nodeId = String(route.params.nodeId || '')

const phase = ref<'connecting' | 'ready' | 'expired' | 'network'>('connecting')
const connectionError = ref('')
const token = ref('')
const solo = ref<ReturnType<typeof soloEmbedClient>>()
const workflowModel = ref<VisitModelTransport>()
const workflowReferences = ref<ScopedReferenceSearch>()
let activeSession: EmbedSession | undefined

async function activateSession(session: EmbedSession, openingLocale: AppLocale | null) {
  if (props.shared) {
    // connect already applied an explicit language, including for error pages.
    if (!openingLocale) await applyPublicLocale(session.locale)
    session = { ...session, locale: locale.value }
  }
  activeSession = session
  saveEmbedSession(runId, nodeId, session)
  useSession(session)
}

function useSession(session: { token: string; kind?: string }) {
  solo.value = session.kind === 'solo' ? soloEmbedClient(runId, session.token, () => onStatus('invalid')) : undefined
  token.value = session.token
  // Old stored sessions may have no kind. The scoped endpoint still checks the ticket.
  if (!props.shared && (session.kind === 'session' || !session.kind)) {
    const request = previewSessionRequest(`/embed-api/runs/${encodeURIComponent(runId)}/nodes/${encodeURIComponent(nodeId)}`, session.token)
    const modelCatalog = () => request<ScopedSessionModelCatalog>('/model-catalog')
    const transport: VisitModelTransport = {
      modelCatalog,
      getVisitModel: (_run, _node, iteration = 1) => request<VisitModelChoice>(`/model?iteration=${iteration}`),
      setVisitModel: (_run, _node, body) => request<VisitModelChoice>('/model', { method: 'POST', body: JSON.stringify(body) }),
    }
    const scopedSearch = <T,>(_id: string, params: ReferenceSearchParams, signal?: AbortSignal) =>
      request<ReferenceSearchResult<T>>(`/references/search?${referenceQuery(params)}`, { signal })
    if (session.kind) {
      workflowModel.value = transport
      workflowReferences.value = scopedSearch
    } else void modelCatalog().then(catalog => {
      if (token.value !== session.token) return
      workflowModel.value = { ...transport, modelCatalog: async () => catalog }
      workflowReferences.value = scopedSearch
    }).catch(() => undefined)
  }
  phase.value = 'ready'
}
const soloChat = ref<InstanceType<typeof SoloSessionPane> | null>(null)
const sharedChat = ref<InstanceType<typeof SharedAppPreviewChat> | null>(null)
const chatRef = ref<ChatRef | null>(null)
let announced = false

const pageControl = usePageControl({
  runId,
  nodeId,
  post: (msg) => {
    if (window.parent !== window) window.parent.postMessage(msg, parentOrigin())
  },
  send: (frame) => chatRef.value?.sendEventsFrame?.(frame) ?? false,
})
const { supported: pageControlSupported, enabled: pageControlOn, state: pageControlState, active: pageControlActive } = pageControl

const liveOpenCount = computed(() => {
  const store = chatRef.value?.liveStore
  if (!store?.enabled) return 0
  return Object.values(store.sessions).filter((s) => isLiveOpen(s.state) && (s.mode !== 'steer' || s.state === 'failed')).length
})
const hasFailedSteer = computed(() => Object.values(chatRef.value?.liveStore?.sessions || {}).some((s) => s.mode === 'steer' && s.state === 'failed'))
const liveDiscarding = ref(false)
const liveNotice = ref('')

function postToPage(msg: Record<string, unknown>) {
  if (window.parent !== window) window.parent.postMessage(msg, parentOrigin())
}

if (window.parent !== window) {
  provide(EMBED_PAGE_PICK_KEY, () => {
    if (phase.value === 'ready') postToPage({ type: EMBED_PICK_REQUEST_MESSAGE })
  })
}

const embedImagePreview = createEmbedImagePreview({
  runId,
  nodeId,
  post: (msg) => postToPage(msg),
})
provide(EMBED_IMAGE_PREVIEW_KEY, embedImagePreview)

const embedDemoPreview = createEmbedDemoPreview({
  runId,
  nodeId,
  post: (msg) => postToPage(msg),
})
provide(EMBED_DEMO_PREVIEW_KEY, embedDemoPreview)

const pageContext = createEmbedLiveContext(postToPage)

/** Tell the page whether Live is on and what sessions exist (connect / reconnect). */
async function syncLive() {
  const load = chatRef.value?.loadLiveSessions
  if (!load) return
  try {
    const { enabled, sessions } = await load()
    postToPage({ type: EMBED_LIVE_CAPS_MESSAGE, enabled })
    postToPage({ type: EMBED_LIVE_SESSIONS_MESSAGE, replace: true, sessions })
  } catch {
    // Live stays off on the page until the next reconnect.
  }
}

async function forwardLive(reqId: string, ev: LiveEvent) {
  const send = chatRef.value?.sendLive
  if (!send) {
    postToPage({ type: EMBED_LIVE_ACK_MESSAGE, reqId, sid: ev.sid, ok: false, error: 'not ready' })
    return
  }
  try {
    const session = await send(ev)
    postToPage({ type: EMBED_LIVE_ACK_MESSAGE, reqId, sid: ev.sid, ok: true, session })
  } catch (e) {
    const error = e instanceof Error ? e.message : String(e)
    postToPage({ type: EMBED_LIVE_ACK_MESSAGE, reqId, sid: ev.sid, ok: false, error })
  }
}

function onLiveSession(session: LiveSession) {
  postToPage({ type: EMBED_LIVE_SESSIONS_MESSAGE, sessions: [session] })
}

function onLiveCmd(sid: string, cmd: LiveCmd, variant?: number) {
  postToPage({ type: EMBED_LIVE_CMD_MESSAGE, sid, cmd, variant })
}

async function discardAllLive() {
  const run = chatRef.value?.discardAllLive
  if (!run || liveDiscarding.value) return
  liveDiscarding.value = true
  liveNotice.value = ''
  try {
    const n = await run()
    liveNotice.value = t('pages.embedChat.live.discardAllDone', { n })
  } catch (e) {
    liveNotice.value = e instanceof Error ? e.message : String(e)
  } finally {
    liveDiscarding.value = false
  }
}

function onEventsReady() {
  pageControl.onEventsReady()
  void syncLive()
}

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
  if (lang) await (props.shared ? applyPublicLocale(lang) : setLocale(lang))
  const ticket = parseEmbedTicketFromHash(hash)
  if (ticket) {
    if (props.shared) clearEmbedSession(runId, nodeId, true)
    try {
      const s = await redeemEmbedTicket(ticket, runId, nodeId)
      if (s && (s.kind === 'app-preview') === !!props.shared) {
        await activateSession(s, lang)
        return
      }
    } catch (err) {
      if (!loadEmbedSession(runId, nodeId, Date.now(), props.shared)) {
        connectionError.value = codedErrorMessage(err)
        phase.value = 'network'
        return
      }
    }
  }
  const stored = loadEmbedSession(runId, nodeId, Date.now(), props.shared)
  if (stored) {
    await activateSession(stored, lang)
    return
  }
  markExpired()
}

function markExpired() {
  activeSession = undefined
  phase.value = 'expired'
  // The page greys out Pick and Chat until it is reopened with a new ticket.
  if (window.parent !== window) window.parent.postMessage({ type: EMBED_SESSION_MESSAGE, ok: false }, parentOrigin())
}

function onStatus(status: string) {
  // The page queues picks until the chat can take them.
  if (status === 'active' && !announced && window.parent !== window) {
    announced = true
    window.parent.postMessage({ type: EMBED_READY_MESSAGE }, parentOrigin())
    postLang()
    if (!solo.value && !props.shared) {
      pageControl.awaitHello()
      void syncLive()
    }
  }
  if (status === 'invalid' || status === 'expired' || status === 'revoked') {
    pageControl.reset()
    clearEmbedSession(runId, nodeId, props.shared)
    token.value = ''
    markExpired()
  }
}

function parentOrigin(): string {
  return window.location.ancestorOrigins?.[0] || '*'
}

function postLang() {
  postToPage({ type: EMBED_LANG_MESSAGE, lang: locale.value })
}

watch(locale, () => {
  if (props.shared && activeSession) {
    activeSession = { ...activeSession, locale: locale.value }
    saveEmbedSession(runId, nodeId, activeSession)
  }
  if (announced) postLang()
})

// Owner previews follow the main tab. Anonymous shares keep their own language
// in the embed session instead of changing or following the account preference.
function onStorage(e: StorageEvent) {
  if (props.shared || e.key !== LOCALE_STORAGE_KEY) return
  if (e.newValue === 'zh-CN' || e.newValue === 'en') void setLocale(e.newValue)
}

function onMessage(e: MessageEvent) {
  if (window.parent === window || e.source !== window.parent) return
  const origin = window.location.ancestorOrigins?.[0]
  if (origin && e.origin !== origin) return
  if (pageContext.onResult(e.data)) return
  const theme = parseEmbedThemeMessage(e.data)
  if (theme) {
    setThemeOverride(theme)
    return
  }
  const control = parseEmbedControlMessage(e.data)
  if (control) {
    pageControl.onPageControl(control)
    return
  }
  const result = parseEmbedCmdResult(e.data)
  if (result) {
    pageControl.onPageResult(result)
    return
  }
  const liveMsg = parseEmbedLiveMessage(e.data)
  if (liveMsg) {
    if (liveMsg.kind === 'state') chatRef.value?.setLiveView?.(liveMsg.sid, liveMsg.view)
    else void forwardLive(liveMsg.reqId, liveMsg.event)
    return
  }
  const pick = parseEmbedPickMessage(e.data)
  if (pick) {
    if (props.shared) sharedChat.value?.addPick(pick)
    else if (solo.value) soloChat.value?.addPick(pick)
    else chatRef.value?.addPick?.(pick)
  }
}

onMounted(() => {
  window.addEventListener('message', onMessage)
  window.addEventListener('storage', onStorage)
  void connect()
})
onUnmounted(() => {
  window.removeEventListener('message', onMessage)
  window.removeEventListener('storage', onStorage)
  pageContext.dispose()
  pageControl.dispose()
  embedImagePreview.dispose()
  embedDemoPreview.dispose()
  setThemeOverride(null)
})
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-base text-txt" data-testid="embed-chat-root">
    <div
      v-if="phase === 'ready' && token && (liveOpenCount > 0 || liveNotice)"
      class="flex shrink-0 items-center gap-2 border-b border-line px-3 py-1.5 text-[11px] text-txt2"
      role="status"
      data-testid="live-open-bar"
    >
      <span class="min-w-0 flex-1 truncate">{{ liveOpenCount > 0 ? t('pages.embedChat.live.openSessions', { n: liveOpenCount }) : liveNotice }}</span>
      <span v-if="hasFailedSteer" class="text-txt3" data-testid="live-steer-partial">{{ t('pages.embedChat.live.steerPartial') }}</span>
      <button
        v-if="liveOpenCount > 0"
        type="button"
        class="shrink-0 rounded border border-line px-2 py-0.5 text-txt2 hover:text-err disabled:opacity-40"
        :disabled="liveDiscarding"
        data-testid="live-discard-all"
        @click="discardAllLive"
      >
        {{ t(hasFailedSteer ? 'pages.embedChat.live.cleanupAll' : 'pages.embedChat.live.discardAll') }}
      </button>
    </div>
    <SharedAppPreviewChat
      v-if="phase === 'ready' && token && shared"
      ref="sharedChat"
      :token="token"
      @status="onStatus"
    />
    <SoloSessionPane
      v-else-if="phase === 'ready' && token && solo"
      ref="soloChat"
      :session-id="runId"
      :embedded="solo"
      @ready="onStatus('active')"
    />
    <PublicGateApprovalView
      v-else-if="phase === 'ready' && token"
      ref="chatRef"
      class="min-h-0 flex-1"
      :embed-token="token"
      :model-transport="workflowModel"
      :reference-search="workflowReferences"
      :request-page-context="pageContext.request"
      :page-control-enabled="pageControlOn"
      @status="onStatus"
      @events-ready="onEventsReady"
      @events-closed="pageControl.onEventsClosed"
      @page-frame="pageControl.onServerFrame"
      @live-session="onLiveSession"
      @live-cmd="onLiveCmd"
    >
      <template v-if="pageControlSupported !== null" #page-control>
        <div class="px-3 py-2" data-page-agent-not-interactive data-testid="page-control-bar">
          <template v-if="pageControlSupported">
            <label class="flex items-center justify-between gap-3 text-xs font-medium text-txt2">
              <span>{{ t('pages.embedChat.pageControl.toggle') }}</span>
              <AppSwitch
                :model-value="pageControlOn"
                :aria-label="t('pages.embedChat.pageControl.toggle')"
                aria-describedby="embed-page-control-help"
                data-testid="page-control-toggle"
                @update:model-value="pageControl.setEnabled"
              />
            </label>
            <p v-if="!pageControlOn" id="embed-page-control-help" class="m-0 mt-1 text-[11px] leading-snug text-txt3">
              {{ t('pages.embedChat.pageControl.privacy') }}
            </p>
            <PageControlStatus v-else id="embed-page-control-help" class="mt-1" :state="pageControlState" :active="pageControlActive" />
          </template>
          <p v-else class="m-0 text-[11px] leading-snug text-txt3" data-testid="page-control-unsupported">
            {{ t('pages.embedChat.pageControl.unsupported') }}
          </p>
        </div>
      </template>
    </PublicGateApprovalView>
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
