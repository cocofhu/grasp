<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'
import AgentRuntimeBindings from './AgentRuntimeBindings.vue'
defineProps<{ draft: AgentStudioDraft; agentName: string }>()
const { t } = useI18n()
</script>

<template>
  <div class="scroll-area min-h-0 flex-1 overflow-auto pb-4 pt-4 sm:pt-6">
    <AgentRuntimeBindings :key="agentName" :draft="draft" />
    <p class="mt-3 text-xs leading-5 text-txt3">{{ t('pages.agentStudio.autoModel') }}</p>
  </div>
</template>
