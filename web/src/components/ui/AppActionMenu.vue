<script lang="ts">
let dismissOpenMenu: (() => void) | undefined
</script>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch, type CSSProperties } from 'vue'
import Icon from './Icon.vue'

defineOptions({ inheritAttrs: false })
const props = withDefaults(defineProps<{
  label: string
  menuLabel?: string
  menuId?: string
  menuTestid?: string
  compact?: boolean
  revealOnHover?: boolean
  focusOnClick?: boolean
  gap?: number
}>(), { gap: 5 })
const emit = defineEmits<{ open: [] }>()

const generatedId = useId()
const id = computed(() => props.menuId ?? generatedId)
const trigger = ref<HTMLButtonElement>()
const menu = ref<HTMLElement>()
const open = ref(false)
const position = ref<CSSProperties>()

function items() {
  return Array.from(menu.value?.querySelectorAll<HTMLButtonElement>('button[role="menuitem"]:not(:disabled)') ?? [])
}

function close(restoreFocus = true) {
  open.value = false
  if (dismissOpenMenu === dismiss) dismissOpenMenu = undefined
  if (restoreFocus) trigger.value?.focus({ preventScroll: true })
}

function dismiss() { close(false) }

function place() {
  const anchor = trigger.value?.getBoundingClientRect()
  const panel = menu.value?.getBoundingClientRect()
  if (!anchor || !panel) return

  if (anchor.height && (anchor.bottom <= 0 || anchor.top >= innerHeight)) {
    dismiss()
    return
  }
  const margin = 8
  const below = Math.max(0, innerHeight - anchor.bottom - props.gap - margin)
  const above = Math.max(0, anchor.top - props.gap - margin)
  const up = panel.height > below && above > below
  const available = up ? above : below
  const top = up ? anchor.top - props.gap - Math.min(panel.height, available) : anchor.bottom + props.gap
  position.value = {
    top: Math.max(margin, top) + 'px',
    left: Math.max(margin, Math.min(anchor.right - panel.width, innerWidth - panel.width - margin)) + 'px',
    maxHeight: available + 'px',
  }
}

async function show(last = false, focusItem = true) {
  if (!open.value) {
    dismissOpenMenu?.()
    dismissOpenMenu = dismiss
    position.value = { visibility: 'hidden' }
    open.value = true
    emit('open')
    await nextTick()
    if (!open.value) return
    place()
    await nextTick()
  }
  if (focusItem && open.value) {
    const buttons = items()
    buttons[last ? buttons.length - 1 : 0]?.focus({ preventScroll: true })
  }
}

function navigate(event: KeyboardEvent) {
  if (event.key === 'Tab') { close(); return }
  const buttons = items()
  if (!buttons.length) return
  const index = buttons.indexOf(document.activeElement as HTMLButtonElement)
  let next: number
  switch (event.key) {
    case 'ArrowDown': next = (index + 1) % buttons.length; break
    case 'ArrowUp': next = (index + buttons.length - 1) % buttons.length; break
    case 'Home': next = 0; break
    case 'End': next = buttons.length - 1; break
    default: return
  }
  event.preventDefault()
  buttons[next]?.focus()
}

function outside(event: Event) {
  const target = event.target
  if (target instanceof Node && !trigger.value?.contains(target) && !menu.value?.contains(target)) dismiss()
}

function escape(event: KeyboardEvent) {
  if (event.key === 'Escape') { event.preventDefault(); close() }
}

function onScroll(event: Event) {
  if (!(event.target instanceof Node && menu.value?.contains(event.target))) dismiss()
}

watch(open, (visible, _, onCleanup) => {
  if (!visible) return
  document.addEventListener('pointerdown', outside, true)
  document.addEventListener('click', outside, true)
  document.addEventListener('keydown', escape)
  window.addEventListener('resize', dismiss)
  window.addEventListener('scroll', onScroll, true)
  onCleanup(() => {
    document.removeEventListener('pointerdown', outside, true)
    document.removeEventListener('click', outside, true)
    document.removeEventListener('keydown', escape)
    window.removeEventListener('resize', dismiss)
    window.removeEventListener('scroll', onScroll, true)
  })
})
onBeforeUnmount(dismiss)
</script>

<template>
  <button
    ref="trigger" v-bind="$attrs" type="button"
    :class="revealOnHover && ['action-menu-reveal', open ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100']"
    :aria-label="label" aria-haspopup="menu" :aria-expanded="open" :aria-controls="open ? id : undefined"
    @click.stop="open ? close() : show(false, focusOnClick || $event.detail === 0)"
    @keydown.enter.stop @keydown.space.stop @keydown.tab="open && dismiss()"
    @keydown.down.stop.prevent="show()" @keydown.up.stop.prevent="show(true)"
  ><Icon name="more" :size="16" /></button>
  <Teleport to="body">
    <div
      v-if="open" :id="id" ref="menu" role="menu" :aria-label="menuLabel ?? label"
      class="action-menu-panel fixed overflow-y-auto border border-line bg-surface"
      :class="compact ? 'action-menu-compact' : 'z-[100] rounded-lg p-1 shadow-lg'"
      :data-testid="menuTestid" :style="position" @keydown="navigate" @click.stop
    >
      <slot :close="close" />
    </div>
  </Teleport>
</template>

<style scoped>
.action-menu-panel { width: min(168px, calc(100vw - 16px)); }
.action-menu-compact { z-index: 10000; border-radius: var(--radius-9); padding: 5px; box-shadow: var(--shadow-action-menu); }
@media (hover: none) {
  .action-menu-reveal { opacity: 1; }
}
</style>
