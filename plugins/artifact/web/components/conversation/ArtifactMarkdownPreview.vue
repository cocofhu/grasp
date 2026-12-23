<script setup lang="ts">
import { renderMarkdown } from '@/plugins/api/shared/markdown'

defineProps<{ content: string }>()
</script>

<template>
  <div v-html="renderMarkdown(content)" />
</template>
