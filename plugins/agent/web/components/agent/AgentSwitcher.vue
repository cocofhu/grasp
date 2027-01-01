<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import AgentSidebar from './AgentSidebar.vue'
import type { ResourceListItem } from '@/components/ui/ResourceList.vue'

defineProps<{ label: string; nodes: ResourceListItem[]; activeKey: string }>()
const emit = defineEmits<{
  (e: 'select', key: string): void
  (e: 'rename', agentName: string): void
  (e: 'delete', agentName: string): void
  (e: 'import'): void
  (e: 'create-agent'): void
  (e: 'export-installation-agents'): void
}>()
const { t } = useI18n()
const open = ref(false)
const root = ref<HTMLElement | null>(null)
const trigger = ref<HTMLButtonElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const list = ref<InstanceType<typeof AgentSidebar> | null>(null)
const panelId = `agent-switcher-${useId().replace(/:/g, '')}`
/** The list's own menus are teleported to <body>; presses inside them still belong to the switcher. */
const LIST_POPUPS = '[data-testid="agent-tree-more-menu"],[data-testid="agent-row-menu"]'

async function show() {
  open.value = true
  await nextTick()
  panel.value?.querySelector<HTMLInputElement>('input[type="search"]')?.focus()
}

function hide(restoreFocus = false) {
  if (!open.value) return
  open.value = false
  list.value?.closeMenus()
  if (restoreFocus) trigger.value?.focus()
}

function toggle() {
  if (open.value) hide()
  else void show()
}

function onSelect(key: string) {
  hide()
  emit('select', key)
}

function onDocumentPointerDown(event: PointerEvent) {
  if (!open.value) return
  const target = event.target
  if (!(target instanceof Node) || root.value?.contains(target)) return
  if (target instanceof Element && target.closest(LIST_POPUPS)) return
  hide()
}

function onDocumentKeydown(event: KeyboardEvent) {
  // The list closes its own menus on Escape first and marks the event handled.
  if (event.key !== 'Escape' || !open.value || event.defaultPrevented) return
  event.preventDefault()
  hide(true)
}

onMounted(() => {
  document.addEventListener('pointerdown', onDocumentPointerDown)
  document.addEventListener('keydown', onDocumentKeydown)
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocumentPointerDown)
  document.removeEventListener('keydown', onDocumentKeydown)
})
</script>
<template>
  <div ref="root" class="flex min-w-0" data-testid="agent-switcher">
    <button
      ref="trigger"
      type="button"
      data-testid="agent-switcher-trigger"
      class="agent-studio-emphasis group inline-flex h-11 min-w-0 items-center gap-2.5 rounded-lg pr-1 text-xl font-medium leading-7 tracking-[0.015em] text-txt"
      :title="label"
      :aria-label="`${label} · ${t('pages.agentStudio.switcher.trigger')}`"
      aria-haspopup="dialog"
      :aria-expanded="open"
      :aria-controls="panelId"
      @click="toggle"
    >
      <span class="min-w-0 truncate">{{ label }}</span>
      <span
        class="grid size-[22px] shrink-0 place-items-center rounded-lg transition-colors"
        :class="open ? 'bg-accent-dim text-accent-2' : 'bg-elevated text-txt2/85 group-hover:bg-overlay group-hover:text-txt'"
      >
        <Icon :interactive="false" name="chevron-down" :size="16" class="transition-transform" :class="{ 'rotate-180': open }" />
      </span>
    </button>
    <div
      v-show="open"
      :id="panelId"
      ref="panel"
      role="dialog"
      :aria-label="t('pages.agentStudio.switcher.trigger')"
      data-testid="agent-switcher-panel"
      class="absolute left-0 top-full z-50 mt-1.5 flex max-h-[min(440px,calc(100dvh-160px))] w-[min(304px,100cqw)] flex-col overflow-hidden rounded-xl border border-line bg-surface shadow-card"
    >
      <AgentSidebar
        ref="list"
        class="min-h-0 flex-1"
        :nodes="nodes"
        :active-key="activeKey"
        @select="onSelect"
        @rename="hide(); emit('rename', $event)"
        @delete="hide(); emit('delete', $event)"
        @import="hide(); emit('import')"
        @create-agent="hide(); emit('create-agent')"
        @export-installation-agents="hide(); emit('export-installation-agents')"
      />
    </div>
  </div>
</template>
