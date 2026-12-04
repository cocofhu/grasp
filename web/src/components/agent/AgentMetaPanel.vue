<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AgentStudioDraft } from '@/lib/agent/agentStudioDraft'
import AgentLanguageSelect from './AgentLanguageSelect.vue'
import AgentRuntimeBindings from './AgentRuntimeBindings.vue'
defineProps<{ draft: AgentStudioDraft; agentName: string; focusModelTick?: number }>()
const { t } = useI18n()
</script>

<template>
  <div class="scroll-area min-h-0 flex-1 overflow-auto p-4">
    <div class="max-w-3xl space-y-4">
      <AgentRuntimeBindings :key="agentName" :draft="draft" inheritance collapse-inherited />
      <section class="min-w-0 space-y-2" data-testid="agent-language">
        <h3 class="m-0 text-[13px] font-semibold text-txt">{{ t('common.agentLanguage.label') }}</h3>
        <AgentLanguageSelect v-model="draft.language" class="w-48" />
        <p class="m-0 text-[11px] leading-5 text-txt3">{{ t('common.agentLanguage.agentHint') }}</p>
      </section>
    </div>
  </div>
</template>
