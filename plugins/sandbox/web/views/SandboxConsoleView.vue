<script setup lang="ts">
import { ref, onMounted, watch, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import SlidingTabs from '@/components/ui/SlidingTabs.vue'
import RefreshStrip from '@/components/ui/RefreshStrip.vue'
import HardLoadLayer from '@/components/ui/HardLoadLayer.vue'
import { useSandboxLog } from '../lib/sandbox/useSandboxLog'
import { useTerminalPage } from '../lib/sandbox/useTerminalPage'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { api } from '@plugins/sandbox/web/contracts/client'
import type { SandboxView } from '@/plugins/api/transport/apiTypes'
import { useBreakpoint } from '@/plugins/api/composables/useBreakpoint'
import { useDesktopImage } from '../contracts/useDesktopImage'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const { isMobile } = useBreakpoint()
// Once opened, keep xterm's host and the IDE iframe attached across resizes.
const desktopMounted = computed<boolean>(mounted => mounted || !isMobile.value)
const showSandboxPeek = ref(false)
const metaLoading = ref(true)
const id = Number(route.params.id)

const CONSOLE_TABS = ['terminal', 'ide', 'novnc', 'computer', 'log'] as const
type ConsoleTab = (typeof CONSOLE_TABS)[number]

function initialConsoleTab(): ConsoleTab {
  const q = route.query.tab
  if (!NovncPreviewPanel && (q === 'novnc' || q === 'computer')) return 'terminal'
  if (typeof q !== 'string') return 'terminal'
  if ((CONSOLE_TABS as readonly string[]).includes(q)) {
    return q as ConsoleTab
  }
  return 'terminal'
}

const sandbox = ref<SandboxView | null>(null)
// Lazily mount heavy panes on first open, then keep alive (v-show) so
// sessions survive tab switches — same pattern as the terminal pane.
const novncMounted = ref(false)
const computerMounted = ref(false)
const ideMounted = ref(false)
/** First iframe `load` — keep-alive tab switches must not replay loading. */
const ideLoaded = ref(false)
/** Bumped on stuck-retry so the iframe remounts without tearing down keep-alive on tab switch. */
const ideFrameKey = ref(0)
/** Boot-class HardLoadLayer threshold (not the short REST 10s). */
const IFRAME_BOOT_STUCK_MS = 60_000
function leaveComputerTab() {
  if (tab.value === 'computer') tab.value = 'novnc'
}
/** Desktop image: a 电脑 tab replaces the browser tab and shows the whole desktop. */
const { desktopImage, panel: NovncPreviewPanel } = useDesktopImage(() => id, {
  enabled: () => desktopMounted.value,
  refreshKey: () => sandbox.value?.status === 'running' && !!sandbox.value?.connected,
  onBrowser: leaveComputerTab,
  onUnavailable: leaveComputerTab,
})
const tab = ref<ConsoleTab>(initialConsoleTab())
watch(desktopImage, (desktop) => {
  if (!desktop) return
  novncMounted.value = false
  if (tab.value === 'novnc') tab.value = 'computer'
})

const tabItems = computed(() => [
  { k: 'terminal', l: t('pages.sandboxConsole.tabs.terminal'), i: 'terminal' },
  { k: 'ide', l: t('pages.sandboxConsole.tabs.ide'), i: 'stage-ide' },
  // A ?tab=computer link opens 电脑 before the probe answers; onBrowser switches it back.
  ...(NovncPreviewPanel ? [desktopImage.value || tab.value === 'computer'
    ? { k: 'computer', l: t('pages.sandboxConsole.tabs.computer'), i: 'monitor' }
    : { k: 'novnc', l: t('pages.sandboxConsole.tabs.novnc'), i: 'globe' }] : []),
  { k: 'log', l: t('pages.sandboxConsole.tabs.log'), i: 'stage-log' },
])

const sandboxTitle = computed(() => sandbox.value?.name || t('pages.sandboxConsole.fallbackName', { id }))
// Raw container logs (docker logs): live while running, else archived snapshot.
const { log, logLoading, logError, fetchLog } = useSandboxLog(() => id)

const termHost = ref<HTMLElement | null>(null)
const termStatus = ref<'connecting' | 'open' | 'closed'>('connecting')

const termStatusLabel = computed(() => {
  if (termStatus.value === 'open') return t('pages.sandboxConsole.terminalStatus.open')
  if (termStatus.value === 'closed') return t('pages.sandboxConsole.terminalStatus.closed')
  return t('pages.sandboxConsole.terminalStatus.connecting')
})

let term: Terminal | null = null
let fit: FitAddon | null = null
let ws: WebSocket | null = null
let ro: ResizeObserver | null = null
// Last dimensions sent to the PTY. Used to suppress redundant resize frames:
// every SIGWINCH makes the shell redraw its prompt line, so spurious resizes
// (e.g. the ResizeObserver firing when the terminal is hidden/shown by a tab
// switch) would litter the buffer with duplicated prompt fragments.
let lastCols = 0
let lastRows = 0

async function loadMeta() {
  metaLoading.value = true
  try {
    sandbox.value = await api.getSandbox(id)
  } catch {
    try {
      const list = await api.listSandboxes()
      sandbox.value = list.find((s) => s.id === id) || null
    } catch {
      sandbox.value = null
    }
  } finally {
    metaLoading.value = false
  }
}

// Keep status and countdown current while the desktop console is visible.
const META_REFRESH_MS = 60_000
let metaPoll: number | undefined
function stopMetaPoll() {
  window.clearInterval(metaPoll)
  metaPoll = undefined
}

async function refreshMeta() {
  try {
    sandbox.value = await api.getSandbox(id)
  } catch {
    /* keep the last known metadata */
  }
}

const sandboxUptime = computed(() => {
  const raw = sandbox.value?.createdAt
  if (!raw) return ''
  const ms = Date.now() - new Date(raw).getTime()
  if (!Number.isFinite(ms) || ms < 0) return ''
  const minutes = Math.floor(ms / 60_000)
  if (minutes < 60) return `${minutes}m`
  return `${Math.floor(minutes / 60)}h ${minutes % 60}m`
})

function initTerminal() {
  if (!pageActive() || term || !termHost.value) return
  termStatus.value = 'connecting'
  term = new Terminal({
    fontSize: 12.5,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
    cursorBlink: true,
    theme: { background: '#0b0e14', foreground: '#cdd6f4' },
  })
  fit = new FitAddon()
  term.loadAddon(fit)
  term.open(termHost.value)
  doFit()
  ro = new ResizeObserver(() => {
    doFit()
    sendResize()
  })
  ro.observe(termHost.value)

  const sock = new WebSocket(api.sandboxTerminalWsUrl(id))
  ws = sock
  sock.binaryType = 'arraybuffer'
  sock.onopen = () => {
    if (ws !== sock) return
    termStatus.value = 'open'
    sendResize()
  }
  sock.onmessage = (ev) => {
    if (ws !== sock) return
    if (typeof ev.data === 'string') {
      try {
        const m = JSON.parse(ev.data)
        if (m.type === 'error') term?.write(`\r\n\x1b[31m${m.data}\x1b[0m\r\n`)
        return
      } catch {
        term?.write(ev.data)
        return
      }
    }
    term?.write(new Uint8Array(ev.data as ArrayBuffer))
  }
  sock.onclose = () => {
    if (ws !== sock) return
    termStatus.value = 'closed'
    term?.write(`\r\n\x1b[33m${t('pages.sandboxConsole.disconnected')}\x1b[0m\r\n`)
  }

  term.onData((d) => {
    if (ws?.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: 'input', data: d }))
  })
}

