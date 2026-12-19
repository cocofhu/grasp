<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AgentCapabilities } from '@/lib/api/apiTypes'

defineProps<{ caps?: AgentCapabilities | null; compact?: boolean }>()
const { t, te } = useI18n()
</script>

<template>
  <div class="flex flex-wrap gap-1 text-[12px] leading-6 text-txt2" data-testid="capability-summary">
    <span v-if="!caps?.tools?.length" class="text-txt3">{{ t('projects.tools') }} · {{ t('projects.none') }}</span>
    <span v-for="tool in caps?.tools" :key="tool" class="chip text-txt3" :title="t(`agentCapabilities.tools.${tool}.desc`)">
      {{ te(`agentCapabilities.tools.${tool}.label`) ? t(`agentCapabilities.tools.${tool}.label`) : tool }}
    </span>
  </div>
</template>
