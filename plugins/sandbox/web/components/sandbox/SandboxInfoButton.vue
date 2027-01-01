<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { getFeatures } from '@/plugins/api/features'
import ConversationActions from '@plugins/projects/web/contracts/ConversationActions.vue'
import { fmtCost } from '@plugins/conversation/web/contracts/tokenAnalyticsShared'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import TruncatedTextTooltip from '@/components/ui/TruncatedTextTooltip.vue'
import { api as sandboxApi } from '@plugins/sandbox/web/contracts/client'
import type { Conversation, ConversationTaskInfo } from '@/plugins/api/transport/apiTypes'
import { fmtTokenCount } from '@plugins/conversation/web/contracts/tokenUsage'
import { copyToClipboard } from '@/plugins/api/shared/copyToClipboard'
import { formatBytes, relTime } from '@/plugins/api/shared/format'
import { sessionRepos } from '@plugins/conversation/web/contracts/sessionRepos'
import { SANDBOX_WORKSPACE, canSetSandboxKeepAlive, sandboxConnectionAllowed, sandboxDisplayState, sandboxLifecycle, sandboxManagementAllowed, sandboxTarget, type SandboxAction } from '../../contracts/sandboxDisplayState'
import { formatRemaining } from './idleCountdown'
import SandboxTokenTooltip from './SandboxTokenTooltip.vue'

const props = withDefaults(defineProps<{
  session: Conversation
  loadTask: (id: string, signal: AbortSignal) => Promise<ConversationTaskInfo>
  busy: boolean
  queued?: number
  paused: boolean
  waking: boolean
  /** Embedded views show state only. */
  readonly?: boolean
  conversationActions?: { close: () => void; remove: () => void }
  /** The action whose request is in flight. */
  pending?: SandboxAction
}>(), { queued: 0, readonly: false, pending: null })

const emit = defineEmits<{
  action: [action: Exclude<SandboxAction, null>]
  /** The panel opened; the parent should refresh the live session view. */
  refresh: []
}>()

const { t } = useI18n()
const { user } = useAuth()
const connectors = getFeatures().widgets('sandbox.connect')
const connectionLabels = getFeatures().widgets('sandbox.connections')

const open = ref(false)
const detailsOpen = ref(false)
const detailsId = useId()
const trigger = ref<HTMLButtonElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const panelStyle = ref<Record<string, string>>({})
const sheet = ref(false)
const now = ref(Date.now())
const copied = ref('')
const taskInfo = ref<ConversationTaskInfo>()
const taskInfoFailed = ref(false)
let tick: ReturnType<typeof setInterval> | undefined
let refreshTimer: ReturnType<typeof setInterval> | undefined
/** IDE connections change outside this page, so an open panel re-reads the session. */
const REFRESH_MS = 10_000
let copiedTimer: ReturnType<typeof setTimeout> | undefined

const sandboxId = computed(() => props.session.sandbox?.id || props.session.sandboxId || 0)
const readOnly = computed(() => props.readonly || !!props.session.workspaceDeleted)
const sandboxReadOnly = computed(() => readOnly.value || !sandboxManagementAllowed(props.session, user.value?.username))
const bound = computed(() => sandboxTarget(props.session, sandboxReadOnly.value))
const display = computed(() => sandboxDisplayState({
  status: props.session.status,
  sandboxStatus: props.session.sandbox?.status,
  containerStatus: props.session.sandbox?.containerStatus,
  paused: props.paused,
  waking: props.waking,
  busy: props.busy,
  queued: props.queued,
}))
const lifecycle = computed(() => sandboxLifecycle(props.session))
const stateLabel = computed(() => t(`pages.conversation.sandboxInfo.state.${display.value.kind}`))
const blockedReason = computed(() => {
  if (props.session.workspaceDeleted) return t('pages.conversation.sandboxInfo.unavailable.deleted')
  if (props.readonly) return t('pages.conversation.sandboxInfo.unavailable.readonly')
  const state = display.value.connection
  return sandboxConnectionAllowed(state) ? '' : t(`pages.conversation.sandboxInfo.unavailable.${state}`)
})
const errorText = computed(() => (display.value.kind === 'error' && props.session.sandbox?.error) ||
  (props.session.status === 'error' && props.session.error) || '')
