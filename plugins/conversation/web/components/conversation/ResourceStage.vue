<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PreviewPort } from '@/plugins/api/transport/apiTypes'
import { useDesktopImage } from '@plugins/sandbox/web/contracts/useDesktopImage'
import type { UnavailableSandbox } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import type { AppPreviewPickPayload } from '../../contracts/previewPickUrl'
import { registerStageLinks } from '../../lib/conversation/stageLinks'
import AppPreviewPanel from './AppPreviewPanel.vue'
import SandboxStageSurface from '@plugins/sandbox/web/contracts/SandboxStageSurface.vue'
import SandboxPausedPlaceholder from '@plugins/sandbox/web/contracts/SandboxPausedPlaceholder.vue'
import ResourceCardIllustration from './ResourceCardIllustration.vue'
import Icon from '@/components/ui/Icon.vue'

defineOptions({ inheritAttrs: false })
const props = defineProps<{
  sessionId: string
  shared?: boolean
  workDir?: string
  registeredPreview?: PreviewPort | null
  sandbox?: { id: number; hasCodeServer?: boolean } | null
  sandboxUnavailable?: UnavailableSandbox
  sandboxLoading?: boolean
  sandboxPaused?: boolean
  sandboxWaking?: boolean
  sandboxLogId?: number
}>()
const emit = defineEmits<{ resume: []; pick: [payload: AppPreviewPickPayload] }>()
const { t } = useI18n()
const { desktopImage, panel: NovncPreviewPanel } = useDesktopImage(() => props.sandbox?.id)
const browser = computed(() => desktopImage.value ? 'computer' : 'browser')
const labels = {
  ide: 'pages.sandboxStage.fixedIdeTitle',
  terminal: 'pages.sandboxStage.fixedTerminalTitle',
  browser: 'pages.sandboxStage.fixedBrowserTitle',
  computer: 'pages.sandboxStage.fixedComputerTitle',
  app: 'pages.sandboxStage.appCardTitle',
  log: 'pages.sandboxStage.fixedLogTitle',
} as const
type Resource = keyof typeof labels
const resources = computed<Resource[]>(() => {
  const cards: Resource[] = ['ide', 'terminal']
  if (NovncPreviewPanel) cards.push(browser.value)
  if (props.registeredPreview) cards.push('app')
  cards.push('log')
  return cards
})
const active = ref<Resource | null>(null)
const opened = ref(new Set<Resource>())
const request = ref<{ url: string; seq: number } | null>(null)
let sequence = 0
function open(id: Resource) {
  opened.value.add(id)
  active.value = id
}
function close(id: Resource) {
  opened.value.delete(id)
  if (active.value === id) active.value = null
  if (id === 'browser' || id === 'computer') request.value = null
}
watch(resources, available => {
  for (const id of opened.value) {
    if (available.includes(id)) continue
    if (id === active.value && (id === 'browser' || id === 'computer')) open(browser.value)
    close(id)
  }
})
watch(() => props.sessionId, (sessionId, _, onCleanup) => {
  active.value = null
  opened.value.clear()
  request.value = null
  if (!sessionId) return
  onCleanup(registerStageLinks(sessionId, {
    hasArtifact: () => false,
    openArtifact: () => {},
    canOpenPreview: () => !!props.registeredPreview || (!!NovncPreviewPanel && (!!props.sandbox?.id || !!props.sandboxLoading)),
    openPreview() {
      if (props.registeredPreview) open('app')
      else if (NovncPreviewPanel) open(browser.value)
    },
    openUrl(url) {
      if (!NovncPreviewPanel || (!props.sandbox?.id && !props.sandboxLoading)) return false
      open(browser.value)
      request.value = { url, seq: ++sequence }
      return true
    },
  }))
}, { immediate: true })
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col" data-testid="conversation-resource-stage">
    <nav v-if="opened.size" class="flex shrink-0 items-center gap-2 overflow-x-auto border-b border-line p-2 text-xs">
      <button type="button" :aria-pressed="!active" @click="active = null">{{ t('pages.conversationWorkspace.resources') }}</button>
      <div v-for="id in opened" :key="id" class="flex items-center gap-1 whitespace-nowrap rounded border border-line p-1" :class="{ 'text-accent': active === id }">
        <button type="button" :aria-pressed="active === id" @click="open(id)">{{ t(labels[id]) }}</button>
        <button type="button" :aria-label="t('common.buttons.close') + ' ' + t(labels[id])" @click="close(id)"><Icon name="close" :size="14" /></button>
      </div>
    </nav>
    <div v-if="!active" class="grid grid-cols-2 gap-3 overflow-auto p-3">
      <button v-for="id in resources" :key="id" class="rounded-lg border border-line p-3 text-sm hover:bg-elevated"
        type="button" :data-testid="'resource-card-' + id" @click="open(id)">
        <ResourceCardIllustration :kind="id" class="mx-auto" />
        {{ t(labels[id]) }}
      </button>
    </div>
    <div v-for="id in opened" v-show="active === id" :key="sessionId + ':' + id" class="flex min-h-0 flex-1 flex-col">
      <AppPreviewPanel v-if="id === 'app'" :session-id="sessionId" :shared="shared" :registered-preview="registeredPreview"
        :resident-sandbox-id="sandbox?.id" :sandbox-unavailable="sandboxUnavailable"
        :sandbox-paused="sandboxPaused" :sandbox-waking="sandboxWaking" fill
        @resume="emit('resume')" @pick="emit('pick', $event)" />
      <SandboxPausedPlaceholder v-else-if="id !== 'log' && sandboxPaused" :waking="sandboxWaking" @resume="emit('resume')" />
      <template v-else-if="id === 'browser' || id === 'computer'">
        <NovncPreviewPanel v-if="sandbox?.id" :key="sandbox.id" :sandbox-id="sandbox.id" console fill :computer="id === 'computer'"
          :open-request="request" @open-sent="request = null" />
        <p v-else class="m-auto text-sm text-txt3">{{ sandboxLoading ? t('pages.appPreview.loading') : t('pages.sandboxStage.novncMissing') }}</p>
      </template>
      <SandboxStageSurface v-else :kind="id" :work-dir="workDir" :sandbox="sandbox" :sandbox-id="sandboxLogId" :session-id="sessionId"
        :sandbox-unavailable="sandboxUnavailable" :loading="sandboxLoading" :active="active === id" class="min-h-0 flex-1" />
    </div>
  </div>
</template>
