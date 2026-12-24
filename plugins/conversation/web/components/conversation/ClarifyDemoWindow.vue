<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId } from 'vue'
import Icon from '@/components/ui/Icon.vue'
import ClarifyDemoFrame from './ClarifyDemoFrame.vue'
import {
  clampDemoWindow,
  isClarifyDemoEscapeMessage,
  moveDemoWindow,
  placeClarifyDemoWindow,
  resizeDemoWindow,
  withDemoEscapeBridge,
  type DemoWindowBox,
  type DemoWindowEdge,
} from '../../lib/inbox/clarifyDemoWindow'

/**
 * Page-level enlarge window for one demo frame. Mount it while a frame is open;
 * changing the content keeps a user-moved box, and unmounting resets it.
 */
const props = defineProps<{
  title: string
  label: string
  html: string
  optionId?: string
  highlighted?: boolean
  selected?: boolean
}>()

const emit = defineEmits<{ close: [] }>()

const windowEl = ref<HTMLElement | null>(null)
const box = ref<DemoWindowBox | null>(null)
/** True after the title bar or an edge has actually moved this open. */
const userAdjusted = ref(false)
let pointerCleanup: (() => void) | null = null
const resizeEdges: DemoWindowEdge[] = ['n', 's', 'e', 'w', 'ne', 'nw', 'se', 'sw']
const titleId = `clarify-demo-window-title-${useId().replace(/:/g, '')}`

const frameHtml = computed(() => withDemoEscapeBridge(props.html))

const windowStyle = computed(() => {
  const b = box.value
  if (!b) return undefined
  return {
    left: `${b.x}px`,
    top: `${b.y}px`,
    width: `${b.w}px`,
    height: `${b.h}px`,
  }
})

function viewportSize() {
  return {
    w: window.innerWidth || document.documentElement?.clientWidth || 0,
    h: window.innerHeight || document.documentElement?.clientHeight || 0,
  }
}

function layout() {
  const viewport = viewportSize()
  if (userAdjusted.value && box.value) {
    box.value = clampDemoWindow(box.value, viewport)
    return
  }
  box.value = placeClarifyDemoWindow(viewport)
}

function stopPointer() {
  pointerCleanup?.()
  pointerCleanup = null
}

function trackPointer(pointerId: number, onMove: (event: PointerEvent) => void) {
  stopPointer()
  const move = (event: PointerEvent) => {
    if (event.pointerId !== pointerId) return
    onMove(event)
  }
  const up = (event: PointerEvent) => {
    if (event.pointerId !== pointerId) return
    stopPointer()
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', up)
  window.addEventListener('pointercancel', up)
  pointerCleanup = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
    window.removeEventListener('pointercancel', up)
  }
}

function capturePointer(event: PointerEvent) {
  const host = event.currentTarget
  if (!(host instanceof HTMLElement) || typeof host.setPointerCapture !== 'function') return
  try {
    host.setPointerCapture(event.pointerId)
  } catch {
    /* Detached nodes and some test DOMs reject capture. */
  }
}

function onTitlePointerDown(event: PointerEvent) {
  if (event.button !== 0) return
  const target = event.target
  if (target instanceof Element && target.closest('[data-testid="clarify-demo-window-close"]')) return
  const origin = box.value
  if (!origin) return
  event.preventDefault()
  capturePointer(event)
  const startX = event.clientX
  const startY = event.clientY
  trackPointer(event.pointerId, (ev) => {
    const dx = ev.clientX - startX
    const dy = ev.clientY - startY
    if (dx === 0 && dy === 0) return
    userAdjusted.value = true
    box.value = moveDemoWindow(origin, dx, dy, viewportSize())
  })
}

