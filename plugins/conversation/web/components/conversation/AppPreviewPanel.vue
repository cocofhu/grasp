<script setup lang="ts">
import { computed, ref, watch, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/conversation/web/contracts/client'
import SandboxPausedPlaceholder from '@plugins/sandbox/web/contracts/SandboxPausedPlaceholder.vue'
import type { UnavailableSandbox } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import type { PreviewPort } from '@/plugins/api/transport/apiTypes'
import type { AppPreviewPickPayload } from '../../contracts/previewPickUrl'
import { getFeatures } from '@/plugins/api/features'
import DirectPreviewLauncher from './DirectPreviewLauncher.vue'
import ExternalUrlPreviewFrame from './ExternalUrlPreviewFrame.vue'
import RefreshStrip from '@/components/ui/RefreshStrip.vue'
import HardLoadLayer from '@/components/ui/HardLoadLayer.vue'
import { isAbortError } from '@/plugins/api/shared/loadingRequest'

const props = withDefaults(
  defineProps<{
    sessionId: string
    shared?: boolean
    compact?: boolean
    fill?: boolean
    /** Standalone conversations provide their own sandbox and active preview (null when none). */
    registeredPreview?: PreviewPort | null
    residentSandboxId?: number | null
    sandboxUnavailable?: UnavailableSandbox
    sandboxPaused?: boolean
    sandboxWaking?: boolean
  }>(),
  { compact: false, fill: false },
)

const emit = defineEmits<{
  (e: 'resume'): void
  (e: 'pick', payload: AppPreviewPickPayload): void
  (e: 'staged-pick', payload: AppPreviewPickPayload | null): void
}>()

const { t } = useI18n()
const NovncPreviewPanel = getFeatures().desktop?.panel
// The project desktop belongs to all members. A shared chat must render
// the registered application without navigating or taking over that desktop.
const fetchedShared = ref(false)
const useDesktop = computed(() => !!NovncPreviewPanel && !props.shared && !fetchedShared.value)
const preview = ref<PreviewPort | null>(null)
const loading = ref(false)
const loadError = ref<string | null>(null)
let loadGen = 0
let loadAbort: AbortController | null = null

/** The active preview is an external URL shown over the desktop. */
const urlTabActive = computed(() => preview.value?.kind === 'url')
/** Port the desktop shows; null for an external URL. */
const activePort = computed(() => (preview.value && !urlTabActive.value ? preview.value.port : null))
const activeDirectUrl = computed(() =>
  activePort.value && preview.value?.mode === 'direct' ? (preview.value.directUrl || '').trim() : '',
)
/** The session's sandbox: its desktop is the one VNC screen for the active preview. */
const sandboxId = ref<number | null>(null)
/** creating/pulling keep the empty poll; absent and ready stop it. */
const sandboxPhase = ref<'creating' | 'pulling' | 'ready' | 'absent' | null>(null)
/** Something to show: the Agent's desktop, or the active preview. */
const hasScreen = computed(() => (useDesktop.value && sandboxId.value != null) || preview.value != null)
const previewLabel = computed(() => {
  const p = preview.value
  if (!p) return ''
  const label = (p.label || '').trim()
  if (label) return label
  if (urlTabActive.value) {
    const url = (p.url || '').trim()
    try {
      const parsed = new URL(url)
      return parsed.host + parsed.pathname
    } catch {
      return url
    }
  }
  return String(p.port)
})

function sandboxNumericId(id: unknown): number | null {
  const n = typeof id === 'number' ? id : Number(id)
  return Number.isFinite(n) && n > 0 ? n : null
}

function applySandboxView(sbx: { id?: unknown; status?: unknown } | null) {
  if (!sbx) {
    sandboxId.value = null
    sandboxPhase.value = 'absent'
    return
  }
  const status = String(sbx.status || '').toLowerCase()
  const id = sandboxNumericId(sbx.id)
  if (status === 'creating' || status === 'pulling') {
    sandboxPhase.value = status
    sandboxId.value = id
    return
  }
  sandboxId.value = id
  sandboxPhase.value = id ? 'ready' : 'absent'
}

async function loadSandbox(gen: number) {
  if (
    sandboxId.value != null &&
    sandboxPhase.value !== 'creating' &&
    sandboxPhase.value !== 'pulling'
  ) {
    return
  }
  const sessionId = props.sessionId
  const session = await api.getConversation(sessionId)
  if (gen !== loadGen || props.sessionId !== sessionId) return
  fetchedShared.value = !!session.shared
  applySandboxView(session.shared ? null : session.sandbox ?? null)
}

async function loadPreview(opts?: { silent?: boolean }) {
  loadAbort?.abort()
  const gen = ++loadGen
  loadAbort = new AbortController()
  const silent = !!opts?.silent
  // Visible loading only on first load / manual retry — empty poll must stay silent.
  if (!silent) {
    loading.value = true
    loadError.value = null
  }
  try {
    const [r] = await Promise.all([
      api.sessionPreview(props.sessionId, { signal: loadAbort.signal }),
      useDesktop.value && loadSandbox(gen),
    ])
    if (gen !== loadGen) return
    preview.value = r.preview ?? null
    if (silent) loadError.value = null
  } catch (e: any) {
    if (gen !== loadGen || isAbortError(e) || loadAbort.signal.aborted) return
    // Silent empty polls must not surface errors or flash loading layers.
    if (silent) return
    loadError.value = t('pages.appPreview.loadFailed')
  } finally {
    if (gen === loadGen && !silent) loading.value = false
  }
}

function retryLoadPreview() {
  return loadPreview()
}

const EMPTY_POLL_MS = 2500
let emptyPoll: ReturnType<typeof setInterval> | null = null

function stopEmptyPoll() {
  if (!emptyPoll) return
  clearInterval(emptyPoll)
  emptyPoll = null
}

watch(
  () => [props.sessionId, props.shared] as const,
  () => {
    fetchedShared.value = false
    if (props.registeredPreview !== undefined) return
    stopEmptyPoll()
    preview.value = null
    sandboxId.value = null
    sandboxPhase.value = null
    void loadPreview()
  },
  { immediate: true },
)

watch(
  () => [props.registeredPreview, props.residentSandboxId, useDesktop.value] as const,
  ([registered, id]) => {
    if (registered === undefined) return
    applySandboxView(useDesktop.value && id ? { id } : null)
    preview.value = registered
  },
  { immediate: true },
)

watch(
  () => ({
    provisioning: sandboxPhase.value === 'creating' || sandboxPhase.value === 'pulling',
    loading: loading.value,
    err: loadError.value,
  }),
  ({ provisioning, loading: busy, err }) => {
    if (provisioning && !busy && !err) {
      if (!emptyPoll) emptyPoll = setInterval(() => loadPreview({ silent: true }), EMPTY_POLL_MS)
      return
    }
    stopEmptyPoll()
  },
)

onUnmounted(() => {
  stopEmptyPoll()
  loadAbort?.abort()
  loadAbort = null
  loadGen++
})

const issueDirectTicket = computed(() => {
  const id = props.sessionId
  const issue = api.conversationEmbedTicket
  return id && issue ? () => issue(id) : undefined
})
</script>

<template>
  <div
    data-testid="app-preview"
    class="relative flex min-h-0 flex-col"
    :class="fill ? 'h-full flex-1' : ''"
    :aria-busy="loading ? 'true' : 'false'"
  >
    <RefreshStrip v-if="loading && hasScreen" />
    <HardLoadLayer
      v-else-if="loading && !hasScreen && !loadError"
      :overlay="false"
      :stuck-after-ms="10_000"
      :stage="t('pages.appPreview.loading')"
      @retry="retryLoadPreview"
    />
    <div
      v-if="loadError"
      class="rounded-md border border-err/30 bg-err/10 p-4 text-xs text-err"
      role="alert"
      data-testid="app-preview-load-error"
    >
      <p>{{ loadError }}</p>
      <button
        type="button"
        class="rounded-lg mt-2 inline-flex min-h-11 items-center border border-line px-3 text-[12px] text-txt"
        @click="retryLoadPreview"
      >
        {{ t('common.chatImage.retry') }}
      </button>
    </div>
    <div
      v-else-if="!loading && !hasScreen"
      class="rounded-md border border-line bg-elevated p-4 text-xs text-txt3"
      data-testid="app-preview-empty"
    >
      {{ t(useDesktop ? 'pages.appPreview.noPorts' : 'pages.appPreview.noRegistration') }}
    </div>
    <template v-if="hasScreen">
      <div
        class="flex min-h-0 flex-col overflow-hidden rounded-md border border-line bg-surface"
        :class="fill ? 'flex-1' : compact ? 'h-[280px]' : 'h-[420px]'"
      >
        <ExternalUrlPreviewFrame
          v-if="preview && urlTabActive"
          :url="(preview.url || '').trim()"
          :title="previewLabel"
        />
        <SandboxPausedPlaceholder
          v-if="activePort && sandboxPaused"
          :waking="sandboxWaking"
          @resume="emit('resume')"
        />
        <div
          v-else-if="activePort && sandboxUnavailable"
          class="m-auto p-4 text-center text-xs text-txt3"
          role="status"
          data-testid="app-preview-unavailable"
        >
          {{ sandboxUnavailable.kind === 'waking'
            ? t('pages.conversation.sandboxInfo.state.waking')
            : t(`pages.conversation.sandboxInfo.unavailable.${sandboxUnavailable.kind}`) }}
        </div>
        <NovncPreviewPanel
          v-else-if="useDesktop && NovncPreviewPanel && sandboxId != null"
          v-show="!urlTabActive"
          :sandbox-id="sandboxId"
          :target-port="activePort ?? undefined"
          fill
          :compact="compact"
          @pick="emit('pick', $event)"
          @staged-pick="emit('staged-pick', $event)"
        >
          <template v-if="activePort" #toolbar-extra>
            <DirectPreviewLauncher
              v-if="activeDirectUrl"
              :key="activeDirectUrl"
              compact
              :direct-url="activeDirectUrl"
              :issue-ticket="issueDirectTicket"
            />
          </template>
        </NovncPreviewPanel>
        <template v-else-if="!useDesktop && activePort && preview">
          <DirectPreviewLauncher
            v-if="activeDirectUrl"
            :key="activeDirectUrl"
            :direct-url="activeDirectUrl"
            :issue-ticket="issueDirectTicket"
          />
          <iframe
            v-else
            :src="preview.proxyUrl"
            :title="previewLabel"
            referrerpolicy="no-referrer"
            sandbox="allow-scripts allow-forms allow-popups allow-modals allow-downloads"
            class="h-full w-full flex-1 border-0 bg-base"
            data-testid="app-preview-proxy"
          />
        </template>
        <div
          v-else-if="!urlTabActive"
          class="flex h-full items-center justify-center p-4 text-center text-xs text-txt3"
          data-testid="app-preview-no-sandbox"
        >
          {{ t('pages.appPreview.sandboxRecycled') }}
        </div>
      </div>
    </template>
  </div>
</template>