// termVisible reports whether the terminal pane is actually laid out. When a
// tab switch hides it via v-show (display:none) the host collapses to 0×0;
// fitting/resizing then would compute a bogus geometry and reflow the shell.
function termVisible(): boolean {
  const el = termHost.value
  return !!el && el.clientWidth > 0 && el.clientHeight > 0
}
function doFit() {
  if (!fit || !termVisible()) return
  try {
    fit.fit()
  } catch {
    /* host not laid out yet */
  }
}
function sendResize() {
  if (!term || ws?.readyState !== WebSocket.OPEN || !termVisible()) return
  if (term.cols === lastCols && term.rows === lastRows) return
  lastCols = term.cols
  lastRows = term.rows
  ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
}

const ideUnavailable = computed(
  () => !metaLoading.value && !!sandbox.value && sandbox.value.hasCodeServer === false,
)
const showIdeLoading = computed(
  () => tab.value === 'ide' && !ideUnavailable.value && !ideLoaded.value,
)
function onIdeLoad() {
  ideLoaded.value = true
}
function retryIde() {
  ideLoaded.value = false
  ideFrameKey.value += 1
}
// Only a terminal needs to wait for the initial metadata request. In particular,
// archived logs can load immediately without opening a PTY or waking the guest.
const activeTab = computed(() => {
  if (isMobile.value || (tab.value === 'terminal' && metaLoading.value)) return null
  return tab.value
})
const pageActive = useTerminalPage(disposeConsole, startConsole)

onMounted(() => {
  void loadMeta()
  startConsole()
})
watch(activeTab, startConsole, { flush: 'post' })