function onResizePointerDown(edge: DemoWindowEdge, event: PointerEvent) {
  if (event.button !== 0) return
  const origin = box.value
  if (!origin) return
  event.preventDefault()
  event.stopPropagation()
  capturePointer(event)
  const startX = event.clientX
  const startY = event.clientY
  trackPointer(event.pointerId, (ev) => {
    const dx = ev.clientX - startX
    const dy = ev.clientY - startY
    if (dx === 0 && dy === 0) return
    userAdjusted.value = true
    box.value = resizeDemoWindow(origin, edge, dx, dy, viewportSize())
  })
}

function resizeHandleClass(edge: DemoWindowEdge): string {
  const base = 'absolute z-20 touch-none'
  switch (edge) {
    case 'n':
      return `${base} inset-x-3 top-0 h-2 cursor-ns-resize`
    case 's':
      return `${base} inset-x-3 bottom-0 h-2 cursor-ns-resize`
    case 'e':
      return `${base} inset-y-3 right-0 w-2 cursor-ew-resize`
    case 'w':
      return `${base} inset-y-3 left-0 w-2 cursor-ew-resize`
    case 'nw':
      return `${base} left-0 top-0 h-3 w-3 cursor-nwse-resize`
    case 'ne':
      return `${base} right-0 top-0 h-3 w-3 cursor-nesw-resize`
    case 'sw':
      return `${base} bottom-0 left-0 h-3 w-3 cursor-nesw-resize`
    case 'se':
      return `${base} bottom-0 right-0 h-3 w-3 cursor-nwse-resize`
  }
}

function onKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape' && event.key !== 'Esc') return
  event.preventDefault()
  emit('close')
}

function onEscapeMessage(event: MessageEvent) {
  if (!isClarifyDemoEscapeMessage(event.data)) return
  const frame = windowEl.value?.querySelector('iframe')
  if (frame && event.source !== frame.contentWindow) return
  emit('close')
}

onMounted(() => {
  layout()
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('message', onEscapeMessage)
  window.addEventListener('resize', layout)
  void nextTick(() => {
    windowEl.value?.querySelector<HTMLElement>('[data-testid="clarify-demo-window-close"]')?.focus()
  })
})

onBeforeUnmount(() => {
  stopPointer()
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('message', onEscapeMessage)
  window.removeEventListener('resize', layout)
})
</script>

<template>
  <Teleport to="body">
    <div
      ref="windowEl"
      class="fixed z-50 flex flex-col overflow-hidden rounded-xl border border-line bg-surface shadow-card"
      role="dialog"
      :aria-labelledby="titleId"
      data-testid="clarify-demo-window"
      :style="windowStyle"
    >
      <div
        v-for="edge in resizeEdges"
        :key="edge"
        :class="resizeHandleClass(edge)"
        :data-testid="`clarify-demo-window-resize-${edge}`"
        @pointerdown="onResizePointerDown(edge, $event)"
      />
      <div
        class="relative z-10 flex h-14 shrink-0 cursor-grab select-none items-center gap-2 border-b border-line px-5 active:cursor-grabbing"
        data-testid="clarify-demo-window-titlebar"
        @pointerdown="onTitlePointerDown"
      >
        <div :id="titleId" class="min-w-0 flex-1 truncate text-[15px] font-semibold text-txt">
          {{ title }}
        </div>
        <button
          type="button"
          class="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-md text-txt3 hover:bg-elevated hover:text-txt"
          data-testid="clarify-demo-window-close"
          @pointerdown.stop
          @click="emit('close')"
        >
          <Icon name="close" :size="18" />
        </button>
      </div>
      <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
        <div
          class="flex min-h-0 min-w-0 flex-1 flex-col"
          :data-preview-option="optionId"
          data-testid="clarify-preview-wall"
        >
          <ClarifyDemoFrame
            class="min-h-0 flex-1"
            :label="label"
            :html="frameHtml"
            :highlighted="highlighted"
            :selected="selected"
            :enlargeable="false"
            expanded
          />
        </div>
      </div>
    </div>
  </Teleport>
</template>
