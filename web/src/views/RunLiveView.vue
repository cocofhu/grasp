<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import RunWorkflowConversation from '@/components/run/RunWorkflowConversation.vue'
import ArtifactLoadingPane from '@/components/run/ArtifactLoadingPane.vue'
import AppInlineError from '@/components/ui/AppInlineError.vue'
import { useRunLive } from '@/lib/run/useRunLive'

const route = useRoute()
const { t } = useI18n()
const runId = computed(() => String(route.params.id || ''))
const { run, loadError, reload } = useRunLive(runId)
</script>

<template>
  <div class="flex h-full min-h-0 flex-col" data-testid="run-live-view">
    <div class="flex min-h-0 flex-1 flex-col overflow-hidden bg-surface" data-testid="run-live-detail" :data-run-id="runId">
      <AppInlineError v-if="loadError" :title="t('pages.runLive.loadFailed')" :message="''" retry-testid="run-live-retry" @retry="reload" />
      <RunWorkflowConversation v-else-if="run?.workflowSession" :key="run.id" :run="run" details-link />
      <ArtifactLoadingPane v-else message-key="pages.runLive.loading" />
    </div>
  </div>
</template>
