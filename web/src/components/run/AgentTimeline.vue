<script setup lang="ts">
/**
 * One agent reply as it happened: each thought run, tool group and message
 * run in arrival order. While the reply streams, the step being written stays
 * open. Once it stops, process folds into one elapsed line, a hairline, and
 * the last message under that line.
 */
import { computed, onBeforeUnmount, onMounted, onUpdated, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AgentPart, AgentTool, ChatMessageMetadata } from '@/lib/shared/types'
import { timelineBlocks, timelineFolds } from '@/lib/run/acpTools'
import { thoughtParagraphs } from '@/lib/run/thoughtParagraphs'
import { createStreamTextReveal } from '@/lib/run/streamTextReveal'
import { fmtTime, fmtTurnElapsed, wallClockSec } from '@/lib/shared/format'
import ChatMessageMeta from '@/components/chat/ChatMessageMeta.vue'
import ContextCommandNotice from '@/components/chat/ContextCommandNotice.vue'
import { renderChatMarkdown, renderChatMarkdownBlocks, type MarkdownBlockCache } from '@/lib/shared/markdown'
import { createStreamMarkdownPreview } from '@/lib/shared/streamMarkdownPreview'
import AgentToolGroup from './AgentToolGroup.vue'
import AgentSteerBubble from './AgentSteerBubble.vue'
import StreamMarkdown from './StreamMarkdown.vue'
import ThinkingBusyCue from './ThinkingBusyCue.vue'
import { useStepIconMotion } from './useStepIconMotion'
import Icon from '../ui/Icon.vue'

const props = withDefaults(
  defineProps<{
    parts?: AgentPart[]
    /** Older transports without ordered parts use the same renderer. */
    text?: string
    thought?: string
    tools?: AgentTool[]
    /** The reply is still streaming. */
    streaming?: boolean
    /** Bumped by the host when replayed frames land as a batch; that text is not typed out. */
    replayBatches?: number
    /** Finished on its own (thought summaries show 已完成 while streaming). */
    completed?: boolean
    interrupted?: boolean
    /** Hide thought steps (LLM 过程 preference). The elapsed line stays. */
    hideThought?: boolean
    /** Parent "expand all": open the fold unless this page has pinned it. */
    expanded?: boolean
    /** data-testid of each message bubble. */
    messageTestId?: string
    /** Messages without their own bubble (the host already draws one). */
    bare?: boolean
    /** Run whose artifact stage tool rows link to. */
    runId?: string
    /** ISO when this reply started outputting. */
    startedAt?: string
    /** ISO when this reply stopped. */
    endedAt?: string
    /** Facts recorded for this reply, shared by every conversation host. */
    metadata?: ChatMessageMetadata
    unknownModelDisplayName?: string | null
    /**
     * The host already shows one busy line (「思考中…」), so the streaming
     * thought summary drops its own 生成中… badge (observe view, before text).
     */
    quietThought?: boolean
  }>(),
  {
    parts: () => [],
    text: '',
    thought: '',
    tools: () => [],
    streaming: false,
    replayBatches: 0,
    completed: false,
    interrupted: false,
    hideThought: false,
    expanded: false,
    messageTestId: 'agent-timeline-message',
    bare: false,
    runId: undefined,
    startedAt: undefined,
    endedAt: undefined,
    quietThought: false,
  },
)

const emit = defineEmits<{ reveal: [] }>()

