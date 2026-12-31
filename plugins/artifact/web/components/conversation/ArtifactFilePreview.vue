<script setup lang="ts">
import { htmlPreviewHost } from '@plugins/conversation/web/contracts/htmlPreviewHost'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useExternalPreview } from '../../lib/conversation/useExternalPreview'
import { api } from '../../lib/api/api'
import type { ArtifactAttachment, ArtifactKind } from '@/plugins/api/shared/types'
import { attachmentKind } from '@/plugins/api/shared/attachments'
import { renderMarkdown } from '@/plugins/api/shared/markdown'
import { fileBadge, sizeLabel } from '@/plugins/api/shared/artifactBadge'
import { FileTypeIcon } from '@plugins/conversation/web/contracts/artifact-host'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import HtmlPreview from '@/components/ui/HtmlPreview.vue'

type PreviewFile = Pick<ArtifactAttachment, 'artifactId' | 'revision' | 'name' | 'caption'> &
  Partial<Pick<ArtifactAttachment, 'kind' | 'sizeBytes' | 'mimeType'>>
const props = defineProps<{ file: PreviewFile; readSession?: string; builtInOnly?: boolean }>()
const { external, component: externalComponent } = useExternalPreview(() => props.builtInOnly ? null : props.file)
const { t } = useI18n()
const state = ref<'loading' | 'ready' | 'error'>('loading')
const text = ref('')
const truncated = ref(false)
const sessionUrl = computed(() => props.readSession
  ? api.sessionArtifactUrl(props.readSession, props.file.artifactId, props.file.revision)
  : undefined)
const source = computed(() => sessionUrl.value || api.artifactRawUrl(props.file.artifactId, props.file.revision))
const download = computed(() => sessionUrl.value || api.artifactDownloadUrl(props.file.artifactId, props.file.revision))
const kind = ref<ArtifactKind>('file')
const bytes = ref<number>()
const downloadOnly = computed(() => state.value === 'ready' && kind.value === 'file')
const textKind = computed(() => ['text', 'markdown', 'json', 'yaml', 'html'].includes(kind.value))
// The raw PDF only allows `frame-ancestors 'self'`; inside the embed modal the top
// frame is the preview origin, so the PDF is framed from a same-origin blob instead.
const pdfUrl = ref('')
let generation = 0
let abort: AbortController | null = null

/** Message references only carry the name and revision. Read metadata from that exact revision. */
function previewKind(name: string, contentType: string | null): ArtifactKind {
  const mimeType = contentType?.split(';')[0]?.trim().toLowerCase()
  if (mimeType === 'application/pdf') return 'pdf'
  if (mimeType?.startsWith('text/') || mimeType === 'application/json' || mimeType === 'application/yaml') {
    // A leading comment can make plain text or Markdown look like HTML. Only render HTML files as pages.
    if (/\.(md|markdown)$/i.test(name) || mimeType === 'text/markdown') return 'markdown'
    if ((mimeType === 'text/html' || mimeType === 'text/plain') && /\.html?$/i.test(name)) return 'html'
    return 'text'
  }
  return attachmentKind({ name, mimeType })
}

function releasePdf() {
  if (pdfUrl.value) URL.revokeObjectURL(pdfUrl.value)
  pdfUrl.value = ''
}

async function load() {
  const current = ++generation
  abort?.abort()
  abort = new AbortController()
  state.value = 'loading'
  text.value = ''
  truncated.value = false
  releasePdf()
  try {
    const options = { credentials: 'include' as const, signal: abort.signal }
    kind.value = props.file.kind ?? 'file'
    bytes.value = props.file.sizeBytes
    if (!textKind.value && kind.value !== 'pdf') {
      const head = await fetch(source.value, { ...options, method: 'HEAD' })
      if (current !== generation) return
      if (!head.ok) throw new Error('file unavailable')
      if (!props.file.kind) {
        kind.value = previewKind(props.file.name, head.headers.get('Content-Type'))
      }
      if (bytes.value == null) {
        const length = head.headers.get('Content-Length')
        if (length && /^\d+$/.test(length)) bytes.value = Number(length)
      }
    }
    if (textKind.value || kind.value === 'pdf') {
      const response = await fetch(source.value, {
        ...options, method: 'GET', headers: textKind.value ? { Range: 'bytes=0-2097151' } : undefined,
      })
      if (current !== generation) return
      if (!response.ok) throw new Error('file unavailable')
      const body = await (textKind.value ? response.text() : response.blob())
      if (current !== generation) return
      if (typeof body === 'string') {
        text.value = body
        truncated.value = (bytes.value ?? 0) > 2097152
      } else {
        pdfUrl.value = URL.createObjectURL(body.type === 'application/pdf' ? body : new Blob([body], { type: 'application/pdf' }))
      }
    }
    state.value = 'ready'
  } catch {
    if (current === generation && !abort.signal.aborted) state.value = 'error'
  }
}

