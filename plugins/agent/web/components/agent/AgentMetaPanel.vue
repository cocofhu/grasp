<script setup lang="ts">
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'
import AgentRuntimeBindings from './AgentRuntimeBindings.vue'
defineProps<{ draft: AgentStudioDraft; agentName: string }>()
</script>

<template>
  <div class="scroll-area min-h-0 flex-1 overflow-auto pb-4 pt-4 sm:pt-6">
    <AgentRuntimeBindings :key="agentName" :draft="draft" />
  </div>
</template>