const { t } = useI18n()
const workId = `agent-elapsed-${useId().replace(/:/g, '')}`
const cache: MarkdownBlockCache = new Map()
const replyMetadata = computed<ChatMessageMetadata>(() => ({ ...props.metadata, startedAt: props.metadata?.startedAt || props.startedAt, endedAt: props.metadata?.endedAt || props.endedAt }))
const replyTime = computed(() => {
  const stamp = replyMetadata.value.execution?.startedAt || replyMetadata.value.createdAt || replyMetadata.value.at || replyMetadata.value.endedAt
  return stamp && Number.isFinite(Date.parse(stamp)) ? fmtTime(stamp) : undefined
})
const replyParts = computed<AgentPart[]>(() => props.parts.length ? props.parts : [
  ...(props.thought ? [{ kind: 'thought' as const, text: props.thought }] : []),
  ...props.tools.map(tool => ({ kind: 'tool' as const, ...tool })),
  ...(props.text ? [{ kind: 'message' as const, text: props.text }] : []),
])
/** Reasoning summaries open with a bold headline (`**Checking the merge rules** …`); draw it as one. */
function thoughtLines(text: string) {
  return thoughtParagraphs(text).map((para) => {
    const m = /^\*\*(.+?)\*\*\s*/.exec(para)
    if (m) return { head: m[1]!, rest: para.slice(m[0].length) }
    // A headline still streaming has no closing ** yet; it must not flash raw asterisks.
    if (/^\*\*[^*]+$/.test(para)) return { head: para.slice(2).trim(), rest: '' }
    return { head: '', rest: para }
  })
}
/**
 * Only reasoning summaries (Codex, OpenAI models) open with a headline; other agents send
 * raw reasoning, often English, whose first sentence says little. The row names the
 * thought only when the model titled it, and otherwise reads 已思考.
 */
const thoughtHead = (text: string) => thoughtLines(text)[0]?.head || ''
function thoughtBody(text: string) {
  const lines = thoughtLines(text)
  if (lines[0]?.head) lines[0] = { head: '', rest: lines[0].rest }
  return lines.filter((l) => l.head || l.rest)
}
const liveBody = ref<HTMLElement | null>(null)
const liveOverflow = ref(false)
function measureLive() {
  const el = props.streaming ? liveBody.value : null
  const next = !!el?.isConnected && el.scrollHeight > el.clientHeight + 1
  if (next !== liveOverflow.value) liveOverflow.value = next
}
onMounted(measureLive)
onUpdated(measureLive)
const liveResize = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measureLive)
watch(liveBody, (el, prev) => {
  if (prev) liveResize?.unobserve(prev)
  if (el) liveResize?.observe(el)
})
const blocks = computed(() => timelineBlocks(replyParts.value).filter((b) => !(props.hideThought && b.kind === 'thought')))

const elapsedTime = computed(() => {
  const sec = wallClockSec(props.startedAt, props.endedAt)
  if (sec == null) return ''
  const compact = fmtTurnElapsed(sec)
  return compact ? t('pages.clarify.turnElapsed', { time: compact }) : ''
})
const failedCount = computed(() => {
  let n = 0
  for (const b of blocks.value) {
    if (b.kind !== 'tools') continue
    for (const tool of b.tools) if ((tool.status || '').toLowerCase() === 'failed') n++
  }
  return n
})
/**
 * A finished turn folds into the elapsed line (#843). Failed tool calls fold
 * too; the line says how many failed, and opening it shows them expanded.
 */
const settled = computed(() => !props.streaming && timelineFolds(replyParts.value))
const statusLabel = computed(() => {
  if (!settled.value) return ''
  if (props.interrupted) return t('pages.clarify.thoughtInterrupted')
  return ''
})
const failedLabel = computed(() => (settled.value && failedCount.value ? t('pages.clarify.toolFailedCount', { n: failedCount.value }) : ''))
/** Shown in place of the time when the reply's start/end are unknown, so the line never is a bare chevron. */
const processLabel = computed(() => (elapsedTime.value ? '' : t('pages.clarify.turnProcess')))
const elapsedName = computed(() =>
  [elapsedTime.value || processLabel.value, failedLabel.value, statusLabel.value].filter(Boolean).join(' '),
)

/**
 * Settled reply: the last non-empty message sits under the elapsed rule,
 * even when tools follow it. Earlier messages stay in the fold, once.
 * Failed-tool counts still come from every tool block, including those after the reply.
 */
const tailAt = computed(() => {
  if (!settled.value) return -1
  for (let i = blocks.value.length - 1; i >= 0; i--) {
    if (blocks.value[i]?.kind === 'message') return i
  }
  return -1
})
const tailBlock = computed(() => {
  const block = blocks.value[tailAt.value]
  return block?.kind === 'message' ? block : null
})
/** A folded reply copies its final answer; an unfolded one copies every message it shows. */
const copyText = computed(() => tailBlock.value?.text.trim()
  ?? blocks.value.flatMap((block) => block.kind === 'message' && block.text.trim() ? [block.text.trim()] : []).join('\n\n'))
