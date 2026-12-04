<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AgentLanguageSelect from '@/components/agent/AgentLanguageSelect.vue'
import type { Agent } from '@/lib/api/apiTypes'
import { languageOverriddenAgents } from '@/lib/workflow/agentLanguage'
import type { AgentLanguage, WFNode } from '@/lib/shared/types'

const props = defineProps<{ nodes: WFNode[]; agents: Agent[] }>()
const language = defineModel<AgentLanguage | ''>('language', { default: '' })
const { t, locale } = useI18n()
const overridden = computed(() => languageOverriddenAgents({ nodes: props.nodes, language: language.value }, props.agents))
</script>

<template>
  <div data-testid="editor-language">
    <span class="label">{{ t('common.agentLanguage.label') }}</span>
    <AgentLanguageSelect v-model="language" follow-agents class="w-48" />
    <p class="mt-1.5 text-[11px] leading-5 text-txt3">{{ t('common.agentLanguage.workflowHint') }}</p>
    <p v-if="overridden.length" role="status" class="mt-1.5 text-[11px] leading-5 text-warn" data-testid="editor-language-overridden">
      {{ t('common.agentLanguage.overridden', { agents: overridden.join(locale === 'zh-CN' ? '、' : ', ') }) }}
    </p>
  </div>
</template>
