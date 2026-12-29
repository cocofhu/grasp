<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import type { Artifact } from '@/plugins/api/shared/types'
import type { ArtifactPin, PreviewPort } from '@/plugins/api/transport/apiTypes'
import type { UnavailableSandbox } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import type { AppPreviewPickPayload } from '../../contracts/previewPickUrl'
import { artifactPanel } from '../../lib/chat/conversationPanelRegistry'

const props = defineProps<{
  sessionId: string
  shared?: boolean
  workDir?: string
  artifacts: Artifact[]
  resourcesReady?: boolean
  previewArtifact?: ArtifactPin | null
  registeredPreview?: PreviewPort | null
  sandbox?: { id: number; hasCodeServer?: boolean } | null
  sandboxUnavailable?: UnavailableSandbox
  sandboxLoading?: boolean
  sandboxPaused?: boolean
  sandboxWaking?: boolean
  sandboxLogId?: number
}>()
const emit = defineEmits<{ resume: []; pick: [payload: AppPreviewPickPayload] }>()
// The resource-only build provides its own stage when artifacts are disabled.
const stage = artifactPanel?.component ?? defineAsyncComponent(() => import('./ResourceStage.vue'))
</script>

<template>
  <component :is="stage" v-bind="props" @resume="emit('resume')" @pick="emit('pick', $event)" />
</template>
