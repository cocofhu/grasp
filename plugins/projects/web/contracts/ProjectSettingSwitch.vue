<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import AppSwitch from '@/components/ui/AppSwitch.vue'
import Icon from '@/components/ui/Icon.vue'

defineProps<{
  icon: string
  label: string
  description: string
  testId: string
  modelValue?: boolean
  disabled: boolean
  loading: boolean
  error?: string
}>()
const emit = defineEmits<{ retry: []; 'update:modelValue': [value: boolean] }>()
const { t } = useI18n()
const hint = useId()
</script>

<template>
  <AppSkeleton v-if="loading" list :rows="1" />
  <section v-else class="flex items-center gap-3 p-4 sm:gap-4 sm:p-5">
    <span class="hidden size-10 shrink-0 place-items-center rounded-lg bg-accent/10 text-accent-2 sm:grid">
      <Icon :name="icon" :size="20" :interactive="false" />
    </span>
    <div class="min-w-0 flex-1">
      <h2 class="text-[15px] font-semibold">{{ label }}</h2>
      <p v-if="error" role="alert" class="mt-1 text-[13px] text-err">{{ error }}</p>
      <p v-else :id="hint" class="mt-1 text-[13px] leading-relaxed text-[var(--muted)]">{{ description }}</p>
    </div>
    <AppButton v-if="error" @click="emit('retry')">{{ t('common.buttons.retry') }}</AppButton>
    <AppSwitch v-else :model-value="modelValue" :disabled="disabled" :aria-label="label" :aria-describedby="hint"
      :data-testid="testId" @update:model-value="emit('update:modelValue', $event)" />
  </section>
</template>