function startConsole() {
  if (!pageActive()) return
  const current = activeTab.value
  if (!current) {
    stopMetaPoll()
    return
  }
  if (metaPoll === undefined) metaPoll = window.setInterval(refreshMeta, META_REFRESH_MS)
  if (current === 'terminal') {
    if (term) doFit()
    else initTerminal()
  }
  if (current === 'ide') ideMounted.value = true
  if (current === 'novnc') novncMounted.value = true
  if (current === 'computer') computerMounted.value = true
  if (current === 'log') void fetchLog()
}

function disposeConsole() {
  stopMetaPoll()
  ro?.disconnect()
  ro = null
  const sock = ws
  ws = null
  sock?.close()
  term?.dispose()
  term = null
  fit = null
  lastCols = 0
  lastRows = 0
}
</script>

<template>
  <div
    v-if="isMobile"
    class="flex h-full min-h-0 flex-col overflow-auto bg-base"
    data-testid="sandbox-console-mobile"
  >
    <div class="flex shrink-0 items-center gap-2 border-b border-line px-3 py-2">
      <button
        type="button"
        class="flex min-h-11 items-center gap-1 text-[13px] text-txt3 hover:text-txt"
        @click="router.push('/sandboxes')"
      >
        <Icon name="arrow-left" :size="15" />{{ t('pages.sandboxConsole.back') }}
      </button>
      <span class="truncate text-[13px] font-medium text-txt">{{ sandboxTitle }}</span>
    </div>
    <div class="flex flex-1 flex-col items-center px-5 py-8 text-center">
      <div class="rounded-lg mb-3 flex h-10 w-10 items-center justify-center border border-info/35 bg-info/10 text-info"><Icon name="server-unavailable" :size="22" :interactive="false" /></div>
      <h3 class="text-[14px] font-semibold text-txt">{{ t('pages.sandboxConsole.mobile.title') }}</h3>
      <p class="mt-2 max-w-[32ch] text-[12.5px] leading-relaxed text-txt2">{{ t(NovncPreviewPanel ? 'pages.sandboxConsole.mobile.desc' : 'pages.sandboxConsole.mobile.editorDesc') }}</p>
      <button
        type="button"
        class="rounded-md mt-4 min-h-11 border border-line bg-transparent px-4 text-[13px] text-txt2 hover:border-accent hover:text-txt"
        data-testid="sandbox-console-peek"
        @click="showSandboxPeek = !showSandboxPeek"
      >
        {{ t('pages.sandboxConsole.mobile.peek') }}
      </button>
    </div>
    <div
      v-if="showSandboxPeek"
      class="rounded-lg mx-4 mb-6 border border-line bg-surface p-3 text-left"
      data-testid="sandbox-console-summary"
    >
      <div class="mb-2 text-[11px] uppercase tracking-wider text-txt3">{{ t('pages.sandboxConsole.mobile.summaryLabel') }}</div>
      <p v-if="metaLoading" class="text-[12px] text-txt3">{{ t('pages.sandboxConsole.mobile.loading') }}</p>
      <p v-else-if="!sandbox" class="text-[12px] text-txt3">{{ t('pages.sandboxConsole.mobile.empty') }}</p>
      <pre
        v-else
        class="whitespace-pre-wrap break-words font-mono text-[12px] leading-relaxed text-txt2"
      >{{ t('pages.sandboxConsole.mobile.name') }}: {{ sandbox.name || sandboxTitle }}
{{ t('pages.sandboxConsole.mobile.status') }}: {{ sandbox.status }}
{{ t('pages.sandboxConsole.mobile.containerStatus') }}: {{ sandbox.containerStatus }}
{{ t('pages.sandboxConsole.mobile.uptime') }}: {{ sandboxUptime || '—' }}

