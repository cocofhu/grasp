<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import Icon from '@/components/ui/Icon.vue'

/**
 * Pill trigger plus a teleported, searchable panel. Options are any element
 * with [data-picker-opt]; arrow keys move focus between them.
 */
const props = withDefaults(
  defineProps<{
    label: string
    icon?: string
    disabled?: boolean
    searchPlaceholder?: string
    testId?: string
    panelWidth?: number
    panelAlign?: 'start' | 'end'
    /** Dims the label when nothing is chosen yet. */
    placeholder?: boolean
    invalid?: boolean
    multiple?: boolean
    flat?: boolean
    /** Compact model menus opt in without changing Agent/repository pickers. */
    compact?: boolean
    contentRole?: 'listbox' | 'group'
  }>(),
  { icon: '', disabled: false, searchPlaceholder: '', testId: 'conversation-picker', panelWidth: 340, placeholder: false, invalid: false, multiple: false, flat: false, compact: false, contentRole: 'listbox' },
)

const emit = defineEmits<{ open: []; close: [] }>()

const panelId = `conversation-picker-${useId().replace(/:/g, '')}`
const open = ref(false)
const query = ref('')
const root = ref<HTMLElement | null>(null)
const trigger = ref<HTMLButtonElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const search = ref<HTMLInputElement | null>(null)
const panelStyle = ref<Record<string, string>>({})

function place() {
  const el = trigger.value
  if (!el) return
  const r = el.getBoundingClientRect()
  const width = Math.min(props.panelWidth, window.innerWidth - 16)
  const anchor = props.panelAlign === 'end' ? r.right - width : r.left
  const left = Math.max(8, Math.min(anchor, window.innerWidth - width - 8))
  // On mobile the visual viewport excludes the soft keyboard and browser chrome; 100vh does not.
  const viewportHeight = window.visualViewport?.height ?? window.innerHeight
  const below = viewportHeight - r.bottom
  const style: Record<string, string> = { position: 'fixed', left: `${Math.round(left)}px`, width: `${Math.round(width)}px` }
  const up = below < 280 && r.top > below
  if (up) style.bottom = `${Math.round(window.innerHeight - r.top + 6)}px`
  else style.top = `${Math.round(r.bottom + 6)}px`
  style.maxHeight = `${Math.round(Math.max(160, Math.min(420, (up ? r.top : below) - 14)))}px`
  panelStyle.value = style
  // Vue flushes the binding on a later tick. Viewport checks read geometry immediately after resize.
  const node = panel.value
  if (!node) return
  node.style.position = style.position
  node.style.left = style.left
  node.style.width = style.width
  node.style.top = style.top || ''
  node.style.bottom = style.bottom || ''
  node.style.maxHeight = style.maxHeight || ''
}

// Focusing the search on touch devices raises the keyboard, which hides the list and hijacks swipes.
function coarsePointer() {
  return typeof window.matchMedia === 'function' && window.matchMedia('(pointer: coarse)').matches
}

async function show() {
  if (props.disabled) return
  open.value = true
  emit('open')
  query.value = ''
  await nextTick()
  place()
  if (coarsePointer()) {
    // Keep Escape and arrow keys in an action menu without raising the keyboard.
    if (props.contentRole === 'group') focusOpt(0)
    return
  }
  if (search.value) search.value.focus()
  else focusOpt(0)
}

function close(refocus = true) {
  if (!open.value) return
  open.value = false
  emit('close')
  if (refocus) trigger.value?.focus()
}

function toggle() {
  if (open.value) close()
  else void show()
}

function opts(): HTMLElement[] {
  return panel.value ? Array.from(panel.value.querySelectorAll<HTMLElement>('[data-picker-opt]:not([disabled])')) : []
}

function focusOpt(i: number) {
  const list = opts()
  if (!list.length) return
  list[Math.max(0, Math.min(i, list.length - 1))]!.focus()
}

function onPanelKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    close()
    return
  }
  if ((e.target as HTMLElement).matches('input[type="range"]')) return
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  e.preventDefault()
  const list = opts()
  const at = list.indexOf(document.activeElement as HTMLElement)
  if (e.key === 'ArrowDown') focusOpt(at < 0 ? 0 : at + 1)
  else if (at <= 0) search.value?.focus()
  else focusOpt(at - 1)
}

function onSearchEnter() {
  opts()[0]?.click()
}

function onDocPointer(e: Event) {
  if (!open.value) return
  const target = e.target as Node
  if (root.value?.contains(target) || panel.value?.contains(target)) return
  close(false)
}

function onReflow() {
  if (open.value) place()
}

watch(() => props.panelWidth, async () => {
  await nextTick()
  onReflow()
})

onMounted(() => {
  document.addEventListener('pointerdown', onDocPointer)
  window.addEventListener('resize', onReflow)
  window.addEventListener('scroll', onReflow, true)
  window.visualViewport?.addEventListener('resize', onReflow)
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocPointer)
  window.removeEventListener('resize', onReflow)
  window.removeEventListener('scroll', onReflow, true)
  window.visualViewport?.removeEventListener('resize', onReflow)
})

defineExpose({ close, show })
</script>

<template>
  <div ref="root" class="conversation-picker" :class="{ 'conversation-picker--open': open, 'conversation-picker--flat': flat }" :data-testid="testId">
    <button
      ref="trigger"
      type="button"
      class="conversation-picker__trigger"
      :class="{ 'conversation-picker__trigger--placeholder': placeholder, 'conversation-picker__trigger--invalid': invalid }"
      :disabled="disabled"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="panelId"
      :data-testid="`${testId}-trigger`"
      @click="toggle"
      @keydown.down.prevent="show"
      @keydown.esc="open && onPanelKeydown($event)"
    >
      <slot name="trigger">
        <Icon v-if="icon" :name="icon" :size="14" class="conversation-picker__glyph" />
      </slot>
      <slot name="label" :label="label">
        <span class="conversation-picker__label" :title="label">{{ label }}</span>
      </slot>
      <Icon name="chevron-down" :size="12" class="conversation-picker__chev" />
    </button>
    <Teleport to="body">
      <div
        v-if="open"
        :id="panelId"
        ref="panel"
        class="conversation-picker__panel"
        :class="{ 'conversation-picker__panel--compact': compact }"
        :style="panelStyle"
        :data-testid="`${testId}-panel`"
        @keydown="onPanelKeydown"
      >
        <div v-if="$slots.header" class="conversation-picker__heading"><slot name="header" /></div>
        <div v-if="searchPlaceholder" class="conversation-picker__search-wrap">
          <Icon name="search" :size="14" class="conversation-picker__search-icon" />
          <input
            ref="search"
            v-model="query"
            type="search"
            class="conversation-picker__search"
            autocomplete="off"
            :placeholder="searchPlaceholder"
            :aria-label="searchPlaceholder"
            :data-testid="`${testId}-search`"
            @keydown.enter.prevent="onSearchEnter"
          />
        </div>
        <div class="conversation-picker__list scroll-area" :role="contentRole" :aria-multiselectable="multiple || undefined">
          <slot :query="query.trim().toLowerCase()" :close="close" />
        </div>
        <div v-if="$slots.footer" class="conversation-picker__footer">
          <slot name="footer" :close="close" />
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.conversation-picker {
  position: relative;
  min-width: 0;
  max-width: 15rem;
}
.conversation-picker__trigger {
  display: flex;
  width: 100%;
  height: 32px;
  align-items: center;
  gap: 6px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 8px;
  /* Keep inline selectors integrated with the composer toolbar instead of making
   * each control look like a separate raised card. */
  background: transparent;
  color: rgb(var(--c-txt));
  padding: 0 8px;
  font-size: 12px;
  font-weight: 500;
  text-align: left;
  cursor: pointer;
  transition: border-color 0.18s ease, background-color 0.18s ease;
}
.conversation-picker__trigger:hover:not(:disabled),
.conversation-picker--open .conversation-picker__trigger {
  border-color: rgb(var(--c-accent) / 0.3);
  background: rgb(var(--c-accent) / 0.045);
}
.conversation-picker--flat .conversation-picker__trigger,
.conversation-picker--flat .conversation-picker__trigger:hover:not(:disabled),
.conversation-picker--flat.conversation-picker--open .conversation-picker__trigger { border-color: transparent; }
.conversation-picker__trigger:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / 0.65);
  outline-offset: 3px;
}
.conversation-picker__trigger:disabled {
  cursor: default;
  opacity: 0.6;
}
.conversation-picker__trigger--placeholder .conversation-picker__label {
  color: rgb(var(--c-txt3));
}
.conversation-picker__trigger--invalid {
  border-color: rgb(var(--c-err) / 0.5);
}
.conversation-picker__glyph {
  flex-shrink: 0;
  color: rgb(var(--c-accent));
}
.conversation-picker__label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.conversation-picker__chev {
  flex-shrink: 0;
  color: rgb(var(--c-txt3));
  transition: transform 0.18s ease;
}
.conversation-picker--open .conversation-picker__chev {
  transform: rotate(180deg);
}
.conversation-picker__panel {
  z-index: 70;
  display: flex;
  max-height: min(420px, calc(100vh - 24px));
  flex-direction: column;
  overflow: hidden;
  border: 1px solid rgb(var(--c-line) / 0.9);
  border-radius: 14px;
  background: rgb(var(--c-elevated));
  padding: 8px;
  box-shadow: 0 16px 44px rgb(0 0 0 / 0.22), 0 3px 10px rgb(0 0 0 / 0.08);
  animation: conversation-picker-in 0.16s cubic-bezier(0.2, 0.7, 0.2, 1) both;
}
:global(html.light .conversation-picker__panel) {
  background: rgb(var(--c-surface));
  box-shadow: 0 16px 44px rgb(48 36 85 / 0.09), 0 3px 10px rgb(48 36 85 / 0.035);
}
.conversation-picker__heading { flex-shrink: 0; }
.conversation-picker__search-wrap {
  position: relative;
  margin-bottom: 6px;
  flex-shrink: 0;
}
.conversation-picker__search-icon {
  position: absolute;
  left: 10px;
  top: 9px;
  color: rgb(var(--c-txt3));
  pointer-events: none;
}
.conversation-picker__search {
  width: 100%;
  height: 32px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 8px;
  background: rgb(var(--c-surface));
  color: rgb(var(--c-txt));
  padding: 0 10px 0 32px;
  font-size: 13px;
  outline: none;
}
.conversation-picker__search:focus {
  border-color: rgb(var(--c-accent));
}
.conversation-picker__list {
  min-height: 0;
  flex: 1 1 auto;
  overflow-y: auto;
  overscroll-behavior: contain;
  touch-action: pan-y;
  -webkit-overflow-scrolling: touch;
}
.conversation-picker__panel--compact .conversation-picker__list {
  max-height: 240px;
  overflow-y: auto;
}
.conversation-picker__panel--compact .conversation-picker__list::-webkit-scrollbar {
  width: 4px;
  height: 4px;
}
.conversation-picker__panel--compact .conversation-picker__list::-webkit-scrollbar-button {
  display: none;
  width: 0;
  height: 0;
}
.conversation-picker__panel--compact .conversation-picker__list::-webkit-scrollbar-corner {
  background: transparent;
}
.conversation-picker__panel--compact .conversation-picker__list::-webkit-scrollbar-track {
  background: transparent;
}
.conversation-picker__panel--compact .conversation-picker__list::-webkit-scrollbar-thumb {
  background: transparent;
  border-radius: 999px;
}
.conversation-picker__panel--compact .conversation-picker__list:hover::-webkit-scrollbar-thumb {
  background: rgb(var(--c-line));
}
.conversation-picker__panel--compact .conversation-picker__list:hover::-webkit-scrollbar-thumb:hover {
  background: rgb(var(--c-line-strong));
}
.conversation-picker__footer {
  margin-top: 4px;
  flex-shrink: 0;
  border-top: 1px solid rgb(var(--c-line) / 0.9);
  padding-top: 4px;
}
.conversation-picker__list :deep([data-picker-opt]),
.conversation-picker__footer :deep([data-picker-opt]) {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 9px;
  min-height: 38px;
  border: 1px solid transparent;
  border-radius: 9px;
  background: transparent;
  padding: 6px 9px;
  color: rgb(var(--c-txt));
  font-size: 13px;
  text-align: left;
  cursor: pointer;
  outline: none;
  transition: background 0.14s ease;
}
.conversation-picker__list :deep([data-picker-opt]:hover),
.conversation-picker__list :deep([data-picker-opt]:focus-visible),
.conversation-picker__footer :deep([data-picker-opt]:hover),
.conversation-picker__footer :deep([data-picker-opt]:focus-visible) {
  background: rgb(var(--c-accent) / 0.07);
}
.conversation-picker__list :deep([data-picker-opt][aria-selected='true']) {
  border-color: rgb(var(--c-accent) / 0.08);
  background: rgb(var(--c-accent) / 0.09);
}
.conversation-picker__list :deep(.conversation-picker-group) {
  padding: 8px 9px 4px;
  color: rgb(var(--c-txt3));
  font-size: 10.5px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}
