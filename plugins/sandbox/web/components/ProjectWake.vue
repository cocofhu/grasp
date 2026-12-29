<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import { api } from '../contracts/client'

const props = defineProps<{ projectId: string }>()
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
    <AppButton :disabled="busy" :aria-busy="busy" @click="wake">{{ t('pages.svc.wake') }}</AppButton>
    <span class="text-sm text-muted">{{ t('pages.svc.sleep') }}</span>
    <span v-if="failed" role="alert">{{ t('pages.svc.wakeFailed') }}</span>
  </div>
</template>
