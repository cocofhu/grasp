<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import type { ArtifactPreviewContext } from '@/plugins/api/artifact'
import { req } from '@/plugins/api/transport/httpCore'
import { mountCanvas } from './Canvas'
import { loadScene, limit } from './scene'

const props = defineProps<ArtifactPreviewContext>()
const emit = defineEmits<{ saved: [] }>()
const { t, locale } = useI18n()
const host = ref<HTMLElement>()
const base = ref(0)
const dirty = ref(false)
const saving = ref(false)
const notice = ref<'failed' | 'conflict' | 'large'>()
const state = ref<'loading' | 'ready' | 'error'>('loading')
let canvas: ReturnType<typeof mountCanvas> | undefined
let pending: AbortController | undefined
let edits = 0
let discardThrough: number | undefined

function dispose() {
  pending?.abort()
  canvas?.dispose()
  canvas = undefined
}
onBeforeUnmount(dispose)

async function open() {
  dispose()
  const controller = new AbortController()
  pending = controller
  const { file, source, readOnly } = props
  state.value = 'loading'
  notice.value = undefined
  discardThrough = undefined
  dirty.value = false
  try {
    if ((file.sizeBytes ?? 0) > limit) throw new Error('Diagram too large')
    const scene = await loadScene(source, controller.signal)
    if (controller.signal.aborted || !host.value) return
    base.value = file.revision
    canvas = mountCanvas(host.value, scene, readOnly, locale.value, () => {
      edits++
      dirty.value = true
    }, () => { state.value = 'error' })
    state.value = 'ready'
  } catch {
    if (!controller.signal.aborted) state.value = 'error'
  }
}

watch([() => props.source, () => props.readOnly], ([, readOnly], previous) => {
  if (previous.length && readOnly === previous[1] && !readOnly) {
    if (props.file.revision <= base.value) return
    if (saving.value) return
    if (dirty.value && discardThrough !== edits) {
      notice.value = 'conflict'
      return
    }
  }
  void open()
}, { immediate: true })

async function save() {
  if (!canvas || !dirty.value || props.readOnly || !props.sessionId || saving.value || notice.value === 'conflict') return
  const current = canvas
  const before = edits
  saving.value = true
  notice.value = undefined
  try {
    const data = current.snapshot()
    if (new Blob([data]).size > limit) {
      notice.value = 'large'
      return
    }
    const { file } = props
    const result = await req<{ artifact_id: string; revision: number }>(
      `/conversations/${encodeURIComponent(props.sessionId)}/artifacts/excalidraw`, {
        method: 'PUT',
        body: JSON.stringify({ artifact_id: file.artifactId, name: file.name, base_revision: base.value, scene: JSON.parse(data) }),
      })
    if (current !== canvas) return
    base.value = result.revision
    dirty.value = edits !== before
    emit('saved')
  } catch (error) {
    if (current !== canvas) return
    notice.value = (error as { status?: number })?.status === 409 ? 'conflict' : 'failed'
  } finally {
    saving.value = false
    if (current === canvas && props.file.revision > base.value) {
      if (dirty.value) notice.value = 'conflict'
      else void open()
    }
  }
}

function downloadDraft() {
  if (!canvas) return
  const link = document.createElement('a')
  link.href = URL.createObjectURL(new Blob([canvas.snapshot()], { type: 'application/json' }))
  link.download = props.file.name
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 1000)
}
function reload() {
  if (dirty.value && !window.confirm(t('pages.diagram.discard'))) return
  if (notice.value === 'conflict' && props.file.revision <= base.value) {
    // Keep the draft downloadable until the host actually supplies a newer
    // snapshot. Edits made after this confirmation require fresh consent.
    discardThrough = edits
    emit('saved')
    return
  }
  void open()
}
</script>

<template>
  <section class="flex min-h-64 min-w-0 flex-1 flex-col" data-testid="diagram">
    <div v-if="state === 'ready'" class="flex flex-wrap items-center gap-2 border-b border-line px-3 py-2 text-xs text-txt2">
      <span class="mr-auto" role="status">v{{ base }} · {{ t(readOnly ? 'pages.diagram.view' : dirty ? 'pages.diagram.dirty' : 'pages.diagram.saved') }}</span>
      <template v-if="!readOnly">
        <AppButton v-if="dirty" size="sm" variant="outline" @click="downloadDraft">{{ t('pages.diagram.download') }}</AppButton>
        <AppButton v-if="notice === 'conflict'" size="sm" variant="primary" @click="reload">{{ t('pages.diagram.reload') }}</AppButton>
        <AppButton v-else size="sm" variant="primary" data-testid="diagram-save" :disabled="!dirty || saving" @click="save">{{ t(saving ? 'pages.diagram.saving' : 'pages.diagram.save') }}</AppButton>
      </template>
      <p v-if="notice" role="alert" class="w-full text-err">{{ t('pages.diagram.' + notice) }}</p>
    </div>
    <p v-else class="m-auto p-4 text-sm text-txt2" role="status">{{ t(state === 'error' ? 'pages.diagram.error' : 'pages.diagram.loading') }}</p>
    <div ref="host" v-show="state === 'ready'" class="min-h-0 min-w-0 flex-1" />
  </section>
</template>
