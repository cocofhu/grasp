<script lang="ts">
import { paletteIndex } from '@/lib/shared/palette'

export const colors = [
  'light-dark(#7554e5, #ad98ff)',
  'light-dark(#118e89, #57c8bc)',
  'light-dark(#4079db, #84adfb)',
  'light-dark(#b2609f, #e69bd4)',
  'light-dark(#dc6b36, #ffa476)',
  'light-dark(#36895e, #7bce9b)',
  'light-dark(#c24e7b, #fa91bb)',
  'light-dark(#967021, #e1b664)',
]

export function projectColor(id: string, icon?: Choice) {
  return colors[icon?.color ?? paletteIndex(id, colors.length)]
}

// The tint and silhouette use separate parts of the same stable ID hash.
// Moving or renaming a project leaves its mark unchanged in every picker.
export const marks = ['leaf', 'arcs', 'spark', 'tiles', 'peaks', 'lines', 'ribbon', 'petals', 'bars'] as const

function projectMark(id: string) {
  const slot = paletteIndex(id, colors.length * marks.length)
  return marks[Math.floor(slot / colors.length)]
}

import type { ProjectIcon as Choice } from '@/lib/api/clients/projectsClient'
export type { Choice }
export function original(id: string): Choice {
  return { type: 'preset', name: projectMark(id), color: paletteIndex(id, colors.length) }
}
</script>
<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/ui/Icon.vue'
const props = withDefaults(defineProps<{ size?: number; projectId?: string; draft?: Choice }>(), { size: 18 })
const item = computed(() => props.draft ?? (props.projectId ? original(props.projectId) : undefined))
const mark = computed(() => item.value?.name ?? 'tiles')
const paint = computed(() => (item.value ? colors[item.value.color] : undefined))
</script>
<template>
  <img
    v-if="item?.type === 'image'"
    :src="item.name"
    alt=""
    :width="size"
    :height="size"
    class="project-icon"
    data-mark="image"
    :style="{ height: size + 'px', objectFit: 'contain', borderRadius: '20%' }"
  />
  <Icon
    v-else-if="item?.type === 'icon'"
    class="project-icon"
    :name="item.name"
    :data-mark="item.name"
    :size="size"
    :style="{ color: paint }"
    :interactive="false"
  />
  <svg
    v-else
    class="project-icon"
    data-icon="project"
    :data-mark="mark"
    aria-hidden="true"
    :width="size"
    :height="size"
    :style="{ color: paint }"
    viewBox="0 0 24 24"
    fill="currentColor"
  >
    <g v-if="mark === 'petals'">
      <path
        v-for="(opacity, i) in [1, 0.78, 0.6, 0.86]"
        :key="i"
        :opacity="opacity"
        :transform="'rotate(' + i * 90 + ' 12 12)'"
        d="M11.35 11.35H6.3a5.05 5.05 0 1 1 5.05-5.05Z"
      />
    </g>
    <g v-else-if="mark === 'leaf'">
      <path d="M1.6 15A13.4 13.4 0 0 1 15 1.6h6.6l-20 20Z" opacity=".64" />
      <path d="M22.4 3.8V9A13.4 13.4 0 0 1 9 22.4H3.8Z" />
    </g>
    <g v-else-if="mark === 'bars'">
      <rect x="1.7" y="9" width="5.7" height="13" rx="2.85" opacity=".6" />
      <rect x="9.15" y="2" width="5.7" height="20" rx="2.85" />
      <rect x="16.6" y="6" width="5.7" height="16" rx="2.85" opacity=".8" />
    </g>
    <g v-else-if="mark === 'ribbon'">
      <path
        d="M1.2 18.4 7.5 4.8A3.1 3.1 0 0 1 10.3 3H14L6.6 19A3.5 3.5 0 0 1 3.4 21H2.8a1.8 1.8 0 0 1-1.6-2.6Z"
        opacity=".62"
      />
      <path d="m10 21 7.4-16A3.5 3.5 0 0 1 20.6 3h.6a1.8 1.8 0 0 1 1.6 2.6l-6.3 13.6a3.1 3.1 0 0 1-2.8 1.8Z" />
    </g>
    <g v-else-if="mark === 'peaks'">
      <path d="M1 18.8 9 4a1.6 1.6 0 0 1 2.8 0l8 14.8a1.4 1.4 0 0 1-1.3 2H2.3a1.4 1.4 0 0 1-1.3-2Z" opacity=".58" />
      <path d="m9.5 20.8 6.2-11a1.4 1.4 0 0 1 2.5 0l5 9a1.4 1.4 0 0 1-1.3 2Z" />
    </g>
    <g v-else-if="mark === 'lines'">
      <rect x="1.5" y="3" width="21" height="5" rx="2.5" />
      <rect x="1.5" y="9.5" width="16" height="5" rx="2.5" opacity=".77" />
      <rect x="1.5" y="16" width="10" height="5" rx="2.5" opacity=".55" />
    </g>
    <g v-else-if="mark === 'arcs'">
      <path d="M1 12A11 11 0 0 1 12 1h1v6h-1a5 5 0 0 0 0 10h1v6h-1A11 11 0 0 1 1 12Z" />
      <path d="M23 12A11 11 0 0 1 15 22.6v-6.5a5 5 0 0 0 0-8.2V1.4A11 11 0 0 1 23 12Z" opacity=".6" />
    </g>
    <path v-else-if="mark === 'spark'" d="M12 0C14 8 16 10 24 12 16 14 14 16 12 24 10 16 8 14 0 12 8 10 10 8 12 0Z" />
    <g v-else>
      <rect x="2" y="2" width="9" height="9" rx="2.5" />
      <rect x="13" y="2" width="9" height="9" rx="2.5" opacity=".68" />
      <rect x="2" y="13" width="9" height="9" rx="2.5" opacity=".68" />
      <rect x="13" y="13" width="9" height="9" rx="2.5" />
    </g>
  </svg>
</template>

<style scoped>
.project-icon {
  flex: none;
  color: rgb(var(--c-accent-2));
}
</style>
