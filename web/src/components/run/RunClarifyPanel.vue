<script setup lang="ts">
import type { RestoreUnsent } from '@/lib/inbox/clarifyVisitEnded'
import type { ReferenceInput } from '@/lib/api/apiTypes'
import { takeoverTask } from '@/lib/run/takeoverTimeline'
import { findGraphNode, isPreviewNode } from '@/lib/shared/clarifyInteractive'
/**
 * Run 详情「澄清」面板壳：OpenDesign 产物舞台 + ReAct 聊天。
 */
import { computed, ref } from 'vue'
import { useConversationToolbarRunName } from '@/lib/inbox/conversationToolbarTitle'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import StatusPill from '@/components/ui/StatusPill.vue'
import ClarifyChat, { type ClarifyHandoff } from '@/components/run/ClarifyChat.vue'
import ReviewShell from '@/components/run/ReviewShell.vue'
import ReactArtifactStage from '@/components/run/ReactArtifactStage.vue'
import ReactConnectingState from '@/components/run/ReactConnectingState.vue'
import { addClarifyAnnotation } from '@/lib/inbox/useClarifyDraft'
import { useToast } from '@/lib/composables/useToast'
import { previewPickAnnotation, type AppPreviewPickPayload } from '@/lib/shared/previewPickUrl'
import { useRunLiveCardHost } from '@/lib/run/runLiveCards'
import type {
  ClarifyImage,
  ClarifyTurn,
  NodeRunStatus,
  ReactAnnotation,
  Run,
} from '@/lib/shared/types'

const props = defineProps<{
  sandboxFailed: boolean
  nodeLabel: string
  nodeId: string
  nodeError?: string | null
  clarify: {
    nodeId: string
    iteration?: number
    turns: ClarifyTurn[]
    done: boolean
    previewArtifact?: string
    takeover?: boolean
    task?: string
    currentConfigurationId?: string
    currentModelId?: string
    currentModelSet?: boolean
    reasoningEffort?: string
    serviceTier?: string
    serviceTiers?: string[]
    modelNotice?: string
  } | null
  runId: string
  run?: Run | null
  mobile?: boolean
  draft: string
  attachments: ClarifyImage[]
  inputActive: boolean
  selStatus?: NodeRunStatus | string | null
  /** Rejected「确认并流转」reason, surfaced so the chat can release its spinner. */
  confirmError?: string | null
  confirmCanAbort?: boolean
  /**
   * Host three-state for the boot gate. Absent targetAuto means the next
   * process is still unknown; false means it is already not automatic.
   */
  handoff?: ClarifyHandoff | null
}>()

const emit = defineEmits<{
  'update:draft': [v: string]
  'update:attachments': [v: ClarifyImage[]]
  send: [text: string, images: ClarifyImage[], annotations: ReactAnnotation[], clientMessageId?: string, references?: ReferenceInput[]]
  'retry-last': []
  finish: []
  'finish-abort': []
  cancel: []
  'queue-remove': [itemId: string | undefined, index: number]
  'queue-steer': [itemId: string, index: number]
  'queue-reorder': [itemIds: string[]]
}>()

const annotations = defineModel<ReactAnnotation[]>('annotations', { default: () => [] })

const { t } = useI18n()
const toast = useToast()
useRunLiveCardHost(() => props.runId, () => props.clarify?.nodeId || props.nodeId)

const reviewShellRef = ref<{
  playConfirmCeremony?: () => Promise<void>
} | null>(null)

const reviewChatRef = ref<{
  applyRequestRejected?: (frame: any) => void
  discardLastQueued?: (clientMessageId?: string) => void
  releaseConfirmPending?: () => void
  restoreUnsentQueued?: RestoreUnsent
  isSessionBusy?: () => boolean
  isChatReady?: () => boolean
  playConfirmCeremony?: () => Promise<void>
} | null>(null)

const conversationRunName = useConversationToolbarRunName(() => ({
  run: props.run,
  fallback: { runId: props.runId, runTitle: props.run?.title, workflowName: props.run?.workflowName },
}))
const artifacts = computed(() => props.run?.artifacts || [])
const previewArtifact = computed(() => props.clarify?.previewArtifact || '')
const graphNode = computed(() => findGraphNode(props.run?.nodes, props.nodeId) || null)
const agentName = computed(() => String(graphNode.value?.config?.agent_profile || '').trim())
// set_preview defaults to off; ReactArtifactStage silently probes previews and upgrades to app when registered.
const remoteKind = computed(() => (isPreviewNode(graphNode.value) ? 'off' : 'sandbox'))

function onRemotePick(payload: AppPreviewPickPayload) {
  if (!props.inputActive) return
  const result = addClarifyAnnotation(props.runId, props.nodeId, previewPickAnnotation(payload))
  if (result === 'duplicate') toast.warn(t('pages.reviewComposer.alreadyAdded'))
}

