<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import type { Artifact } from '@/plugins/api/shared/types'
import type { ArtifactPin, PreviewPort } from '@/plugins/api/transport/apiTypes'
import { artifactPanel } from '../../lib/chat/conversationPanelRegistry'

const props = defineProps<{
  sessionId: string
  workDir?: string
  artifacts: Artifact[]
  previewArtifact?: ArtifactPin | null
  registeredPreview?: PreviewPort | null
  sandbox?: { id: number; hasCodeServer?: boolean } | null
  sandboxLoading?: boolean
  sandboxPaused?: boolean
  sandboxWaking?: boolean
  sandboxLogId?: number
}>()
const emit = defineEmits<{ resume: [] }>()
// A registered panel keeps its tabs mounted as the two drawer modes switch.
const stage = artifactPanel?.component ?? defineAsyncComponent(() => import('./ResourceStage.vue'))
</script>

<template>
  <component :is="stage" v-bind="props" @resume="emit('resume')" />
</template>
