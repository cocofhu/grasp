<script setup lang="ts">
import type { ArtifactPreviewContext } from '@/plugins/api/artifact'
import DiagramEditor from './DiagramEditor.vue'

const props = defineProps<ArtifactPreviewContext>()
const emit = defineEmits<{ saved: [] }>()
</script>

<template>
  <!-- Keep one live editor and one read-only viewer per open file. Browsing
       history must leave the draft, undo history and any pending save intact. -->
  <KeepAlive :key="file.artifactId" :max="2">
    <DiagramEditor :key="readOnly ? 'history' : 'live'" v-bind="props" @saved="emit('saved')" />
  </KeepAlive>
</template>