const environmentRunning = computed(() => display.value.kind === 'running' || display.value.kind === 'busy')

const duration = computed(() => {
  const { reclaim, destroyAt } = lifecycle.value
  if (display.value.kind !== 'running' || reclaim !== 'countdown' || !destroyAt) return ''
  return formatRemaining(destroyAt.getTime() - now.value, '', (hours, minutes, seconds) => {
    const unit = hours ? 'hours' : minutes ? 'minutes' : 'seconds'
    return t(`pages.conversation.sandboxInfo.lifecycle.duration.${unit}`, { hours, minutes, seconds })
  })
})
const reclaimText = computed(() => {
  if (!environmentRunning.value) return ''
  const l = lifecycle.value
  switch (l.reclaim) {
    case 'exempt': return t('pages.conversation.sandboxInfo.lifecycle.exempt')
    case 'keepAlive': return t('pages.conversation.sandboxInfo.lifecycle.keptAlive')
    case 'connected': return t('pages.conversation.sandboxInfo.lifecycle.connected')
    case 'countdown':
      if (display.value.kind === 'busy') return t('pages.conversation.sandboxInfo.lifecycle.afterTurn')
      return duration.value
        ? t('pages.conversation.sandboxInfo.lifecycle.countdown', { time: duration.value })
        : t('pages.conversation.sandboxInfo.lifecycle.soon')
    default:
      return display.value.kind === 'busy' && l.kind === 'snapshot'
        ? t('pages.conversation.sandboxInfo.lifecycle.afterTurn')
        : ''
  }
})
const settingsLink = computed(() => !props.session.idleReclaimExempt && canSetSandboxKeepAlive(bound.value)
  ? { path: '/project', query: { project: props.session.projectId, tab: 'projects.settings' } }
  : undefined)
const showConnections = computed(() => environmentRunning.value && lifecycle.value.connections && connectionLabels.length)
const kindText = computed(() => {
  if (lifecycle.value.kind === 'snapshot') return t('pages.conversation.sandboxInfo.lifecycle.kindSnapshot')
  if (lifecycle.value.kind === 'files') return t('pages.conversation.sandboxInfo.lifecycle.kindFiles')
  return ''
})
const backupText = computed(() => {
  const { backupAt, backupSize } = props.session
  if (!backupAt) return ''
  const age = relTime(backupAt)
  return backupSize && backupSize > 0 ? `${age} · ${formatBytes(backupSize)}` : age
})

const repos = computed(() => sessionRepos(props.session))
const repoText = computed(() => {
  if (!repos.value.length) return t('pages.conversation.sandboxInfo.details.emptyRepo')
  const names = repos.value.map((r) => r.name).join(', ')
  const branch = repos.value.length === 1 ? repos.value[0]?.branch : undefined
  return branch ? `${names} · ${branch}` : names
})

const action = computed(() => readOnly.value || (display.value.action === 'wake' && !bound.value) ? null : display.value.action)
const actionLabel = computed(() => action.value ? t(`pages.conversation.sandboxInfo.action.${action.value}`) : '')
const actionIcon = computed(() => action.value === 'wake' ? 'play' : 'refresh')
const webIdeUrl = computed(() => bound.value && display.value.connection === 'running' && props.session.sandbox?.hasCodeServer
  ? sandboxApi.sandboxIdeUrl(sandboxId.value, props.session.workDir)
  : '')

watch(
  [() => open.value && detailsOpen.value && !readOnly.value, () => props.session.id],
  ([visible, sessionId], _, onCleanup) => {
    taskInfo.value = undefined
    taskInfoFailed.value = false
    if (!visible) return

    const controller = new AbortController()
    let loading = false
    async function refreshTaskInfo() {
      if (loading) return
      loading = true
      try {
        const next = await props.loadTask(sessionId, controller.signal)
        if (!controller.signal.aborted) taskInfo.value = next
      } catch {
        if (!controller.signal.aborted) taskInfoFailed.value = true
      } finally {
        loading = false
      }
    }
    void refreshTaskInfo()
    const interval = window.setInterval(refreshTaskInfo, REFRESH_MS)
    onCleanup(() => {
      controller.abort()
      window.clearInterval(interval)
    })
  },
)

