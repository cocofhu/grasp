<script lang="ts">
let closeMessageInfo: (() => void) | undefined
</script>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ChatMessageMetadata, TokenUsage } from '@/lib/shared/types'
import { effectiveModelUsageRows, fmtTokenCount, tokenUsageTotal, TOKEN_USAGE_SOURCE_BRIDGE } from '@/lib/run/tokenUsage'
import { fmtTime, fmtTurnElapsed, wallClockSec } from '@/lib/shared/format'
import { ACP_BACKENDS } from '@/lib/shared/regionPolicy'
import Icon from '@/components/ui/Icon.vue'
import ChatCopyButton from './ChatCopyButton.vue'

const props = defineProps<{ metadata?: ChatMessageMetadata; unknownModelDisplayName?: string | null; copyText?: string }>()
const { t, locale } = useI18n()
const trigger = ref<HTMLButtonElement>()
const panel = ref<HTMLElement>()
const open = ref(false)
const pinned = ref(false)
const position = ref({ left: '0px', top: '0px', maxHeight: 'calc(100dvh - 24px)' })
const tipId = `chat-reply-info-${useId().replace(/:/g, '')}`
let closeTimer: ReturnType<typeof setTimeout> | undefined

const validStamp = (values: (string | undefined)[]) => values.find(value => value && Number.isFinite(Date.parse(value))) || ''
const endStamp = computed(() => validStamp([props.metadata?.endedAt, props.metadata?.createdAt, props.metadata?.at]))
const startStamp = computed(() => validStamp([props.metadata?.execution?.startedAt, props.metadata?.startedAt]))
const stamp = computed(() => endStamp.value || startStamp.value)
const fullTime = computed(() => endStamp.value ? fmtTime(endStamp.value) : '')
const startTime = computed(() => {
  if (!startStamp.value) return ''
  if (!endStamp.value) return fmtTime(startStamp.value)
  const start = new Date(startStamp.value), end = new Date(endStamp.value)
  const long = end.getTime() - start.getTime() >= 3600_000 || start.toDateString() !== end.toDateString()
  return long && end > start ? fmtTime(startStamp.value) : ''
})
const clockTime = computed(() => stamp.value ? new Date(stamp.value).toLocaleTimeString(locale.value, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }) : '')
const modelRows = computed(() => effectiveModelUsageRows(props.metadata?.usage, props.metadata?.usageByModel))
const usage = computed<TokenUsage | null>(() => props.metadata?.usage ?? (modelRows.value.length ? modelRows.value.reduce((sum, row) => ({
  inputTokens: sum.inputTokens + row.inputTokens,
  outputTokens: sum.outputTokens + row.outputTokens,
  cacheReadTokens: sum.cacheReadTokens + row.cacheReadTokens,
  cacheWriteTokens: sum.cacheWriteTokens + row.cacheWriteTokens,
}), { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0 }) : null))
const notReported = computed(() => t('pages.chatMessageInfo.notReported'))
const model = computed(() => props.metadata?.execution?.modelId || modelRows.value.filter(row => !row.unknown && !row.filled && row.source !== TOKEN_USAGE_SOURCE_BRIDGE).map(row => row.modelKey).join(', ') || notReported.value)
const tool = computed(() => {
  const backend = props.metadata?.execution?.backend
  return ACP_BACKENDS.find(row => row.id === backend)?.label || backend || notReported.value
})
const duration = computed(() => {
  const ms = props.metadata?.durationMs
  const sec = ms != null && Number.isFinite(ms) && ms >= 0 ? ms / 1000 : wallClockSec(props.metadata?.execution?.startedAt || props.metadata?.startedAt, props.metadata?.endedAt || props.metadata?.createdAt || props.metadata?.at)
  return sec == null ? notReported.value : ms === 0 ? '0s' : fmtTurnElapsed(sec)
})
const rows = computed(() => [
  ...(startTime.value ? [{ key: 'started', label: t('pages.chatMessageInfo.started'), value: startTime.value, mono: true }] : []),
  ...(fullTime.value || !startTime.value ? [{ key: 'time', label: t('pages.chatMessageInfo.time'), value: fullTime.value || notReported.value, mono: Boolean(fullTime.value) }] : []),
  { key: 'agent', label: 'Agent', value: props.metadata?.execution?.agentName || notReported.value, mono: false },
  { key: 'tool', label: t('pages.chatMessageInfo.tool'), value: tool.value, mono: false },
  { key: 'model', label: t('pages.chatMessageInfo.model'), value: model.value, mono: false },
  ...(props.metadata?.execution?.reasoningEffort ? [{ key: 'effort', label: t('pages.chatMessageInfo.effort'), value: props.metadata.execution.reasoningEffort, mono: false }] : []),
  { key: 'duration', label: t('pages.chatMessageInfo.duration'), value: duration.value, mono: duration.value !== notReported.value },
])
const tokenRows = computed(() => usage.value ? [
  { key: 'input', label: t('pages.executionTimeline.partInput'), value: usage.value.inputTokens },
  { key: 'output', label: t('pages.executionTimeline.partOutput'), value: usage.value.outputTokens },
  { key: 'cacheRead', label: t('pages.executionTimeline.partCacheRead'), value: usage.value.cacheReadTokens },
  { key: 'cacheWrite', label: t('pages.executionTimeline.partCacheWrite'), value: usage.value.cacheWriteTokens },
] : [])