const workBlocks = computed(() => {
  if (!settled.value) return []
  const tail = tailBlock.value
  return blocks.value.filter((block) => block.kind !== 'steer' && block.key !== tail?.key)
})
/**
 * What the user added mid-turn is theirs, not process: it never folds away.
 * Steers keep their place around the reply. A steer before the final reply
 * sits before the process summary, while a late steer remains below it.
 */
type TextBlock = Exclude<ReturnType<typeof timelineBlocks>[number], { kind: 'tools' }>
const steerSlots = computed(() => {
  const slots = { beforeTail: [] as TextBlock[], afterTail: [] as TextBlock[] }
  if (!settled.value) return slots
  blocks.value.forEach((block, i) => {
    if (block.kind === 'steer') (tailAt.value >= 0 && i > tailAt.value ? slots.afterTail : slots.beforeTail).push(block)
  })
  return slots
})

/** null follows expand-all; a click pins this reply for the rest of the page. */
const manualOpen = ref<boolean | null>(null)
// Finished thoughts fold independently from the outer process and live steps.
const processThoughtOpen = ref<Record<number, boolean>>({})
// A renderer can be reused for another turn. Auto-open live work must never
// leave the next completed reply expanded; clicks on a settled reply stay pinned.
watch(() => props.streaming, () => {
  manualOpen.value = null
  thoughtOpen.value = {}
  processThoughtOpen.value = {}
})
watch(
  () => props.expanded,
  () => {
    manualOpen.value = null
    processThoughtOpen.value = {}
  },
)
const processOpen = computed(() => (manualOpen.value === null ? props.expanded : manualOpen.value))
function toggleProcess() {
  manualOpen.value = !processOpen.value
}
const isProcessThoughtOpen = (index: number) => processThoughtOpen.value[index] ?? props.expanded
function toggleProcessThought(index: number) {
  processThoughtOpen.value[index] = !isProcessThoughtOpen(index)
}

const liveBlocks = ref<string[]>([])
const liveThought = ref('')
const preview = createStreamMarkdownPreview<string[]>({
  render: (src) => renderChatMarkdownBlocks(src, cache),
  empty: [],
})
const unsubPreview = preview.subscribe((html) => {
  liveBlocks.value = html
  emit('reveal')
})
const syncReveal = Boolean(import.meta.env.VITEST)
let liveKey = ''
let liveKind: 'thought' | 'message' | '' = ''
const reveal = createStreamTextReveal({
  sync: syncReveal,
  onReveal: (text) => {
    if (liveKind === 'thought') {
      liveThought.value = text
      emit('reveal')
      return
    }
    preview.setText(text)
    if (syncReveal) preview.flush()
  },
})

const lastText = computed(() => {
  const b = blocks.value[blocks.value.length - 1]
  return b && (b.kind === 'thought' || b.kind === 'message') ? { key: b.key, kind: b.kind, text: b.text } : null
})
const thinkingLive = computed(() => props.streaming && lastText.value?.kind === 'thought')
const brainKey = useStepIconMotion(ref('brain'), computed(() => (thinkingLive.value ? 'thinking' : 'idle')), thinkingLive, ref(true))
watch(
  () => [lastText.value, props.streaming, props.replayBatches] as const,
  ([last, streaming, batches], prev) => {
    if (!last || (!streaming && !prev?.[1])) return
    if (last.key !== liveKey) {
      reveal.reset()
      preview.reset()
      liveKey = last.key
      liveKind = last.kind
    }
    reveal.setTarget(last.text)
    // Text already there at mount (reload / reconnect) or landing in a replay
    // batch shows at once; only live chunks animate.
    if (!streaming || !prev || batches !== prev[2]) {
      reveal.flush()
      preview.flush()
    }
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  liveResize?.disconnect()
  unsubPreview()
  reveal.stop()
  preview.reset()
})
const thoughtOpen = ref<Record<number, boolean>>({})

const openByDefault = (last: boolean) => props.expanded || (props.streaming && last)
const isOpen = (index: number, last: boolean) => thoughtOpen.value[index] ?? openByDefault(last)
// Browsers fire toggle for :open changes too; only a state that differs from the default is the user's.
function onToggle(index: number, last: boolean, e: Event) {
  const open = (e.target as HTMLDetailsElement).open
  const next = { ...thoughtOpen.value }
  if (open === openByDefault(last)) delete next[index]
  else next[index] = open
  thoughtOpen.value = next
}
</script>