function place() {
  const el = trigger.value
  if (!el) return
  sheet.value = window.innerWidth < 640
  if (sheet.value) {
    panelStyle.value = {}
    return
  }
  const rect = el.getBoundingClientRect()
  const width = Math.min(360, window.innerWidth - 16)
  const left = Math.max(8, Math.min(rect.right - width, window.innerWidth - width - 8))
  panelStyle.value = {
    top: `${Math.round(rect.bottom + 6)}px`,
    left: `${Math.round(left)}px`,
    width: `${width}px`,
    maxHeight: `${Math.max(240, window.innerHeight - rect.bottom - 18)}px`,
  }
}

async function show() {
  detailsOpen.value = false
  open.value = true
  now.value = Date.now()
  emit('refresh')
  tick = setInterval(() => { now.value = Date.now() }, 1000)
  refreshTimer = setInterval(() => emit('refresh'), REFRESH_MS)
  await nextTick()
  place()
  panel.value?.focus()
}

function hide(returnFocus = false) {
  if (!open.value) return
  open.value = false
  if (tick) clearInterval(tick)
  if (refreshTimer) clearInterval(refreshTimer)
  tick = undefined
  refreshTimer = undefined
  if (returnFocus) trigger.value?.focus()
}

function toggle() {
  if (open.value) hide()
  else void show()
}

function onDocPointer(e: Event) {
  const target = e.target as Node | null
  if (!target || trigger.value?.contains(target) || panel.value?.contains(target)) return
  // Widgets may teleport a picker or dialog outside this panel.
  for (const control of panel.value?.querySelectorAll('[aria-controls]') ?? []) {
    const popup = document.getElementById(control.getAttribute('aria-controls') || '')
    if (popup?.contains(target)) return
  }
  const el = target instanceof Element ? target : target.parentElement
  if (el?.closest(
    '[data-sandbox-info-overlay], ' +
    '[data-testid="sandbox-info-token-breakdown"], [data-testid="sandbox-info-task-value-breakdown"]',
  )) return
  hide()
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && open.value) {
    e.stopPropagation()
    hide(true)
  }
}

watch(() => props.session.id, () => hide())

watch(open, (value) => {
  if (value) {
    document.addEventListener('pointerdown', onDocPointer, true)
    window.addEventListener('resize', place)
  } else {
    document.removeEventListener('pointerdown', onDocPointer, true)
    window.removeEventListener('resize', place)
  }
})

onBeforeUnmount(() => {
  hide()
  document.removeEventListener('pointerdown', onDocPointer, true)
  window.removeEventListener('resize', place)
  if (copiedTimer) clearTimeout(copiedTimer)
})

async function copy(key: string, text: string) {
  if (!(await copyToClipboard(text))) return
  copied.value = key
  if (copiedTimer) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => { copied.value = '' }, 1500)
}

function runAction() {
  if (action.value) emit('action', action.value)
}

/** The IDE link opens the app; a paused sandbox starts waking at the same time. */
function onIDELaunch() {
  if (action.value === 'wake') emit('action', 'wake')
}
</script>

