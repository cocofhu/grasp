<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { downloadZip } from '@/lib/agent/agentIO'
import { api } from '@/lib/api/api'
import type { DiagnosticPreview } from '@/lib/api/clients/diagnosticsClient'
import { useToast } from '@/lib/composables/useToast'

const props = defineProps<{
  open: boolean
  owner: 'solo' | 'run'
  ownerId: string
  sandboxId?: number
  sandboxKind?: string
  live?: boolean
}>()
const emit = defineEmits<{ close: [] }>()
const { t, locale } = useI18n()
const toast = useToast()
const key = 'pages.solo.sandboxInfo.traceExport'

const preview = ref<DiagnosticPreview>()
const previewFailed = ref(false)
const includeContent = ref(false)
const packing = ref(false)
const error = ref<'busy' | 'generic'>()
let downloadController: AbortController | undefined

const snapshotLive = computed(() => preview.value ? preview.value.mode === 'live' : props.live)
const runKey = 'pages.runDetail.diagnostics'
const isRun = computed(() => props.owner === 'run')
const testPrefix = computed(() => `${props.owner}-trace-export`)
const identity = computed(() => isRun.value ? props.ownerId : props.sandboxId
  ? t(`${key}.sandbox`, { id: props.sandboxId })
  : t(`${key}.session`, { id: props.ownerId.slice(0, 8) }))
const platformSources = {
  server: ['server.log'],
  gateway: ['gateway.events'],
  sandbox: ['sandbox.runtime_log', 'sandbox.container_log'],
  lifecycle: ['platform.trace'],
}
const platformDescription = computed(() => {
  const available = Object.entries(platformSources).filter(([, ids]) => !preview.value ||
    preview.value.sources.some(source => ids.includes(source.id) && source.status !== 'not_supported'))
  return new Intl.ListFormat(locale.value).format(available.map(([name]) => t(`${key}.sources.${name}`)))
})
const rows = [
  { name: 'session', icon: 'run-live' },
  { name: 'platform', icon: 'server' },
  { name: 'summary', icon: 'doc' },
] as const

watch([() => props.open, () => props.ownerId], async ([open, id], _old, onCleanup) => {
  if (!open) return
  preview.value = undefined
  previewFailed.value = false
  includeContent.value = false
  error.value = undefined
  const controller = new AbortController()
  onCleanup(() => {
    controller.abort()
    cancelDownload()
  })
  try {
    const previewOwner = isRun.value ? api.previewRunDiagnostics : api.previewSoloDiagnostics
    const result = await previewOwner(id, controller.signal)
    if (!controller.signal.aborted) preview.value = result
  } catch {
    if (!controller.signal.aborted) previewFailed.value = true
  }
}, { immediate: true })

function cancelDownload() {
  downloadController?.abort()
  downloadController = undefined
  packing.value = false
}

function cancel() {
  if (packing.value) cancelDownload()
  else emit('close')
}

async function download() {
  if (packing.value) return
  const controller = new AbortController()
  downloadController = controller
  error.value = undefined
  packing.value = true
  try {
    const exportOwner = isRun.value ? api.exportRunDiagnostics : api.exportSoloDiagnostics
    const result = await exportOwner(props.ownerId, { content: includeContent.value, signal: controller.signal })
    if (controller.signal.aborted) return
    downloadZip(result.blob, result.filename)
    toast.success(t(`${key}.done`))
    emit('close')
  } catch (err) {
    if (!controller.signal.aborted) {
      error.value = (err as { code?: string })?.code === 'diagnostics_busy' ? 'busy' : 'generic'
    }
  } finally {
    if (downloadController === controller) {
      downloadController = undefined
      packing.value = false
    }
  }
}

onBeforeUnmount(cancelDownload)
</script>

<template>
  <AppModal
    :open="open"
    :width="520"
    :close-label="t('common.buttons.close')"
    :close-on-backdrop="!packing"
    close-on-esc
    trap-focus
    @close="cancel"
  >
    <template #header>
      <div class="min-w-0 text-txt">
        <h2 class="text-[17px] font-semibold text-txt">{{ t(isRun ? `${runKey}.title` : `${key}.title`) }}</h2>
        <p class="truncate text-xs text-txt3">{{ [identity, sandboxKind].filter(Boolean).join(' · ') }}</p>
      </div>
    </template>

    <div class="space-y-3 text-sm" :data-testid="`${testPrefix}-dialog`">
      <div class="rounded-lg border border-line bg-elevated/60 px-3.5 py-3">
        <p class="font-semibold text-txt">{{ t(isRun ? `${runKey}.scope` : `${key}.scope.title`) }}</p>
        <p class="mt-1 text-txt2">{{ t(isRun ? `${runKey}.snapshot` : `${key}.scope.${snapshotLive ? 'live' : 'archived'}`) }}</p>
        <p v-if="preview?.gaps || previewFailed" class="mt-2 text-xs text-txt2" role="status" :data-testid="`${testPrefix}-gaps`">
          {{ t(`${key}.scope.${previewFailed ? 'previewFailed' : 'gaps'}`) }}
        </p>
      </div>

      <dl class="divide-y divide-line">
        <div v-for="row in rows" :key="row.name" class="grid grid-cols-[20px_minmax(0,1fr)] gap-x-3 py-2.5">
          <Icon :name="row.icon" :size="17" :interactive="false" class="row-span-2 self-center text-txt3" aria-hidden="true" />
          <dt class="font-semibold text-txt">{{ t(isRun && row.name === 'session' ? `${runKey}.nodes` : `${key}.rows.${row.name}.label`) }}</dt>
          <dd class="mt-0.5 text-txt2">{{ isRun ? t(`${runKey}.rows.${row.name}`) : row.name === 'platform' ? (platformDescription || t(`${key}.rows.platform.empty`)) : t(`${key}.rows.${row.name}.desc`) }}</dd>
        </div>
      </dl>

      <label class="flex items-start gap-2.5 text-txt">
        <input v-model="includeContent" type="checkbox" class="mt-0.5 size-4 shrink-0 accent-accent" :disabled="packing" :data-testid="`${testPrefix}-include-content`">
        {{ t(`${key}.includeContent`) }}
      </label>
      <p v-if="error" class="text-sm text-err" role="alert" :data-testid="`${testPrefix}-error`">{{ t(`${key}.errors.${error}`) }}</p>
    </div>

    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-between gap-x-3 gap-y-2">
        <p class="flex items-center gap-1.5 text-xs text-txt3">
          <Icon name="lock" :size="15" :interactive="false" aria-hidden="true" />
          {{ t(`${key}.redaction`) }}
        </p>
        <div class="ml-auto flex gap-1.5">
          <AppButton variant="ghost" :data-testid="`${testPrefix}-cancel`" @click="cancel">{{ t('common.buttons.cancel') }}</AppButton>
          <AppButton variant="primary" :glow="false" icon="download" :loading="packing" :data-testid="`${testPrefix}-download`" @click="download">
            {{ t(`${key}.${packing ? 'packing' : error ? 'retry' : 'download'}`) }}
          </AppButton>
        </div>
      </div>
    </template>
  </AppModal>
</template>
