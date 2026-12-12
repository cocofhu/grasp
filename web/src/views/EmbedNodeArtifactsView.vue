<script setup lang="ts">
import { codedErrorMessage } from '@/lib/api/apiErrors'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ReactArtifactStage from '@/components/run/ReactArtifactStage.vue'
import {
  clearEmbedSession,
  loadEmbedSession,
  parseEmbedThemeFromHash,
  parseEmbedThemeMessage,
  parseEmbedTicketFromHash,
  redeemEmbedTicket,
  saveEmbedSession,
} from '@/lib/inbox/embedChat'
import { isAbortError } from '@/lib/run/liveLogRehydrate'
import { isFeedbackArtifactName } from '@/lib/run/reactArtifactPreview'
import { setThemeOverride } from '@/lib/shared/theme'
import { soloEmbedClient } from '@/lib/solo/soloEmbedClient'
import type { Artifact } from '@/lib/shared/types'

const POLL_MS = 4000

const { t } = useI18n()
const route = useRoute()
const runId = String(route.params.runId || '')
const nodeId = String(route.params.nodeId || '')

const phase = ref<'connecting' | 'ready' | 'expired' | 'network'>('connecting')
const connectionError = ref('')
const token = ref('')
const artifacts = ref<Artifact[]>([])
const loadErr = ref('')

let pollTimer: ReturnType<typeof setInterval> | null = null
let previewAbort: AbortController | null = null

/** Preview Artifacts window: workflow products only — drop feedback.* / feedback_index.json. */
const stageArtifacts = computed(() => artifacts.value.filter((a) => !isFeedbackArtifactName(a.name)))
const previewPin = computed(() => stageArtifacts.value[0]?.name || '')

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
  const ticket = parseEmbedTicketFromHash(hash)
  if (ticket) {
    try {
      const s = await redeemEmbedTicket(ticket, runId, nodeId)
      if (s) {
        saveEmbedSession(runId, nodeId, s)
        token.value = s.token
        phase.value = 'ready'
        await refresh({ silent: false })
        startPoll()
        return
      }
    } catch (err) {
      if (!loadEmbedSession(runId, nodeId)) {
        connectionError.value = codedErrorMessage(err)
        phase.value = 'network'
        return
      }
    }
  }
  const stored = loadEmbedSession(runId, nodeId)
  if (stored) {
    token.value = stored.token
    phase.value = 'ready'
    await refresh({ silent: false })
    startPoll()
    return
  }
  phase.value = 'expired'
}

function stopPoll() {
  if (pollTimer != null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

function startPoll() {
  stopPoll()
  if (phase.value !== 'ready') return
  pollTimer = setInterval(() => void refresh({ silent: true }), POLL_MS)
}

function abortLoads() {
  previewAbort?.abort()
  previewAbort = null
}

function expire() {
  clearEmbedSession(runId, nodeId)
  token.value = ''
  phase.value = 'expired'
  stopPoll()
}

async function refresh(opts: { silent: boolean }) {
  if (!token.value) return
  previewAbort?.abort()
  previewAbort = new AbortController()
  const previewSignal = previewAbort.signal
  try {
    const res = await soloEmbedClient(runId, token.value, expire).listArtifacts(previewSignal)
    if (previewSignal.aborted) return
    artifacts.value = res.artifacts || []
    loadErr.value = ''
  } catch (e) {
    if (!isAbortError(e) && !previewSignal.aborted && !opts.silent) loadErr.value = t('pages.embedArtifacts.loadError')
  }
}

function onMessage(e: MessageEvent) {
  if (window.parent === window || e.source !== window.parent) return
  const origin = window.location.ancestorOrigins?.[0]
  if (origin && e.origin !== origin) return
  const theme = parseEmbedThemeMessage(e.data)
  if (theme) setThemeOverride(theme)
}

onMounted(() => {
  window.addEventListener('message', onMessage)
  void connect()
})
onUnmounted(() => {
  window.removeEventListener('message', onMessage)
  stopPoll()
  abortLoads()
  setThemeOverride(null)
})
</script>

<template>
  <div class="flex h-screen flex-col overflow-hidden bg-base text-txt" data-testid="embed-artifacts-root">
    <ReactArtifactStage
      v-if="phase === 'ready' && token"
      class="min-h-0 flex-1"
      :artifacts="stageArtifacts"
      :preview-artifact="previewPin"
      :node-id="nodeId"
      remote-kind="off"
      hide-app-preview
      inline-content
      :annotatable="false"
    />
    <div
      v-else-if="phase === 'connecting'"
      class="flex flex-1 flex-col items-center justify-center gap-3 text-center"
      role="status"
      aria-busy="true"
      data-testid="embed-artifacts-connecting"
    >
      <Icon name="spinner" :size="24" class="text-accent" aria-hidden="true" />
      <p class="text-sm text-txt3">{{ t('pages.embedArtifacts.connecting') }}</p>
    </div>
    <div
      v-else-if="phase === 'network'"
      class="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center"
      role="alert"
      data-testid="embed-artifacts-network"
    >
      <p class="max-w-[36ch] text-sm text-txt2">{{ connectionError || t('pages.embedArtifacts.networkError') }}</p>
    </div>
    <div
      v-else
      class="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center"
      role="status"
      data-testid="embed-artifacts-expired"
    >
      <h1 class="text-base font-semibold">{{ t('pages.embedArtifacts.expiredTitle') }}</h1>
      <p class="max-w-[36ch] text-sm text-txt3">{{ t('pages.embedArtifacts.expiredHint') }}</p>
    </div>
    <p
      v-if="phase === 'ready' && loadErr"
      class="shrink-0 border-t border-line px-3 py-2 text-center text-[11px] text-txt3"
      data-testid="embed-artifacts-load-error"
    >
      {{ loadErr }}
    </p>
  </div>
</template>
