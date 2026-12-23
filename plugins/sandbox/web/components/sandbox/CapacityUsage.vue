<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SandboxCapacity } from '@/plugins/api/transport/apiTypes'
import { createListRequestSeq } from '@/plugins/api/shared/listRequestSeq'
import { api as sandboxApi } from '../../contracts/client'

const { t } = useI18n()
const usageSeq = createListRequestSeq()
const capacity = ref<SandboxCapacity | null>(null)
const usageError = ref('')
let poll: number | undefined
const capacityRatio = computed(() => capacity.value ? capacity.value.used / Math.max(1, capacity.value.limit) : 0)

function usageBarClass(ratio: number): string {
  if (ratio >= 1) return 'bg-err'
  if (ratio >= 0.8) return 'bg-warn'
  return 'bg-accent-2'
}

function barWidth(ratio: number): string {
  return `${Math.min(100, ratio * 100)}%`
}

function failureText(cause: unknown, fallback: string): string {
  const message = cause instanceof Error ? cause.message : String((cause as { message?: string })?.message || cause || '')
  return message && message !== '[object Object]' ? message : fallback
}

async function pollUsage() {
  const seq = usageSeq.beginListRequest()
  try {
    const next = await sandboxApi.sandboxCapacity()
    if (!usageSeq.isCurrentSeq(seq)) return
    capacity.value = next
    usageError.value = ''
  } catch (cause) {
    if (!usageSeq.isCurrentSeq(seq)) return
    usageError.value = failureText(cause, t('pages.settings.usageRefreshFailed'))
  }
}

onMounted(() => {
  void pollUsage()
  poll = window.setInterval(pollUsage, 5000)
})

onBeforeUnmount(() => {
  usageSeq.beginListRequest()
  if (poll) clearInterval(poll)
})
</script>

<template>
  <div class="settings-capacity" data-testid="settings-capacity-usage">
    <div class="mb-2 flex items-baseline gap-2">
      <span id="capacity-label" class="text-sm font-medium text-txt2">{{ t('pages.settings.capacity.activeSandboxes') }}</span>
      <span class="text-base font-semibold tabular-nums text-txt" data-testid="sandbox-capacity-total">{{ capacity ? `${capacity.used} / ${capacity.limit}` : '—' }}</span>
    </div>
    <div
      class="h-1.5 overflow-hidden rounded-full bg-line"
      role="progressbar"
      aria-labelledby="capacity-label"
      :aria-valuenow="capacity ? Math.min(capacity.used, capacity.limit) : undefined"
      :aria-valuemax="capacity?.limit"
      :aria-valuetext="capacity ? `${capacity.used} / ${capacity.limit}` : undefined"
      :aria-valuemin="0"
    >
      <div class="h-full rounded-full transition-[width] duration-300 ease-out" :class="usageBarClass(capacityRatio)" :style="{ width: barWidth(capacityRatio) }" />
    </div>
    <p v-if="usageError" role="status" class="mt-2 text-xs text-err">{{ usageError }}</p>
  </div>
</template>

<style scoped>
.settings-capacity { padding-block: 16px 20px; border-bottom: 1px solid rgb(var(--c-line) / .6); }
</style>