function clearClose() { if (closeTimer) clearTimeout(closeTimer); closeTimer = undefined }
function cleanup() {
  clearClose()
  document.removeEventListener('pointerdown', outside)
  document.removeEventListener('keydown', escape)
  window.removeEventListener('resize', close)
  window.removeEventListener('scroll', scrolled, true)
}
function close() { open.value = false; pinned.value = false; cleanup(); if (closeMessageInfo === close) closeMessageInfo = undefined }
function outside(event: PointerEvent) {
  if (event.target instanceof Node && !trigger.value?.contains(event.target) && !panel.value?.contains(event.target)) close()
}
function escape(event: KeyboardEvent) { if (event.key === 'Escape') close() }
function scrolled(event: Event) { if (!(event.target instanceof Node) || !panel.value?.contains(event.target)) void place() }
async function show() {
  if (closeMessageInfo !== close) closeMessageInfo?.()
  closeMessageInfo = close
  clearClose()
  if (!open.value) {
    open.value = true
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', escape)
    window.addEventListener('resize', close)
    window.addEventListener('scroll', scrolled, true)
  }
  await place()
}
async function place() {
  await nextTick()
  if (!trigger.value || !panel.value || !open.value) return
  const box = trigger.value.getBoundingClientRect()
  if (box.bottom < 0 || box.top > innerHeight || box.right < 0 || box.left > innerWidth) { close(); return }
  const width = panel.value.offsetWidth
  const height = panel.value.scrollHeight + 2
  const above = Math.max(0, box.top - 20)
  const below = Math.max(0, innerHeight - box.bottom - 20)
  const useAbove = height <= above || (height > below && above > below)
  const maxHeight = Math.max(40, useAbove ? above : below)
  const shownHeight = Math.min(height, maxHeight)
  position.value = {
    left: `${Math.max(12, Math.min(innerWidth - width - 12, box.left))}px`,
    top: `${Math.max(12, useAbove ? box.top - shownHeight - 8 : box.bottom + 8)}px`,
    maxHeight: `${maxHeight}px`,
  }
}
function leave() {
  clearClose()
  if (!pinned.value && document.activeElement !== trigger.value) closeTimer = setTimeout(close, 120)
}
function toggle() { if (pinned.value) close(); else { pinned.value = true; void show() } }
onBeforeUnmount(close)
</script>

<template>
  <div class="chat-message-meta" data-testid="chat-message-meta">
    <ChatCopyButton v-if="copyText?.trim()" :text="copyText" />
    <button ref="trigger" type="button" class="chat-message-info" :aria-label="t('pages.chatMessageInfo.title')" :aria-expanded="open" :aria-describedby="open ? tipId : undefined" data-testid="chat-message-info" @pointerenter="event => { if (event.pointerType !== 'touch') show() }" @pointerleave="leave" @focus="show" @blur="leave" @click.stop="toggle" @keydown.esc.stop.prevent="close">
      <Icon name="info" :size="13" :interactive="false" aria-hidden="true" />
    </button>
    <slot />
    <time v-if="stamp" :datetime="stamp" :title="fullTime" class="tabular-nums" data-testid="chat-message-time">{{ clockTime }}</time>
    <Teleport to="body">
      <section v-if="open" :id="tipId" ref="panel" role="tooltip" class="chat-message-info-panel" :style="position" data-testid="chat-message-info-panel" @pointerenter="clearClose" @pointerleave="leave" @keydown.esc.stop.prevent="close">
        <strong class="chat-info-title">{{ t('pages.chatMessageInfo.title') }}</strong>
        <dl class="chat-info-rows">
          <div v-for="row in rows" :key="row.key" :data-info-row="row.key"><dt>{{ row.label }}</dt><dd :class="{ 'chat-info-mono': row.mono }">{{ row.value }}</dd></div>
        </dl>
        <div class="chat-info-tokens">
          <div class="chat-info-token-head"><strong>Tokens</strong><span v-if="usage" class="chat-info-token-total" data-testid="chat-message-token-total">{{ fmtTokenCount(tokenUsageTotal(usage)) }}</span><span v-else data-testid="chat-message-token-total">{{ notReported }}</span></div>
          <dl v-if="usage" class="chat-info-token-parts">
            <div v-for="row in tokenRows" :key="row.key" class="chat-info-token-part" :class="{ 'is-zero': row.value === 0 }" :data-token-row="row.key">
              <span class="chat-info-dot" :class="`is-${row.key}`" aria-hidden="true"></span>
              <dt>{{ row.label }}</dt>
              <dd class="chat-info-mono">{{ fmtTokenCount(row.value) }}</dd>
            </div>
          </dl>
        </div>
      </section>
    </Teleport>
  </div>
