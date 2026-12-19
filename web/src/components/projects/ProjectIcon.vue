<script setup lang="ts">
import Icon from '@/components/ui/Icon.vue'
const { personal = false, size = 18 } = defineProps<{ personal?: boolean; size?: number }>()
</script>

<template>
  <Icon v-if="personal" name="globe" :size="size" class="project-icon personal" />
  <svg
    v-else
    class="project-icon"
    data-icon="project"
    aria-hidden="true"
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.8"
    stroke-linejoin="round"
  >
    <path d="M2.75 6.25A2.25 2.25 0 0 1 5 4h4.1c.6 0 1.16.24 1.58.66l1.9 1.89H19a2.25 2.25 0 0 1 2.25 2.25v8.95A2.25 2.25 0 0 1 19 20H5a2.25 2.25 0 0 1-2.25-2.25Z" />
  </svg>
</template>

<style scoped>
.project-icon {
  flex: none;
  color: light-dark(#b77800, #f4b536);
}
.project-icon.personal { color: light-dark(#2478cd, #6aaeff); }
</style>
