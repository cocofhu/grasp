<script setup lang="ts">
import { useId } from 'vue'
import type { Folder } from '@/lib/api/clients/foldersClient'

const {
  folder,
  size = 26,
  open = false,
} = defineProps<{
  folder: Folder
  size?: number
  open?: boolean
}>()
const id = useId()
const tones = [
  ['#b2a2ff', '#9378fc', '#7150e1', '#6240cc'],
  ['#ffcf83', '#ffb350', '#ef8832', '#d66b25'],
  ['#83dcd0', '#44c4b3', '#1caa9b', '#13877f'],
  ['#92caff', '#66a8fb', '#397be0', '#2f60c3'],
  ['#ffaabc', '#f284a0', '#db6084', '#bd496d'],
]
function palette() {
  const [light, mid, base, deep] =
    tones[
      folder.personal ? 0 : 1 + ([...folder.id].reduce((sum, c) => sum + c.charCodeAt(0), 0) % (tones.length - 1))
    ] ?? tones[0]
  return { '--light': light, '--mid': mid, '--base': base, '--deep': deep }
}
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 40 40"
    class="folder-mark"
    :class="{ open }"
    :style="palette()"
    aria-hidden="true"
  >
    <defs>
      <linearGradient :id="id + '-back'" x2="0" y2="1">
        <stop stop-color="var(--mid)" />
        <stop offset=".6" stop-color="var(--deep)" />
      </linearGradient>
      <linearGradient :id="id + '-cover'" x1=".2" y1="0" x2=".35" y2="1">
        <stop stop-color="var(--light)" />
        <stop offset=".45" stop-color="var(--mid)" />
        <stop offset="1" stop-color="var(--base)" />
      </linearGradient>
    </defs>
    <path
      d="M2.5 30V10A4.5 4.5 0 0 1 7 5.5h7.3c3.5 0 4.2 4 7.6 4H33a4.5 4.5 0 0 1 4.5 4.5v16a4 4 0 0 1-4 4H6.5a4 4 0 0 1-4-4"
      :fill="'url(#' + id + '-back)'"
      stroke="var(--deep)"
      stroke-opacity=".44"
    />
    <rect x="6" y="11" width="27.5" height="16" rx="2.6" fill="white" opacity=".66" />
    <rect x="5" y="13.1" width="30" height="16" rx="2.6" fill="white" />
    <g class="cover">
      <path
        d="M2.7 19a4 4 0 0 1 4-4h26.6a4 4 0 0 1 4 4v11.5a4 4 0 0 1-4 4H6.7a4 4 0 0 1-4-4Z"
        :fill="'url(#' + id + '-cover)'"
        stroke="var(--deep)"
        stroke-opacity=".37"
      />
      <path
        d="M3.25 19a3.45 3.45 0 0 1 3.45-3.45h26.6A3.45 3.45 0 0 1 36.75 19"
        stroke="white"
        stroke-opacity=".56"
        fill="none"
      />
    </g>
  </svg>
</template>

<style scoped>
.folder-mark {
  flex: none;
  overflow: visible;
  filter: drop-shadow(0 1px 1px rgb(28 31 57 / 0.1));
}
.cover {
  transform-origin: 20px 34px;
  transition: transform 0.16s ease-out;
}
.open .cover {
  transform: scale(1.06, 0.79);
}
@media (prefers-reduced-motion: reduce) {
  .cover {
    transition: none;
  }
}
</style>
