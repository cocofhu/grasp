<script setup lang="ts">
import { computed, provide, reactive, toRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SoloSessionPane from '@/components/solo/SoloSessionPane.vue'
import type { TurnPresentation } from '@/components/solo/turnPresentation'
import Icon from '@/components/ui/Icon.vue'
import { activeNodeLabel, workflowGroups } from '@/lib/run/workflowTranscript'
import ThoughtSummaryStatus from './ThoughtSummaryStatus.vue'
import ArtifactLoadingPane from './ArtifactLoadingPane.vue'
import { api } from '@/lib/api/api'
import { blobContentUrl } from '@/lib/api/httpCore'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import { conversationReadOnly } from '@/lib/chat/conversationPermissions'
import type { Run } from '@/lib/shared/types'
import { workflowSessionRun } from './workflowSessionContext'

const props = defineProps<{ run: Run }>()
const { t } = useI18n()
const session = computed(() => props.run.workflowSession)
const readOnly = computed(() => session.value?.canWrite === false)
const outcomeKey = computed(() => {
  switch (props.run.status) {
    case 'cancelled': return 'pages.clarify.followEndedCancelled'
    case 'failed': return 'pages.clarify.followEndedFailed'
    case 'completed': return 'pages.clarify.followEnded'
    default: return ''
  }
})
provide(workflowSessionRun, toRef(props, 'run'))
provide(conversationReadOnly, readOnly)

// The shared pane publishes session snapshots to the personal list. Match
// ListOwned here so a workflow only has its run entry, including for readers.
const personal = useSoloSessions()
watch(
  () => personal.sessions.value.find(row => row.id === session.value?.id)?.id,
  id => { if (id) personal.remove(id) },
  { immediate: true },
)

const expanded = reactive(new Map<string, boolean>())
watch(() => props.run.id, () => expanded.clear())
const presentation = computed<TurnPresentation>(() => ({
  agentLabel: activeNodeLabel(props.run),
  revision: !outcomeKey.value && session.value?.transcript?.agentReady && session.value.transcript.visitId > 0
    ? String(session.value.transcript.visitId) : undefined,
  groups: turns => workflowGroups(props.run, turns, expanded, t),
  expand: id => expanded.set(id, true),
}))

const viewer = {
  ...api,
  soloChatProtocols: [],
  modelCatalog: async () => ({}),
  listArtifacts: async () => ({ artifacts: props.run.artifacts || [] }),
  async attachment(_messageId: string, id: string, signal: AbortSignal) {
    const response = await fetch(blobContentUrl(id), { credentials: 'include', signal })
    return response.blob()
  },
}
</script>

<template>
  <section
    class="workflow-conversation flex min-h-0 min-w-0 flex-1 flex-col"
    :class="{ 'workflow-conversation--readonly': readOnly }"
    data-testid="workflow-conversation"
  >
    <p v-if="readOnly" class="shrink-0 px-4 py-2 text-sm text-txt2">{{ t('pages.clarify.readonly') }}</p>
    <SoloSessionPane
      v-if="session?.id"
      :key="`${session.id}:${readOnly}`"
      :session-id="session.id"
      :embedded="readOnly ? viewer : undefined"
      :presentation="presentation"
    >
      <template #turn-group="{ group }">
        <button
          type="button"
          class="workflow-visit chat-thought-summary text-left"
          :class="{ 'workflow-visit--busy': group.busy }"
          :aria-expanded="!group.collapsed"
          :disabled="!group.rows.length"
          data-testid="workflow-visit"
          @click="expanded.set(group.id, !!group.collapsed)"
        >
          <ThoughtSummaryStatus
            v-if="group.busy || group.completed || group.failed"
            :title="group.label"
            :busy="group.busy"
            :busy-label="group.detail"
            :completed="group.completed"
            :done-label="group.detail"
            :interrupted="group.failed"
            :interrupted-label="t('pages.runLive.stepFailed')"
          />
          <template v-else>
            <Icon name="history-back" :size="12" aria-hidden="true" />
            <span class="truncate">{{ group.label }}</span>
          </template>
          <Icon
            name="chevron-down"
            :size="12"
            :interactive="false"
            class="chat-thought-chevron"
            :class="{ 'rotate-180': !group.collapsed }"
            aria-hidden="true"
          />
        </button>
      </template>
    </SoloSessionPane>
    <p v-else-if="outcomeKey" role="status" class="m-auto px-6 py-8 text-center text-sm text-txt2">
      {{ t(outcomeKey) }}
    </p>
    <ArtifactLoadingPane v-else message-key="pages.runLive.loading" />
  </section>
</template>

<style scoped>
.workflow-conversation--readonly :deep(.chat-pane-composer) {
  display: none;
}
/* Keep consecutive visit summaries on the same rhythm as Solo tool rows.
   Expanded messages retain the pane's normal paragraph spacing. */
.workflow-visit.chat-thought-summary {
  position: relative;
  width: fit-content;
  max-width: 100%;
  height: auto;
  max-height: none;
  min-height: 34px;
  margin-inline: -6px;
  padding: 5px 6px;
  gap: 8px;
  border-radius: 7px;
  color: rgb(var(--c-txt2));
}
.workflow-visit + .workflow-visit { margin-top: 0; }
.workflow-visit:has(+ .workflow-visit) { margin-bottom: 0; }
.workflow-visit + .workflow-visit::before {
  content: '';
  position: absolute;
  inset-inline-start: 13px;
  top: calc(-50% + 10px);
  height: calc(100% - 20px);
  width: 1px;
  background: rgb(var(--c-line));
}
.workflow-visit :deep(.thought-summary-icon) { width: 15px; height: 15px; }
.workflow-visit :deep(.thought-summary-status) { gap: 8px; font-size: 13px; }
.workflow-visit :deep(.thought-summary-title) {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.workflow-visit :deep(.thought-summary-badge) {
  margin-left: 0;
  padding-left: 0;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.workflow-visit :deep([data-state="done"] .thought-summary-badge) { opacity: .78; }
.workflow-visit--busy :deep(.thought-summary-title),
.workflow-visit[aria-expanded="true"] :deep(.thought-summary-title) { color: rgb(var(--c-txt)); }
.workflow-visit--busy :deep(.thought-summary-title) { font-weight: 600; }
.workflow-visit:disabled { cursor: default; }
.workflow-visit:disabled .chat-thought-chevron { visibility: hidden; }
@container chat-pane (max-width: 480px) {
  .workflow-visit.chat-thought-summary { min-height: 40px; }
}
</style>
