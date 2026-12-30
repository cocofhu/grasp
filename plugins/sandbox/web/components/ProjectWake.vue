<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import { api } from '../contracts/client'

const props = defineProps<{ projectId: string; label?: string }>()
const emit = defineEmits<{ recheck: [] }>()
const { t } = useI18n()
const busy = ref(false)
const failed = ref(false)
let disposed = false
onBeforeUnmount(() => { disposed = true })

async function wake() {
  if (busy.value) return
  busy.value = true
  failed.value = false
  try {
    const row = (await api.listSandboxes()).find(item => item.projectId === props.projectId && !item.cleanupPending)
    if (disposed) return
    const current = row?.status === 'stopped' ? await api.wakeSandbox(row.id) : row
    if (disposed) return
    if (!current || current.projectId !== props.projectId || current.cleanupPending || current.status !== 'running') {
      failed.value = true
      return
    }
    emit('recheck')
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex flex-wrap items-center gap-3">
    <div v-if="label" class="min-w-0 flex-1">
      <p class="text-sm font-medium leading-5 text-txt">{{ label }}</p>
      <p class="mt-0.5 text-xs leading-[18px] text-txt3">{{ t('pages.svc.sleep') }}</p>
    </div>
    <AppButton :disabled="busy" :aria-busy="busy" :class="{ 'shrink-0 !h-8 !px-3 !text-[13px]': label }" @click="wake">{{ t('pages.svc.wake') }}</AppButton>
    <span v-if="!label" class="text-sm text-muted">{{ t('pages.svc.sleep') }}</span>
    <span v-if="failed" role="alert" class="basis-full text-xs text-err">{{ t('pages.svc.wakeFailed') }}</span>
  </div>
</template>
