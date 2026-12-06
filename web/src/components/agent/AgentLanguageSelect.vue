<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AppSelect from '@/components/ui/AppSelect.vue'
import { LANGUAGE_NAMES } from '@/lib/shared/locale'
import type { AgentLanguage } from '@/lib/shared/types'

/** follow-agents adds the workflow-only choice that leaves each Agent its own language. */
const props = defineProps<{ modelValue?: AgentLanguage | ''; followAgents?: boolean; disabled?: boolean; ariaLabel?: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: AgentLanguage | ''] }>()
const { t } = useI18n()

// AppSelect shows its placeholder for an empty value, so "follow" stands in for it.
const FOLLOW = 'follow'
const options = computed(() => [
  ...(props.followAgents ? [{ value: FOLLOW, label: t('common.agentLanguage.followAgents') }] : []),
  { value: 'zh-CN', label: LANGUAGE_NAMES['zh-CN'] },
  { value: 'en', label: LANGUAGE_NAMES.en },
])
const value = computed(() => props.modelValue || (props.followAgents ? FOLLOW : 'zh-CN'))

function select(next: string) {
  if (next === FOLLOW) emit('update:modelValue', '')
  else if (next === 'zh-CN' || next === 'en') emit('update:modelValue', next)
}
</script>

<template>
  <AppSelect
    :model-value="value"
    :options="options"
    :disabled="disabled"
    :aria-label="ariaLabel || t('common.agentLanguage.label')"
    size="sm"
    data-testid="agent-language-select"
    @update:model-value="select"
  />
</template>