<template>
  <ContextCommandNotice v-if="!streaming && metadata?.contextCommand" :command="metadata.contextCommand" />
  <div v-else class="agent-timeline flex min-w-0 flex-col" data-testid="agent-timeline">
    <template v-if="settled">
      <AgentSteerBubble
        v-for="b in steerSlots.beforeTail"
        :key="b.key"
        :text="b.text"
        :image-urls="b.imageURLs"
        :label="t('pages.clarify.steerLabel')"
      />
      <button
        type="button"
        class="agent-elapsed"
        data-testid="agent-timeline-elapsed"
        :aria-expanded="processOpen"
        :aria-controls="processOpen ? workId : undefined"
        :aria-label="elapsedName"
        @click="toggleProcess"
      >
        <span v-if="elapsedTime" class="agent-elapsed-time tabular-nums" data-testid="agent-timeline-elapsed-time">{{ elapsedTime }}</span>
        <span v-else class="agent-elapsed-time" data-testid="agent-timeline-elapsed-process">{{ processLabel }}</span>
        <Icon name="chevron-right" :size="12" class="agent-elapsed-chevron" data-testid="agent-timeline-elapsed-chevron" aria-hidden="true" />
        <span v-if="failedLabel" class="agent-elapsed-failed" data-testid="agent-timeline-elapsed-failed">{{ failedLabel }}</span>
        <span v-if="statusLabel" class="agent-elapsed-status" data-testid="agent-timeline-elapsed-status">{{ statusLabel }}</span>
      </button>
      <div v-if="processOpen && workBlocks.length" :id="workId" class="agent-elapsed-work" data-testid="agent-timeline-work">
        <template v-for="b in workBlocks" :key="b.key">
          <AgentToolGroup v-if="b.kind === 'tools'" :tools="b.tools" :expanded="expanded" :run-id="runId" />
          <details
            v-else-if="b.kind === 'thought'"
            class="agent-thought chat-meta w-full min-w-0"
            data-testid="agent-timeline-thought"
            :open="isProcessThoughtOpen(b.index)"
          >
            <summary class="agent-thought-summary" data-testid="thought-summary-state" data-state="idle" @click.prevent="toggleProcessThought(b.index)">
              <Icon name="brain" :size="16" class="agent-thought-icon" aria-hidden="true" />
              <span class="agent-thought-label" data-testid="agent-thought-label">{{ thoughtHead(b.text) || t('pages.clarify.thoughtDone') }}</span>
              <Icon name="chevron-right" :size="12" class="agent-thought-chevron" aria-hidden="true" />
            </summary>
            <div class="agent-thought-body break-words [overflow-wrap:anywhere]">
              <p v-for="(line, pi) in thoughtBody(b.text)" :key="pi"><strong v-if="line.head" class="agent-thought-head">{{ line.head }}</strong>{{ line.rest }}</p>
            </div>
          </details>
          <div v-else class="chat-prose md agent-elapsed-note min-w-0" :data-testid="messageTestId">
            <span v-html="renderChatMarkdown(b.text)" />
          </div>
        </template>
      </div>
      <hr class="agent-elapsed-rule" data-testid="agent-timeline-rule" />
      <div v-if="tailBlock" class="chat-prose md min-w-0" :data-testid="messageTestId" :title="replyTime">
        <span v-html="renderChatMarkdown(tailBlock.text)" />
      </div>
      <AgentSteerBubble
        v-for="b in steerSlots.afterTail"
        :key="b.key"
        :text="b.text"
        :image-urls="b.imageURLs"
        :label="t('pages.clarify.steerLabel')"
      />
    </template>
    <template v-else>
      <template v-for="b in blocks" :key="b.key">
        <AgentToolGroup v-if="b.kind === 'tools'" :tools="b.tools" :busy="streaming" :expanded="expanded" :run-id="runId" />
        <AgentSteerBubble
          v-else-if="b.kind === 'steer'"
          :text="b.text"
          :image-urls="b.imageURLs"
          :label="t('pages.clarify.steerLabel')"
        />
        <details
          v-else-if="b.kind === 'thought'"
          class="agent-thought chat-meta w-full min-w-0"
          data-testid="agent-timeline-thought"
          :open="isOpen(b.index, b.last)"
          @toggle="onToggle(b.index, b.last, $event)"
        >
          <summary
            class="agent-thought-summary"
            data-testid="thought-summary-state"
            :data-state="streaming && b.last && !quietThought ? 'streaming' : !streaming && interrupted ? 'interrupted' : 'idle'"
          >
            <Icon
              name="brain"
              :size="16"
              :motion-key="streaming && b.last ? brainKey : undefined"
              class="agent-thought-icon"
              :class="{ 'agent-thought-icon--live': streaming && b.last }"
              aria-hidden="true"
            />
            <ThinkingBusyCue
              v-if="streaming && b.last && !quietThought"
              :label="thoughtHead(liveThought) || t('pages.clarify.thought')"
              :lamp="false"
              data-testid="agent-thought-label"
            />
            <span v-else class="agent-thought-label" data-testid="agent-thought-label">{{
              thoughtHead(streaming && b.last ? liveThought : b.text) || (streaming && b.last ? t('pages.clarify.thought') : t('pages.clarify.thoughtDone'))
            }}</span>
            <span v-if="!streaming && interrupted" class="agent-thought-status" data-testid="agent-thought-interrupted">{{ t('pages.clarify.thoughtInterrupted') }}</span>
            <Icon name="chevron-right" :size="12" class="agent-thought-chevron" aria-hidden="true" />
          </summary>
          <div
            :ref="streaming && b.last ? (el) => { liveBody = el as HTMLElement | null } : undefined"
            class="agent-thought-body break-words [overflow-wrap:anywhere]"
            :class="{ 'agent-thought-body--live': streaming && b.last, 'is-overflowing': streaming && b.last && liveOverflow }"
          >
            <div>
              <p v-for="(line, pi) in thoughtBody(streaming && b.last ? liveThought : b.text)" :key="pi"><strong v-if="line.head" class="agent-thought-head">{{ line.head }}</strong>{{ line.rest }}</p>
            </div>
          </div>
        </details>
        <div
          v-else
          class="chat-prose md agent-live-message min-w-0"
          :data-testid="messageTestId"
          :title="replyTime"
        >
          <StreamMarkdown v-if="streaming && b.last" :blocks="liveBlocks" /><span
            v-else
            v-html="renderChatMarkdown(b.text)"
          /><slot v-if="streaming && b.last" name="caret" />
        </div>
      </template>
    </template>
    <ChatMessageMeta v-if="!streaming && (replyParts.length || metadata)" :metadata="replyMetadata" :unknown-model-display-name="unknownModelDisplayName" :copy-text="copyText"><slot name="metadata-actions" /></ChatMessageMeta>
  </div>
