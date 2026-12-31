import { computed, inject, shallowRef, watch, type InjectionKey, type Component } from 'vue'
import type { ArtifactPreviewRegistration, PreviewFile } from '@/plugins/api/artifact'
import { getFeatures } from '@/plugins/api/features'

function matches(preview: ArtifactPreviewRegistration, file: PreviewFile) {
  const name = file.name.toLowerCase()
  const mime = file.mimeType?.split(';')[0]?.trim().toLowerCase()
  if (preview.extensions?.some(ext => ext && name.endsWith('.' + ext.toLowerCase().replace(/^\./, '')))) return true
  if (mime && preview.mimeTypes?.some(type => type.toLowerCase() === mime)) return true
  try {
    return preview.match?.(file) ?? false
  } catch {
    return false
  }
}

/** Resolve a registration without downloading its renderer. */
export function findExternalPreview(file: PreviewFile | null) {
  return file ? getFeatures().artifactPreviews.find(entry => matches(entry, file)) : undefined
}

/** Don't start built-in reads while the selected plugin is loading. */
export function useExternalPreview(file: () => PreviewFile | null) {
  const selected = computed(() => findExternalPreview(file()))
  const component = shallowRef<Component>()
  const failed = shallowRef<ArtifactPreviewRegistration>()
  watch(selected, async (entry, _, onCleanup) => {
    component.value = undefined
    failed.value = undefined
    if (!entry) return
    let cancelled = false
    onCleanup(() => { cancelled = true })
    try {
      const module = await entry.load()
      if (!cancelled) component.value = module.default
    } catch {
      if (!cancelled) failed.value = entry
    }
  }, { immediate: true, flush: 'sync' })
  return { component, external: computed(() => !!selected.value && selected.value !== failed.value) }
}

// Only the drawer knows its credential. Renderers get a temporary URL, just
// like any other source, and cannot redirect the authorized request.
type EmbeddedReader = (id: string, revision: number, signal: AbortSignal) => Promise<Blob>
export const embeddedPreviewReader: InjectionKey<EmbeddedReader> = Symbol('embeddedPreviewReader')

export function useEmbeddedPreview(file: () => PreviewFile | null) {
  const read = inject(embeddedPreviewReader, null)
  if (!read) return
  const source = shallowRef('')
  const failed = shallowRef(false)
  const attempt = shallowRef(0)
  // List polls replace metadata objects even if the file has not changed.
  watch([() => file()?.artifactId, () => file()?.revision, () => attempt.value], async ([id, revision], _, cleanup) => {
    source.value = ''
    failed.value = false
    if (!id || !revision) return
    const controller = new AbortController()
    let url = ''
    cleanup(() => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    })
    try {
      const blob = await read(id, revision, controller.signal)
      if (controller.signal.aborted) return
      url = URL.createObjectURL(blob)
      source.value = url
    } catch {
      if (!controller.signal.aborted) failed.value = true
    }
  }, { immediate: true })
  return { source, failed, retry() { attempt.value++ } }
}
