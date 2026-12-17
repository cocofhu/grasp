<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'

// Keep the thumbnail's space while the transcript scrolls to its newest
// message. Mount once so scrolling back never restarts a download.
defineProps<{ placeholderClass?: string }>()
const emit = defineEmits<{ visible: [] }>()
const placeholder = ref<HTMLElement>()
const visible = ref(typeof IntersectionObserver === 'undefined')
let observer: IntersectionObserver | undefined

onMounted(() => {
  const target = placeholder.value
  if (!target) {
    emit('visible')
    return
  }
  observer = new IntersectionObserver(entries => {
    if (!entries.some(entry => entry.isIntersecting) || !placeholder.value) return
    observer?.disconnect()
    observer = undefined
    visible.value = true
    emit('visible')
  }, { root: target.closest('.chat-pane-transcript'), rootMargin: '160px 0px' })
  observer.observe(target)
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <slot v-if="visible" />
  <span v-else ref="placeholder" class="block" :class="placeholderClass || 'h-full w-full'" aria-hidden="true" />
</template>