</template>

<style scoped>
.agent-timeline > :deep(.chat-message-meta) { opacity: 0; transition: opacity var(--dur-ui); }
.agent-timeline:hover > :deep(.chat-message-meta),
.agent-timeline > :deep(.chat-message-meta:has(:focus-visible, [aria-expanded='true'], [data-copy-state='copied'])) { opacity: 1; }
@media (hover: none) { .agent-timeline > :deep(.chat-message-meta) { opacity: 1; } }
.agent-elapsed {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-height: 24px;
  margin: 0;
  padding: 0;
  border: 0;
  background: none;
  color: rgb(var(--c-txt2));
  font: inherit;
  font-size: var(--font-size-14);
  line-height: var(--line-height-single);
  letter-spacing: 0.01em;
  cursor: pointer;
}
.agent-elapsed:hover { color: rgb(var(--c-txt)); }
.agent-elapsed-failed { color: var(--chat-error, rgb(var(--c-err))); }
.agent-elapsed:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / .45);
  outline-offset: 4px;
  border-radius: var(--radius-4);
}
.agent-elapsed-chevron {
  flex-shrink: 0;
  color: rgb(var(--c-txt2));
  transition: transform var(--dur-ui, 160ms);
}
.agent-elapsed:hover .agent-elapsed-chevron { color: rgb(var(--c-txt)); }
.agent-elapsed[aria-expanded='true'] .agent-elapsed-chevron { transform: rotate(90deg); }
.agent-elapsed-work { margin: 14px 0 2px; }
.agent-live-message { margin: 0 0 2px; }
.agent-live-message:last-child { margin-bottom: 0; }
/* A reply between process rows needs air on both sides to read as the voice, not another step.
   The edges keep their own rule: nothing above the first block, nothing under the last. */