</template>

<style scoped>
.chat-message-meta { display: flex; min-height: 24px; align-items: center; gap: 2px; margin-top: 8px; color: rgb(var(--c-txt3)); font-size: var(--font-size-caption); }
.chat-message-meta > time { position: relative; top: 1px; margin-left: 6px; }
.chat-message-info { display: inline-flex; width: 24px; height: 24px; align-items: center; justify-content: center; flex-shrink: 0; border: 0; border-radius: var(--radius-6); background: transparent; color: inherit; cursor: pointer; }
.chat-message-info:hover, .chat-message-info[aria-expanded='true'] { background: rgb(var(--c-elevated)); color: rgb(var(--c-txt)); }
.chat-message-info:focus-visible { outline: 2px solid rgb(var(--c-accent) / .6); outline-offset: 2px; }
.chat-message-info-panel { position: fixed; z-index: 10010; width: min(320px, calc(100vw - 24px)); max-height: calc(100dvh - 24px); overflow: auto; border: 1px solid rgb(var(--c-line-strong)); border-radius: var(--radius-card); padding: 14px; background: rgb(var(--c-surface)); color: rgb(var(--c-txt2)); box-shadow: 0 0 0 1px rgb(var(--c-white) / .06), 0 16px 40px rgb(var(--c-black) / .6); font-size: var(--font-size-control); line-height: var(--line-height-ratio-1-4); text-align: left; }
html.light .chat-message-info-panel { border-color: rgb(var(--c-line)); box-shadow: 0 12px 36px rgb(var(--c-black) / .22); }
.chat-info-title { display: block; color: rgb(var(--c-txt)); font-size: var(--font-size-body-sm); font-weight: 600; }
.chat-info-rows { display: grid; gap: 8px; margin: 12px 0 0; }
.chat-info-rows > div { display: grid; grid-template-columns: minmax(5.5em, max-content) minmax(0, 1fr); gap: 12px; align-items: baseline; }
.chat-info-rows dt { color: rgb(var(--c-txt2)); }
html.light .chat-info-rows dt { color: rgb(var(--c-txt3)); }
.chat-info-rows dd { margin: 0; overflow-wrap: anywhere; text-align: right; color: rgb(var(--c-txt)); font-family: inherit; font-size: var(--font-size-control); font-weight: 400; }
.chat-info-mono { font-family: inherit; font-variant-numeric: tabular-nums; font-size: var(--font-size-control); font-weight: 400; }
.chat-info-tokens { margin-top: 12px; border-top: 1px solid rgb(var(--c-line-strong)); padding-top: 12px; }
html.light .chat-info-tokens { border-top-color: rgb(var(--c-line)); }
.chat-info-token-head { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; }
.chat-info-token-head strong { color: rgb(var(--c-txt)); font-size: var(--font-size-control); font-weight: 600; }
.chat-info-token-total { color: rgb(var(--c-txt)); font-family: inherit; font-variant-numeric: tabular-nums; font-size: var(--font-size-control); font-weight: 400; }
.chat-info-token-parts { display: grid; gap: 6px; margin: 10px 0 0; }
.chat-info-token-part { display: grid; grid-template-columns: 8px minmax(5.5em, max-content) minmax(0, 1fr); gap: 8px; align-items: center; }
.chat-info-token-part dt { color: var(--chat-token-label); }
html.light .chat-info-token-part dt { color: rgb(var(--c-txt2)); }
.chat-info-token-part dd { margin: 0; overflow-wrap: anywhere; text-align: right; color: rgb(var(--c-txt)); font-family: inherit; font-size: var(--font-size-control); font-weight: 400; }
.chat-info-token-part.is-zero dt, .chat-info-token-part.is-zero dd { color: var(--chat-token-zero); }
html.light .chat-info-token-part.is-zero dt, html.light .chat-info-token-part.is-zero dd { color: rgb(var(--c-txt3)); }
.chat-info-dot { width: 8px; height: 8px; border-radius: var(--radius-99); background: var(--chat-token-dot); }
.chat-info-dot.is-input { background: rgb(var(--c-accent)); }
.chat-info-dot.is-output { background: rgb(var(--c-accent-2)); }
.chat-info-dot.is-cacheRead { background: rgb(var(--c-info)); }
.chat-info-dot.is-cacheWrite { background: var(--chat-token-dot); }
html.light .chat-info-dot.is-cacheRead { background: var(--chat-cache-read-dot-light); }
html.light .chat-info-dot.is-cacheWrite { background: rgb(var(--c-line-strong)); }
@media (pointer: coarse) { .chat-message-info { width: 32px; height: 32px; } }
</style>
