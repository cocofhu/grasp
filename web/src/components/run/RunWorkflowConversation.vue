<script setup lang="ts">
import { computed, provide, reactive, toRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SoloSessionPane from '@/components/solo/SoloSessionPane.vue'
import type { TurnPresentation } from '@/components/solo/turnPresentation'
import Icon from '@/components/ui/Icon.vue'
import { activeNodeLabel, workflowGroups } from '@/lib/run/workflowTranscript'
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
  revision: session.value?.transcript?.agentReady ? String(session.value.transcript.visitId) : undefined,
  groups: turns => workflowGroups(props.run, turns, expanded, t),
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
          class="flex w-full min-w-0 items-center gap-2 border-b border-line/70 py-2 text-left text-sm text-txt2 hover:text-txt"
          :aria-expanded="!group.collapsed"
          :disabled="!group.rows.length"
          data-testid="workflow-visit"
          @click="expanded.set(group.id, !!group.collapsed)"
        >
          <Icon name="chevron-right" :size="14" :class="{ 'rotate-90': !group.collapsed }" aria-hidden="true" />
          <span v-if="group.busy" class="h-2 w-2 shrink-0 animate-pulse rounded-full bg-accent" />
          <Icon v-else-if="group.failed" name="alert" :size="14" class="text-err" :aria-label="t('pages.runLive.stepFailed')" />
          <Icon v-else-if="group.completed" name="check" :size="14" class="text-ok" aria-hidden="true" />
          <span class="truncate">{{ group.label }}</span>
        </button>
      </template>
    </SoloSessionPane>
    <ArtifactLoadingPane v-else message-key="pages.runLive.loading" />
  </section>
</template>

<style scoped>
.workflow-conversation--readonly :deep(.chat-pane-composer) {
  display: none;
}
</style>
