import { computed, shallowRef, watch, type Component } from 'vue'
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

/** Don't start built-in reads while the selected plugin is loading. */
export function useExternalPreview(file: () => PreviewFile | null) {
  const selected = computed(() => {
    const current = file()
    return current ? getFeatures().artifactPreviews.find(entry => matches(entry, current)) : undefined
  })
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
