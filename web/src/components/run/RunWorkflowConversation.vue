<script setup lang="ts">
import { computed, provide, toRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import SoloSessionPane from '@/components/solo/SoloSessionPane.vue'
import ArtifactLoadingPane from './ArtifactLoadingPane.vue'
import { api } from '@/lib/api/api'
import { blobContentUrl } from '@/lib/api/httpCore'
import { conversationReadOnly } from '@/lib/chat/conversationPermissions'
import type { Run } from '@/lib/shared/types'
import { workflowSessionRun } from './workflowSessionContext'

const props = defineProps<{ run: Run; detailsLink?: boolean }>()
const { t } = useI18n()
const session = computed(() => props.run.workflowSession)
const readOnly = computed(() => session.value?.canWrite === false)
provide(workflowSessionRun, toRef(props, 'run'))
provide(conversationReadOnly, readOnly)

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
    <div v-if="detailsLink || readOnly" class="flex shrink-0 items-center gap-3 border-b border-line px-4 py-2">
      <span v-if="readOnly" class="text-sm text-txt2">{{ t('pages.clarify.readonly') }}</span>
      <RouterLink v-if="detailsLink" :to="{ name: 'run-detail', params: { id: run.id } }" class="ml-auto text-sm text-accent">
        {{ t('pages.runDetail.detailTitle') }}
      </RouterLink>
    </div>
    <SoloSessionPane
      v-if="session?.id"
      :key="`${session.id}:${readOnly}`"
      :session-id="session.id"
      :embedded="readOnly ? viewer : undefined"
    />
    <ArtifactLoadingPane v-else message-key="pages.runLive.loading" />
  </section>
</template>

<style scoped>
.workflow-conversation--readonly :deep(.chat-pane-composer) {
  display: none;
}
</style>