{{ t(NovncPreviewPanel ? 'pages.sandboxConsole.mobile.desktopHint' : 'pages.sandboxConsole.mobile.editorHint') }}</pre>
    </div>
  </div>
  <div v-if="desktopMounted" v-show="!isMobile" class="flex h-full flex-col">
    <div class="flex h-12 shrink-0 items-center gap-3 border-b border-line px-4">
      <button class="flex shrink-0 items-center gap-1 whitespace-nowrap text-[13px] text-txt3 hover:text-txt" @click="router.push('/sandboxes')">
        <Icon name="arrow-left" :size="15" />{{ t('pages.sandboxConsole.back') }}
      </button>
      <span class="min-w-0 truncate text-[13px] font-medium text-txt" :title="sandboxTitle">{{ sandboxTitle }}</span>
      <SlidingTabs :value="tab" class="ml-4 flex shrink-0 gap-1 whitespace-nowrap" indicator-class="rounded bg-accent-dim">
        <button
          v-for="item in tabItems"
          :key="item.k"
          class="flex items-center gap-1.5 rounded px-3.5 py-1.5 text-[13px] transition"
          :class="tab === item.k ? 'text-txt' : 'text-txt3 hover:text-txt2'"
          :data-active="tab === item.k"
          @click="tab = item.k as any"
        ><Icon :name="item.i" :size="15" />{{ item.l }}</button>
      </SlidingTabs>

      <span
        v-if="tab === 'terminal'"
        class="ml-auto chip"
        :class="termStatus === 'open' ? 'border-ok/30 text-ok' : termStatus === 'closed' ? 'border-err/30 text-err' : 'border-line text-txt3'"
      >{{ termStatusLabel }}</span>
    </div>

    <div class="min-h-0 flex-1">
      <!-- terminal kept mounted; toggled with the IDE iframe -->
      <div v-show="tab === 'terminal'" class="h-full bg-[#0b0e14] p-2">
        <div ref="termHost" class="h-full w-full" />
      </div>

      <div
        v-show="tab === 'ide'"
        class="relative h-full"
        :aria-busy="showIdeLoading ? 'true' : 'false'"
        data-testid="sandbox-console-ide-pane"
      >
        <iframe
          v-if="ideMounted && sandbox?.hasCodeServer"
          :key="ideFrameKey"
          :src="api.sandboxIdeUrl(id)"
          class="h-full w-full border-0 bg-white"
          title="code-server"
          @load="onIdeLoad"
        />
        <div
          v-else-if="ideMounted && ideUnavailable"
          class="flex h-full items-center justify-center px-6 text-center text-sm text-txt3"
          data-testid="sandbox-console-ide-unavailable"
        >
          {{ t('pages.sandboxConsole.ideUnavailable') }}
        </div>
        <HardLoadLayer
          v-if="showIdeLoading"
          overlay
          :stuck-after-ms="IFRAME_BOOT_STUCK_MS"
          :stage="t('pages.sandboxConsole.ideLoading')"
          @retry="retryIde"
        />
      </div>

      <!-- Release remote control while the mobile summary replaces the desktop. -->
      <div v-show="tab === 'novnc'" class="h-full">
        <NovncPreviewPanel
          v-if="!isMobile && NovncPreviewPanel && novncMounted"
          :sandbox-id="id"
          console
          fill
        />
      </div>

      <!-- Desktop image: the whole computer, framed screen with a control dock -->
      <div v-show="tab === 'computer'" class="h-full">
        <NovncPreviewPanel
          v-if="!isMobile && NovncPreviewPanel && computerMounted"
          :sandbox-id="id"
          console
          computer
          fill
        />
      </div>

      <!-- container logs (docker logs): live or archived snapshot -->
      <div
        v-show="tab === 'log'"
        class="relative flex h-full flex-col"
        :aria-busy="logLoading ? 'true' : 'false'"
      >
        <RefreshStrip v-if="logLoading && log?.content" :message="t('pages.sandboxConsole.logRefreshing')" />
        <div class="flex items-center gap-2 border-b border-line px-3 py-1.5 text-[11px] text-txt3">
          <Icon name="terminal" :size="12" />
          <span>{{ t('pages.sandboxConsole.logTitle') }}</span>
          <span v-if="log?.live" class="inline-flex items-center rounded-full border border-accent/40 bg-accent-dim px-2 py-0.5 text-[10px] text-accent">{{ t('pages.sandboxLog.live') }}</span>
          <span v-else-if="log?.found" class="chip">{{ t('pages.sandboxLog.archived') }}</span>
          <div class="flex-1" />
          <button class="text-txt3 hover:text-txt" :title="t('common.buttons.refresh')" @click="fetchLog"><Icon name="refresh" :size="12" /></button>
        </div>
        <div class="scroll-area relative min-h-0 flex-1 overflow-auto bg-[#0b0e14] p-3">
          <div
            v-if="logError"
            class="mb-2 rounded-lg border border-err/30 bg-err/10 px-3 py-2.5 text-[12px] text-err"
            role="alert"
            data-testid="sandbox-console-log-error"
          >
            <p>{{ logError }}</p>
            <button
              type="button"
              class="rounded-lg mt-2 inline-flex min-h-11 items-center border border-line px-3 text-[12px] text-txt"
              @click="fetchLog"
            >
              {{ t('common.chatImage.retry') }}
            </button>
          </div>
          <pre v-if="log?.content" class="whitespace-pre-wrap break-all font-mono text-[11px] leading-relaxed text-[#cdd6f4]">{{ log.content }}</pre>
          <HardLoadLayer
            v-else-if="logLoading && !logError"
            :overlay="false"
            :stuck-after-ms="10_000"
            :stage="t('common.loading.label')"
            @retry="fetchLog"
          />
          <div v-else-if="!logError" class="flex h-full items-center justify-center text-center text-[12px] text-[#cdd6f4]" data-testid="sandbox-console-log-empty">
            {{ t('pages.sandboxConsole.logEmpty') }}
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