<template>
  <div class="sandbox-info" data-testid="sandbox-info">
    <button
      ref="trigger"
      type="button"
      class="sandbox-info-trigger"
      data-testid="sandbox-info-toggle"
      :aria-label="t('pages.conversation.sandboxInfo.button')"
      :title="`${t('pages.conversation.sandboxInfo.button')} · ${stateLabel}`"
      aria-haspopup="dialog"
      :aria-expanded="open ? 'true' : 'false'"
      :aria-pressed="open"
      @click="toggle"
    >
      <Icon name="info" :size="16" aria-hidden="true" />
    </button>

    <Teleport to="body">
      <div v-if="open && sheet" class="sandbox-info-scrim" aria-hidden="true" />
      <div
        v-if="open"
        ref="panel"
        class="sandbox-info-panel"
        :class="{ 'is-sheet': sheet }"
        role="dialog"
        :aria-label="t('pages.conversation.sandboxInfo.button')"
        tabindex="-1"
        :style="panelStyle"
        data-testid="sandbox-info-panel"
        @keydown="onKeydown"
      >
        <div class="sandbox-info-body">
          <header class="sandbox-info-head">
            <div class="min-w-0">
              <h2
                class="truncate text-[14px] font-semibold leading-tight text-txt"
                :class="{ 'font-mono': session.sandbox?.name }"
                :title="session.sandbox?.name"
              >
                {{ session.sandbox?.name || t('pages.conversation.sandboxInfo.title') }}
              </h2>
              <p v-if="sandboxId || kindText" class="sandbox-info-meta">
                <span v-if="sandboxId" class="font-mono">#{{ sandboxId }}</span>
                <span v-if="sandboxId && kindText" aria-hidden="true">·</span>
                <span v-if="kindText">{{ kindText }}</span>
              </p>
            </div>
            <span class="sandbox-info-status">
              <span class="sandbox-info-dot" :data-tone="display.tone" data-testid="sandbox-info-dot" aria-hidden="true" />
              <span data-testid="sandbox-info-state">{{ stateLabel }}</span>
            </span>
          </header>
          <p v-if="display.step" class="sandbox-info-note mt-2">{{ t(`pages.conversation.sandboxInfo.step.${display.step}`) }}</p>
          <p v-if="errorText" class="mt-2 break-words text-xs text-err" data-testid="sandbox-info-error">
            {{ errorText }}
          </p>

          <div class="sandbox-info-connect">
            <template v-if="bound">
              <component
                v-for="item in connectors"
                :is="item.component"
                :key="item.id"
                :sandbox-id="sandboxId"
                :work-dir="session.workDir"
                :state="display.connection"
                @launch="onIDELaunch"
                @dismiss="hide()"
              />
            </template>
            <a v-if="webIdeUrl" :href="webIdeUrl" target="_blank" rel="noopener" class="sandbox-info-web-ide" data-testid="sandbox-info-web-ide">
              <Icon name="stage-ide" :size="14" aria-hidden="true" />{{ t('pages.conversation.sandboxInfo.webIde') }}
              <Icon name="arrow-right" :size="11" class="-rotate-45 text-txt3" aria-hidden="true" />
            </a>
            <p v-if="blockedReason" class="sandbox-info-note order-last basis-full" data-testid="sandbox-info-ide-blocked">{{ blockedReason }}</p>
          </div>

          <section v-if="reclaimText || settingsLink || showConnections || backupText" class="sandbox-info-runtime" data-testid="sandbox-info-lifecycle">
            <component v-if="reclaimText || settingsLink" :is="settingsLink ? RouterLink : 'div'" :to="settingsLink"
              class="sandbox-info-runtime-row" :title="settingsLink && t('pages.conversation.sandboxInfo.lifecycle.projectSettings')"
              :data-testid="settingsLink && 'sandbox-info-project-settings'" @click="settingsLink && hide()">
              <span class="sandbox-info-row-label">
                {{ lifecycle.reclaim === 'exempt' ? t('pages.conversation.sandboxInfo.lifecycle.idlePolicy') : t('pages.conversation.sandboxInfo.lifecycle.autoPause') }}
              </span>
              <span class="flex items-center gap-1 text-right font-medium tabular-nums">
                <span v-if="reclaimText" data-testid="sandbox-info-reclaim">{{ reclaimText }}</span>
                <span v-else>{{ t('pages.conversation.sandboxInfo.lifecycle.projectSettings') }}</span>
                <Icon v-if="settingsLink" name="chevron-right" :size="14" class="text-txt3" aria-hidden="true" />
              </span>
            </component>
            <p v-if="showConnections" class="sandbox-info-note">
              <component v-for="item in connectionLabels" :is="item.component" :key="item.id" :count="lifecycle.connections" />
              <template v-if="lifecycle.reclaim === 'connected'"> · {{ t('pages.conversation.sandboxInfo.lifecycle.afterDisconnect') }}</template>
            </p>
            <div v-if="backupText" class="sandbox-info-runtime-row">
              <span class="sandbox-info-row-label">{{ t('pages.conversation.sandboxInfo.lifecycle.backup') }}</span>
              <span class="text-right tabular-nums text-txt2">{{ backupText }}</span>
            </div>
          </section>
          <ConversationActions
            v-if="!readOnly && conversationActions"
            class="sandbox-info-conversation"
            :session="session"
            v-on="conversationActions"
            @dismiss="hide(true)"
          />
        </div>

        <footer class="sandbox-info-footer">
          <button
            type="button"
            class="sandbox-info-details-toggle"
            :aria-expanded="detailsOpen"
            :aria-controls="detailsId"
            data-testid="sandbox-info-details-toggle"
            @click="detailsOpen = !detailsOpen"
          >
            <Icon name="chevron-right" :size="14" :interactive="false" class="ui-fold-chevron" aria-hidden="true" />
            {{ t('pages.conversation.sandboxInfo.details.title') }}
          </button>
          <AppButton
            v-if="action"
            size="sm"
            variant="primary"
            :icon="actionIcon"
            :loading="pending === action"
            data-testid="sandbox-info-action"
            @click="runAction"
          >{{ actionLabel }}</AppButton>
        </footer>
        <div
          :id="detailsId"
          class="ui-fold shrink-0"
          :class="{ 'is-open': detailsOpen }"
          :inert="!detailsOpen"
          data-testid="sandbox-info-details"
        >
          <Transition name="ui-tip-fade">
            <div v-if="detailsOpen" class="ui-fold-inner">
              <div class="sandbox-info-details">
                <dl v-if="!readOnly" class="sandbox-info-rows">
                  <dt>{{ t('pages.conversation.sandboxInfo.details.totalTokens') }}</dt>
                  <dd class="tabular-nums" data-testid="sandbox-info-task-tokens">
                    <SandboxTokenTooltip v-if="taskInfo?.usage.reported" :usage="taskInfo.usage" />
                    <span v-else-if="taskInfo" class="sandbox-info-note">{{ t('pages.chatMessageInfo.notReported') }}</span>
                    <span v-else class="sandbox-info-note">{{ t(taskInfoFailed ? 'common.loading.failed' : 'common.loading.inProgress') }}</span>
                    <span v-if="taskInfo?.usage.incomplete" class="sandbox-info-note block">{{ t('pages.conversation.sandboxInfo.details.incompleteUsage') }}</span>
                  </dd>
                  <template v-if="taskInfo?.projectUsage">
                    <dt>{{ t('pages.conversation.sandboxInfo.details.projectTokens') }}</dt>
                    <dd class="tabular-nums" data-testid="sandbox-info-project-tokens">
                      <SandboxTokenTooltip v-if="taskInfo.projectUsage.reported" :usage="taskInfo.projectUsage" />
                      <span v-else class="sandbox-info-note">{{ t('pages.chatMessageInfo.notReported') }}</span>
                      <span v-if="taskInfo.projectUsage.incomplete" class="sandbox-info-note block">{{ t('pages.conversation.sandboxInfo.details.incompleteUsage') }}</span>
                    </dd>
                  </template>
                  <dt>{{ t('pages.conversation.sandboxInfo.details.taskValue') }}</dt>
                  <dd class="tabular-nums" data-testid="sandbox-info-task-value">
                    <TruncatedTextTooltip
                      v-if="taskInfo?.usage.cost != null"
                      :text="fmtCost(taskInfo.usage.cost, taskInfo.usage.currency)"
                      class="cursor-help rounded-sm font-medium underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-accent/50"
                    >
                      <template #tooltip>
                        <dl class="grid grid-cols-[max-content_auto] gap-x-5 gap-y-0.5 py-0.5 tabular-nums" data-testid="sandbox-info-task-value-breakdown">
                          <dt class="text-txt2">{{ t('pages.conversation.sandboxInfo.details.pricedTokens') }}</dt>
                          <dd class="text-right">{{ fmtTokenCount(taskInfo.usage.total - (taskInfo.usage.unpricedTotal ?? 0)) }}</dd>
                          <dt class="text-txt2">{{ t('pages.conversation.sandboxInfo.details.unpricedTokens') }}</dt>
                          <dd class="text-right">{{ fmtTokenCount(taskInfo.usage.unpricedTotal ?? 0) }}</dd>
                        </dl>
                      </template>
                    </TruncatedTextTooltip>
                    <span v-else class="sandbox-info-note">{{ taskInfo?.usage.unpricedTotal ? t('pages.tokenAnalytics.kpiCostUnpriced') : '—' }}</span>
                  </dd>
                </dl>
                <dl class="sandbox-info-rows">
                  <dt>{{ t('pages.conversation.sandboxInfo.details.agent') }}</dt>
                  <dd>{{ session.agentName }}</dd>
                  <dt>{{ t('pages.conversation.sandboxInfo.details.repo') }}</dt>
                  <dd class="truncate" :title="repoText">{{ repoText }}</dd>
                  <dt>{{ t('pages.conversation.sandboxInfo.details.workdir') }}</dt>
                  <dd class="flex items-center justify-end gap-1">
                    <span class="min-w-0 break-all font-mono">{{ session.workDir || SANDBOX_WORKSPACE }}</span>
                    <button type="button" class="sandbox-info-copy" :aria-label="t('pages.conversation.sandboxInfo.copy')" @click="copy('workdir', session.workDir || SANDBOX_WORKSPACE)">
                      <Icon :name="copied === 'workdir' ? 'check' : 'copy'" :size="12" aria-hidden="true" />
                    </button>
                  </dd>
                </dl>
                <dl v-if="lifecycle.modelActiveAt || session.sandbox?.createdAt" class="sandbox-info-rows sandbox-info-times tabular-nums">
                  <template v-if="lifecycle.modelActiveAt">
                    <dt>{{ t('pages.conversation.sandboxInfo.lifecycle.lastModel') }}</dt>
                    <dd :title="t('pages.conversation.sandboxInfo.lifecycle.lastModelHint')">{{ relTime(lifecycle.modelActiveAt.toISOString()) }}</dd>
                  </template>
                  <template v-if="session.sandbox?.createdAt">
                    <dt>{{ t('pages.conversation.sandboxInfo.details.created') }}</dt>
                    <dd>{{ new Date(session.sandbox.createdAt).toLocaleString() }}</dd>
                  </template>
                </dl>
              </div>
            </div>
          </Transition>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.sandbox-info { display: inline-flex; }