watch([source, external], () => {
  if (!external.value) return void load()
  generation++
  abort?.abort()
  releasePdf()
  state.value = 'loading'
}, { immediate: true })
onBeforeUnmount(() => { generation++; abort?.abort(); releasePdf() })
</script>

<template>
  <!-- Attachment and reference dialogs size to content. A canvas needs a
       definite height before it can measure its viewport. -->
  <div class="flex min-h-64 min-w-0 flex-col gap-3" :class="external ? 'h-[65dvh]' : 'h-full'" data-testid="artifact-file-preview">
    <component v-if="externalComponent" :is="externalComponent" :key="file.artifactId" :file="file" :source="source" read-only active />
    <div v-else-if="state === 'loading'" class="flex flex-1 items-center justify-center text-sm text-txt3" role="status">{{ t('pages.artifactFiles.loading') }}</div>
    <div v-else-if="state === 'error'" class="flex flex-1 flex-col items-center justify-center gap-3 py-8" role="status" data-testid="artifact-file-error">
      <p class="text-sm text-txt2">{{ t('pages.artifactFiles.unavailable') }}</p>
      <AppButton size="sm" variant="outline" @click="load">{{ t('pages.artifactFiles.retry') }}</AppButton>
    </div>
    <template v-else>
      <img v-if="kind === 'image'" :src="source" :alt="file.caption || file.name" class="max-h-[70vh] max-w-full object-contain" @error="state = 'error'">
      <video v-else-if="kind === 'video'" :key="source" :src="source" controls playsinline preload="metadata" class="max-h-[70vh] w-full" @error="state = 'error'"><a :href="download">{{ t('pages.artifactFiles.download') }}</a></video>
      <audio v-else-if="kind === 'audio'" :key="source" :src="source" controls preload="metadata" class="my-auto w-full" @error="state = 'error'"><a :href="download">{{ t('pages.artifactFiles.download') }}</a></audio>
      <iframe v-else-if="kind === 'pdf'" :key="pdfUrl" :src="pdfUrl" :title="file.name" class="min-h-[65vh] w-full flex-1 border-0" @error="state = 'error'" />
      <HtmlPreview v-else-if="kind === 'html'" :html="text" :host="htmlPreviewHost" />
      <div v-else-if="kind === 'markdown'" class="md min-w-0 overflow-auto" v-html="renderMarkdown(text)" />
      <pre v-else-if="textKind" class="min-w-0 flex-1 overflow-auto whitespace-pre-wrap break-words p-3 text-xs text-txt">{{ text }}</pre>
      <div v-else class="my-auto flex min-w-0 flex-col items-center px-2 py-5 text-center" data-testid="artifact-download-only">
        <FileTypeIcon v-bind="fileBadge({ name: file.name, kind })" class="h-[68px] w-14" />
        <h3 class="mt-5 max-w-full text-base font-semibold leading-6 text-txt [overflow-wrap:anywhere]" dir="auto">{{ file.name }}</h3>
        <p class="mt-1.5 flex flex-wrap items-center justify-center gap-x-2 text-xs leading-5 text-txt3">
          <span v-if="bytes != null">{{ sizeLabel(bytes) }}</span>
          <span v-if="bytes != null" aria-hidden="true">·</span>
          <span>{{ t('pages.reactArtifactStage.versionChip', { n: file.revision }) }}</span>
          <span aria-hidden="true">·</span>
          <span>{{ t('pages.artifactFiles.downloadOnly') }}</span>
        </p>
        <a :href="download" :download="file.name" data-testid="artifact-file-download"
          class="ui-pressable mt-6 inline-flex min-h-11 max-w-full items-center justify-center gap-2 rounded-xl bg-accent px-5 text-sm font-medium text-white transition-colors hover:bg-accent-hover focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-accent">
          <Icon name="download" :size="17" />{{ t('pages.artifactFiles.download') }}
        </a>
      </div>
      <p v-if="truncated" class="text-xs text-txt3">{{ t('pages.artifactFiles.truncated') }}</p>
    </template>
    <a v-if="!downloadOnly" :href="download" class="mt-auto inline-flex min-h-10 items-center justify-center rounded-md border border-line px-3 text-sm text-accent" data-testid="artifact-file-download">{{ t('pages.artifactFiles.download') }}</a>
  </div>
</template>