defineExpose({
  applyRequestRejected: (frame: any) => reviewChatRef.value?.applyRequestRejected?.(frame),
  discardLastQueued: (clientMessageId?: string) => reviewChatRef.value?.discardLastQueued?.(clientMessageId),
  releaseConfirmPending: () => reviewChatRef.value?.releaseConfirmPending?.(),
  restoreUnsentQueued: (...args: Parameters<RestoreUnsent>) =>
    reviewChatRef.value?.restoreUnsentQueued?.(...args),
  isSessionBusy: () => !!reviewChatRef.value?.isSessionBusy?.(),
  isChatReady: () => !!reviewChatRef.value?.isChatReady?.(),
  playConfirmCeremony: async () => {
    // Overlay mounts on ReviewShell. ClarifyChat inject misses slotted provide, so
    // preferring chat no-ops and never reaches the host (plan g1.1 / g1.2).
    // Mark chat cycle first (confirmFlowPlayedForDone), then play the real host.
    void reviewChatRef.value?.playConfirmCeremony?.()
    if (reviewShellRef.value?.playConfirmCeremony) {
      await reviewShellRef.value.playConfirmCeremony()
      return
    }
    await reviewChatRef.value?.playConfirmCeremony?.()
  },
})
</script>

<template>
  <div v-if="sandboxFailed" class="scroll-area flex h-full flex-col overflow-y-auto p-4">
    <div class="mb-3 flex items-center gap-2.5">
      <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-n-clarify/15 text-n-clarify">
        <Icon name="chat" :size="16" />
      </div>
      <div class="min-w-0 flex-1">
        <div class="text-[14px] font-semibold text-txt [overflow-wrap:anywhere]">{{ nodeLabel }}</div>
        <div class="text-[11px] text-txt3 [overflow-wrap:anywhere]">{{ t('pages.runDetail.clarifyFailed.subtitle', { id: nodeId }) }}</div>
      </div>
      <StatusPill status="failed" />
    </div>
    <div class="rounded-lg mb-3 border border-err/40 bg-err/5 p-3.5">
      <div class="mb-2 flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wide text-err">
        <Icon name="alert" :size="14" />
        {{ t('pages.runDetail.clarifyFailed.errorTitle') }}
      </div>
      <pre class="min-w-0 max-w-full overflow-x-auto whitespace-pre font-mono text-[11px] leading-relaxed text-txt2">{{ nodeError }}</pre>
    </div>
    <p class="text-[11px] text-txt3">{{ t('pages.runDetail.clarifyFailed.hint') }}</p>
  </div>
  <ReviewShell
    run-diagnostics
    :scope-key="`run-clarify:${runId}:${clarify?.nodeId || nodeId}:${clarify?.iteration ?? 1}`"
    :run-id="runId"
    :run-name="conversationRunName"
    v-else
    ref="reviewShellRef"
    class="h-full min-h-0"
    split-drawer
    remember-artifact-panel
  >
    <template #stage>
      <ReactConnectingState v-if="!clarify" mode="stage" hide-home-tab />
      <ReactArtifactStage
        v-else
        editable
        :artifacts="artifacts"
        :preview-artifact="previewArtifact"
        :run-id="runId"
        :run="run || undefined"
        :node-id="nodeId"
        :node="graphNode"
        :annotatable="inputActive"
        :remote-kind="remoteKind"
        @pick="onRemotePick"
      />
    </template>
    <template #sidebar>
      <ReactConnectingState v-if="!clarify" />
      <ClarifyChat
        v-else
        ref="reviewChatRef"
        :run-id="runId"
        :node-id="clarify.nodeId"
        :iteration="clarify.iteration ?? 1"
        :show-workspace-changes="!!run?.repos?.length"
        :draft="draft"
        :attachments="attachments"
        :turns="clarify.turns ?? []"
        :done="clarify.done"
        :node-task="takeoverTask(clarify)"
        :active="inputActive"
        :model-switch="!!agentName"
        :agent-name="agentName"
        :current-configuration-id="clarify?.currentConfigurationId"
        :current-model-id="clarify?.currentModelId"
        :current-model-set="clarify?.currentModelSet"
        :reasoning-effort="clarify?.reasoningEffort"
        :service-tier="clarify?.serviceTier"
        :service-tiers="clarify?.serviceTiers"
        :model-notice="clarify?.modelNotice"
        :confirm-error="confirmError"
        :confirm-can-abort="confirmCanAbort"
        :handoff="handoff ?? null"
        annotate-enabled
        v-model:annotations="annotations"
        @update:draft="emit('update:draft', $event)"
        @update:attachments="emit('update:attachments', $event)"
        @send="(text: string, images: ClarifyImage[], anns: ReactAnnotation[], clientMessageId?: string, references?: ReferenceInput[]) => emit('send', text, images, anns, clientMessageId, ...(references?.length ? [references] : []))"
        @retry-last="emit('retry-last')"
        @finish="emit('finish')"
        @finish-abort="emit('finish-abort')"
        @cancel="emit('cancel')"
        @queue-remove="(itemId, index) => emit('queue-remove', itemId, index)"
        @queue-steer="(itemId, index) => emit('queue-steer', itemId, index)"
        @queue-reorder="(itemIds) => emit('queue-reorder', itemIds)"
      />
    </template>
  </ReviewShell>
</template>