.conversation-picker__list :deep(.conversation-picker-empty) {
  padding: 18px 10px;
  color: rgb(var(--c-txt3));
  font-size: 12px;
  text-align: center;
}
.conversation-picker__panel--compact {
  border-radius: 12px;
  padding: 6px;
  box-shadow: 0 10px 28px rgb(0 0 0 / 0.18), 0 2px 6px rgb(0 0 0 / 0.06);
}
:global(html.light .conversation-picker__panel--compact) {
  box-shadow: 0 8px 24px rgb(24 24 27 / 0.10), 0 2px 5px rgb(24 24 27 / 0.035);
}
.conversation-picker__panel--compact .conversation-picker__list :deep([data-picker-opt]),
.conversation-picker__panel--compact .conversation-picker__footer :deep([data-picker-opt]) {
  min-height: 34px;
  gap: 9px;
  border-color: transparent;
  border-radius: 6px;
  padding: 6px 8px;
  font-size: 13px;
  line-height: 20px;
}
.conversation-picker__panel--compact .conversation-picker__list :deep(.conversation-model-option) {
  box-sizing: border-box;
  height: 48px;
  min-height: 48px;
  max-height: 48px;
  padding: 0 8px;
}
.conversation-picker__panel--compact .conversation-picker__list :deep([data-picker-opt][aria-selected='true']) {
  border-color: transparent;
  background: transparent;
}
.conversation-picker__panel--compact .conversation-picker__list :deep([data-picker-opt]:hover),
.conversation-picker__panel--compact .conversation-picker__list :deep([data-picker-opt]:focus-visible),
.conversation-picker__panel--compact .conversation-picker__footer :deep([data-picker-opt]:hover),
.conversation-picker__panel--compact .conversation-picker__footer :deep([data-picker-opt]:focus-visible) {
  background: rgb(var(--c-txt) / 0.035);
}
.conversation-picker__panel--compact .conversation-picker__list :deep([data-picker-opt]:focus-visible),
.conversation-picker__panel--compact .conversation-picker__footer :deep([data-picker-opt]:focus-visible) {
  outline: 1.5px solid rgb(var(--c-accent) / 0.45);
  outline-offset: -2px;
}
.conversation-picker__panel--compact .conversation-picker__list :deep([data-picker-opt]:disabled) {
  cursor: not-allowed;
  opacity: 0.45;
}
.conversation-picker__panel--compact .conversation-picker__footer {
  margin-top: 5px;
  padding-top: 5px;
}
@keyframes conversation-picker-in {
  from {
    opacity: 0;
    transform: translateY(-4px) scale(0.985);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
@media (prefers-reduced-motion: reduce) {
  .conversation-picker__panel {
    animation: none;
  }
}
@media (max-width: 520px) {
  .conversation-picker {
    max-width: none;
  }
}
</style>