.agent-live-message:not(:first-child),
.agent-elapsed-note:not(:first-child) { margin-top: 6px; }
.agent-live-message:not(:last-child) { margin-bottom: 6px; }
.agent-elapsed-note { margin-bottom: 2px; }
.agent-elapsed-rule {
  height: 1px;
  margin: 4px 0 8px;
  border: 0;
  background: rgb(var(--c-line));
}
/* Process rows (thoughts, tool calls) read at body size in a light ink, so they sit
   beside the reply without competing with it; the object of each step is a shade darker. */
.agent-timeline {
  --process-size: var(--font-size-14);
  --process-ink: rgb(var(--c-txt2) / .7);
  --process-target: rgb(var(--c-txt2));
}
.agent-thought { margin: 0 0 2px; color: var(--process-ink); }
.agent-thought-summary {
  display: flex;
  min-width: 0;
  height: 32px;
  min-height: 32px;
  max-height: 32px;
  align-items: center;
  gap: 10px;
  border-radius: var(--radius-6);
  padding: 0;
  cursor: pointer;
  list-style: none;
  user-select: none;
  font-size: var(--process-size);
  line-height: var(--line-height-px-32);
  transition: color var(--dur-ui);
}
.agent-thought-icon { flex: none; }
.agent-thought-icon--live { color: var(--process-target); }
.agent-thought-label { min-width: 0; flex: none; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.agent-thought-summary :deep(.thinking-busy) { flex: none; font-size: inherit; font-weight: 400; line-height: inherit; }
.agent-thought-status { flex: none; color: var(--chat-error, rgb(var(--c-err))); }
.agent-thought-summary::-webkit-details-marker { display: none; }
.agent-thought-summary::marker { content: none; }
.agent-thought-summary:hover { color: rgb(var(--c-txt)); }
.agent-thought-summary:focus-visible { outline: 2px solid rgb(var(--c-accent) / .45); outline-offset: 2px; }
.agent-thought-summary :deep(.app-icon) { flex: none; }
.agent-thought-chevron { flex-shrink: 0; width: 12px; height: 12px; color: currentColor; opacity: .7; transition: transform var(--dur-ui); }
.agent-thought[open] > .agent-thought-summary .agent-thought-chevron { transform: rotate(90deg); }
/* Live thought: a short window pinned to its newest line, so a long trace never pushes the turn away. */
.agent-thought-body--live {
  display: flex;
  max-height: 140px;
  flex-direction: column-reverse;
  overflow-y: auto;
  scrollbar-width: none;
}
.agent-thought-body--live::-webkit-scrollbar { display: none; }
.agent-thought-body--live.is-overflowing {
  -webkit-mask-image: linear-gradient(to bottom, transparent 0, rgb(var(--c-black)) 20px);
  mask-image: linear-gradient(to bottom, transparent 0, rgb(var(--c-black)) 20px);
}
.agent-thought-head { display: block; margin-bottom: 2px; color: var(--process-target); font-weight: 600; }
.agent-thought-body {
  min-width: 0;
  margin: 0 0 8px 7px;
  border-left: 1px solid rgb(var(--c-line) / .8);
  padding: 2px 6px 4px 18px;
  overflow-wrap: anywhere;
  color: var(--process-ink);
  font-size: var(--font-size-13-5);
  line-height: var(--line-height-ratio-1-6);
}
.agent-thought-body p { margin: 0 0 8px; }
.agent-thought-body p:last-child { margin-bottom: 0; }
@media (pointer: coarse) {
  .agent-elapsed { height: 20px; min-height: 20px; max-height: 20px; line-height: var(--line-height-px-20); }
  .agent-thought-summary { height: 32px; min-height: 32px; max-height: 32px; line-height: var(--line-height-px-32); }
}
@media (prefers-reduced-motion: reduce) {
  .agent-elapsed-chevron,
  .agent-thought-summary,
  .agent-thought-chevron { transition: none; }
}
</style>
