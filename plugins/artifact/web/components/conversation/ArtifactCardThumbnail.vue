<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import AppSpinner from '@/components/ui/AppSpinner.vue'
import Icon from '@/components/ui/Icon.vue'
import LazyMedia from '@/components/ui/LazyMedia.vue'
import type { Artifact } from '@/plugins/api/shared/types'
import { api } from '../../lib/api/api'
import { isImagePreviewArtifact } from '../../lib/conversation/artifactPreviewRegistry'
import { artifactRevision } from '../../lib/conversation/reactArtifactPreview'

const props = defineProps<{ file: Artifact | null; readSession: string; pending: boolean; compact: boolean }>()
const source = computed(() => {
  const { file, readSession } = props
  if (!file || (file.kind !== 'video' && !isImagePreviewArtifact(file.name, file.kind))) return ''
  const revision = artifactRevision(file)
  return readSession
    ? api.sessionArtifactUrl(readSession, file.id, revision)
    : api.artifactRawUrl(file.id, revision)
})

const mediaElement = ref<HTMLImageElement | HTMLVideoElement>()
const state = ref<'loading' | 'ready' | 'failed'>('loading')
const busy = computed(() => props.pending || (!!source.value && state.value === 'loading'))
watch(source, () => { state.value = 'loading' })

async function onMediaEvent(event: Event) {
  const media = event.currentTarget
  let failed = event.type === 'error'
  if (!failed && media instanceof HTMLImageElement) {
    try {
      await media.decode()
    } catch {
      failed = true
    }
  }
  // A previous revision can still finish decoding or dispatch an event after removal.
  if (media === mediaElement.value) state.value = failed ? 'failed' : 'ready'
}
</script>

<template>
  <div class="thumbnail relative h-full w-full" :aria-busy="busy"
    :class="{ 'thumbnail-compact': compact && (busy || state === 'ready') }">
    <LazyMedia v-if="pending || (source && state !== 'failed')" :key="source">
      <video v-if="file?.kind === 'video'" ref="mediaElement" :src="source" muted playsinline
        preload="metadata" tabindex="-1" aria-hidden="true"
        @loadeddata="onMediaEvent" @error="onMediaEvent" />
      <img v-else-if="source" ref="mediaElement" :src="source" alt="" draggable="false" loading="lazy" decoding="async"
        @load="onMediaEvent" @error="onMediaEvent" />
      <div v-if="busy" class="app-skeleton pointer-events-none absolute inset-0" aria-hidden="true"
        data-testid="artifact-thumbnail-loading">
        <div class="app-skeleton__block grid h-full place-items-center">
          <AppSpinner :size="compact ? 15 : 18" />
        </div>
      </div>
      <span v-else-if="file?.kind === 'video'" aria-hidden="true"
        class="pointer-events-none absolute grid place-items-center rounded-full bg-black/55 text-white"
        :class="compact ? 'inset-0 m-auto size-[18px]' : 'bottom-2 left-2 size-6'">
        <Icon name="play" :size="compact ? 11 : 14" :interactive="false" class="fill-current" />
      </span>
    </LazyMedia>
    <slot v-else />
  </div>
</template>

<style scoped>
.thumbnail-compact {
  overflow: hidden;
  border-radius: 7px;
  background: rgb(var(--c-txt) / .04);
  outline: 1px solid rgb(var(--c-txt) / .1);
  outline-offset: -1px;
}
.thumbnail :is(img, video) {
  width: 100%;
  height: 100%;
  object-fit: contain;
  pointer-events: none;
}
.thumbnail[aria-busy=true] :is(img, video) { opacity: 0; }
.app-skeleton__block { color: light-dark(rgb(var(--c-txt3)), rgb(var(--c-txt2))); }
@media (prefers-reduced-motion: no-preference) {
  .thumbnail :is(img, video) { transition: opacity 160ms ease-out; }
}
</style>
