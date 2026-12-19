<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AppSelect from '@/components/ui/AppSelect.vue'
import { LANGUAGE_NAMES } from '@/lib/shared/locale'
import type { AgentLanguage } from '@/lib/shared/types'

const props = defineProps<{ modelValue?: AgentLanguage | ''; disabled?: boolean; ariaLabel?: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: AgentLanguage | ''] }>()
const { t } = useI18n()

const options = computed(() => [
  { value: 'zh-CN', label: LANGUAGE_NAMES['zh-CN'] },
  { value: 'en', label: LANGUAGE_NAMES.en },
])
const value = computed(() => props.modelValue || 'zh-CN')

function select(next: string) {
  if (next === 'zh-CN' || next === 'en') emit('update:modelValue', next)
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
