<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ReferenceChip from '@/components/solo/ReferenceChip.vue'
import type { MessageReference } from '@/lib/api/apiTypes'

const props = defineProps<{
  references: MessageReference[]
  defaultRepo?: string
  removable?: boolean
  testId: string
}>()
const emit = defineEmits<{ (e: 'remove', index: number): void }>()

const GAP = 6
/** Text needs at least this much of the first line, or the chips get a line of their own. */
const MIN_TEXT = 120

const host = ref<HTMLElement | null>(null)
const chips = ref<HTMLElement | null>(null)
/** Chips share the textarea's first line; the textarea indents that line by their width. */
const inline = ref(true)
const indent = ref(0)
const top = ref(0)
const scroll = ref(0)
let observer: ResizeObserver | null = null

function field(): HTMLTextAreaElement | null {
  return host.value?.querySelector('textarea') ?? null
}

function measure() {
  const el = field()
  const row = chips.value
  if (!el) return
  if (!props.references.length || !row) {
    el.style.textIndent = ''
    return
  }
  const style = getComputedStyle(el)
  const lineHeight = parseFloat(style.lineHeight) || parseFloat(style.fontSize) * 1.5
  const items = Array.from(row.querySelectorAll<HTMLElement>('[data-testid="solo-reference-chip"]'))
  const width = items.reduce((sum, item) => sum + item.offsetWidth, 0) + GAP * Math.max(0, items.length - 1)
  inline.value = width + GAP + MIN_TEXT <= el.clientWidth
  indent.value = inline.value ? width + GAP : 0
  const offset = el.getBoundingClientRect().top - (host.value?.getBoundingClientRect().top ?? 0)
  top.value = offset + (parseFloat(style.paddingTop) || 0) + (lineHeight - row.offsetHeight) / 2
  el.style.textIndent = inline.value ? `${indent.value}px` : ''
  scroll.value = el.scrollTop
}

function onScroll() {
  scroll.value = field()?.scrollTop ?? 0
}

watch(() => props.references.map((r) => r.target).join('\n'), () => void nextTick(measure), { flush: 'post' })

onMounted(() => {
  measure()
  field()?.addEventListener('scroll', onScroll, { passive: true })
  observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => measure())
  if (host.value) observer?.observe(host.value)
  if (chips.value) observer?.observe(chips.value)
})
watch(chips, (el, prev) => {
  if (prev) observer?.unobserve(prev)
  if (el) observer?.observe(el)
})
onBeforeUnmount(() => {
  observer?.disconnect()
  const el = field()
  el?.removeEventListener('scroll', onScroll)
  if (el) el.style.textIndent = ''
})

/** Clicks on the gap around chips still focus the text. */
function focusField(e: MouseEvent) {
  if (e.target === e.currentTarget) field()?.focus()
}
</script>

<template>
  <div ref="host" class="relative min-w-0">
    <div
      v-if="references.length"
      ref="chips"
      :data-testid="testId"
      class="composer-ref-chips z-[1] flex min-w-0 flex-wrap gap-1.5"
      :class="inline ? 'absolute left-0 w-max max-w-full' : 'mb-1.5'"
      :style="inline ? { top: `${top - scroll}px`, visibility: scroll > top + 4 ? 'hidden' : undefined } : undefined"
      @mousedown="focusField"
    >
      <TransitionGroup name="ref-chip" tag="div" class="contents">
        <ReferenceChip
          v-for="(reference, index) in references"
          :key="reference.target"
          :reference="reference"
          :default-repo="defaultRepo"
          :removable="removable"
          inline
          @remove="emit('remove', index)"
        />
      </TransitionGroup>
    </div>
    <slot />
  </div>
</template>