/* Matches the conversation toolbar's mode toggles beside it. */
.sandbox-info-trigger {
  display: inline-flex;
  width: 32px;
  height: 32px;
  flex: none;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: rgb(var(--c-txt3));
  transition: background var(--dur-ui), color var(--dur-ui), border-color var(--dur-ui);
}
.sandbox-info-trigger:hover { background: rgb(var(--c-txt) / .04); color: rgb(var(--c-txt)); }
.sandbox-info-trigger[aria-pressed="true"] { border-color: rgb(var(--c-line)); background: rgb(var(--c-base)); color: rgb(var(--c-txt)); }
.sandbox-info-trigger:focus-visible { outline: 2px solid rgb(var(--c-accent) / .5); outline-offset: 2px; }
.sandbox-info-dot {
  width: 6px;
  height: 6px;
  flex: none;
  border-radius: 999px;
  background: rgb(var(--c-txt3));
}
.sandbox-info-dot[data-tone="ok"] { background: rgb(var(--c-ok)); }
.sandbox-info-dot[data-tone="err"] { background: rgb(var(--c-err)); }
.sandbox-info-dot[data-tone="pending"] { background: rgb(var(--c-warn)); animation: sandbox-info-breathe 1.6s ease-in-out infinite; }
.sandbox-info-panel {
  position: fixed;
  z-index: 60;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  border: 1px solid rgb(var(--c-line));
  border-radius: 12px;
  background: rgb(var(--c-surface));
  box-shadow: 0 10px 32px rgb(0 0 0 / .12);
  outline: none;
}
.sandbox-info-panel.is-sheet { inset: auto 0 0 0; max-height: 85vh; border-radius: 14px 14px 0 0; }
.sandbox-info-scrim { position: fixed; z-index: 59; inset: 0; background: rgb(0 0 0 / .28); }
.sandbox-info-body { padding: 14px 15px 7px; }
.sandbox-info-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; }
.sandbox-info-meta {
  display: flex; align-items: center; gap: 6px; margin-top: 4px;
  font-size: 11.5px; color: rgb(var(--c-txt2));
}
.sandbox-info-status {
  display: inline-flex; align-items: center; gap: 6px; max-width: 52%;
  font-size: 11.5px; font-weight: 500; color: rgb(var(--c-txt2));
}
.sandbox-info-connect:empty { display: none; }
.sandbox-info-connect { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; margin-top: 12px; }
.sandbox-info-web-ide, .sandbox-info-details-toggle {
  display: inline-flex; align-items: center; gap: 5px; min-height: 28px;
  padding: 0 6px; border-radius: 6px; font-size: 12px; font-weight: 500;
  color: rgb(var(--c-txt2));
}
.sandbox-info-web-ide:hover, .sandbox-info-details-toggle:hover, a.sandbox-info-runtime-row:hover { background: rgb(var(--c-elevated)); }
.sandbox-info-details-toggle[aria-expanded="true"] { color: rgb(var(--c-txt)); }
.sandbox-info-details-toggle .ui-fold-chevron { transition-property: rotate; }
.sandbox-info-details-toggle[aria-expanded="true"] .ui-fold-chevron { rotate: 90deg; }
.sandbox-info-web-ide:focus-visible, .sandbox-info-details-toggle:focus-visible, a.sandbox-info-runtime-row:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / .5); outline-offset: 2px;
}
.sandbox-info-runtime {
  margin-top: 11px; padding-top: 5px; border-top: 1px solid rgb(var(--c-line));
}
.sandbox-info-runtime-row {
  display: flex; align-items: center; justify-content: space-between; gap: 8px;
  min-height: 31px; font-size: 12.5px;
}
.sandbox-info-row-label { flex: none; color: rgb(var(--c-txt2)); }
a.sandbox-info-runtime-row { margin: 0 -6px; padding: 0 6px; border-radius: 6px; }
.sandbox-info-runtime .sandbox-info-note { margin: -1px 0 4px; }
.sandbox-info-conversation { margin-top: 6px; padding-top: 6px; border-top: 1px solid rgb(var(--c-line)); }
.sandbox-info-footer {
  display: flex; align-items: center; justify-content: space-between; gap: 8px; min-height: 43px;
  padding: 5px 10px 5px 9px; border-top: 1px solid rgb(var(--c-line));
}
.sandbox-info-details { padding: 0 15px 13px; }
.sandbox-info-rows {
  display: grid; grid-template-columns: max-content minmax(0, 1fr); align-items: baseline; gap: 5px 12px;
  margin: 0; font-size: 12px; line-height: 18px;
}
.sandbox-info-rows dt { color: rgb(var(--c-txt2)); }
.sandbox-info-rows dd { min-width: 0; margin: 0; text-align: right; overflow-wrap: anywhere; }
.sandbox-info-rows + .sandbox-info-rows { margin-top: 8px; padding-top: 8px; border-top: 1px solid rgb(var(--c-line)); }
.sandbox-info-times { color: rgb(var(--c-txt2)); }
.sandbox-info-note {
  font-size: 11.5px; line-height: 1.5;
  color: color-mix(in srgb, rgb(var(--c-txt3)), rgb(var(--c-txt2)) 45%);
}
.sandbox-info-copy {
  display: inline-flex;
  width: 20px;
  height: 20px;
  flex: none;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  color: rgb(var(--c-txt3));
}
.sandbox-info-copy:hover { background: rgb(var(--c-txt) / .06); color: rgb(var(--c-txt)); }
@keyframes sandbox-info-breathe { 0%, 100% { opacity: 1; } 50% { opacity: .35; } }
@media (prefers-reduced-motion: reduce) {
  .sandbox-info-dot[data-tone="pending"] { animation: none; }
  .ui-tip-fade-enter-from, .ui-tip-fade-leave-to { opacity: 1; }
}
</style>
