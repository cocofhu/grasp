<script setup lang="ts">
import SideChatTabs from '../conversation/SideChatTabs.vue'
import type { SideChats } from '../../lib/conversation/useSideChats'
import { sidebarKey, type SidebarStage } from '../../contracts/sidebar'
import { computed, shallowRef, nextTick, onBeforeUnmount, onMounted, provide, ref, watch, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPanelExtension from './ConversationPanelExtension.vue'
import ConversationToolbarWidgets from './ConversationToolbarWidgets.vue'
import { getFeatures } from '@/plugins/api/features'
import type { Artifact } from '@/plugins/api/shared/types'
import { CONVERSATION_PANEL_SHOWN_EVENT, conversationPanelVisibleKey } from '../../contracts/conversationArtifacts'
import { conversationPanels, type ConversationPanelMode } from '../../lib/chat/conversationPanelRegistry'
import { resolveConversationToolbar, type ConversationToolbarContext } from '../../contracts/conversationToolbarRegistry'
import { useBreakpoint } from '@/plugins/api/composables/useBreakpoint'
import { mobileNavAvailable, openMobileNav, useInlineMobileNav } from '@/plugins/api/shared/mobileNav'

const props = withDefaults(defineProps<{
  title?: string
  /**
   * Current session's display name. Omit to keep the fixed 「对话」 label.
   * Pass '' while the session name is loading:
   * the heading shows the same placeholder bar as an untitled sidebar row.
   */
  sessionName?: string
  sessionId?: string
  artifacts?: Artifact[]
  scopeKey: string
  storageKey?: string
  panelWidth?: number
  panelEnabled?: boolean
  nested?: boolean
  sideChat?: boolean
  chats?: SideChats
  showToolbar?: boolean
  toolbar?: ConversationToolbarContext
  /** Sandbox stage with an icon-only toolbar. */
  splitModes?: boolean
  /** Keep the open flag across scope changes. The parent owns that session switch. */
  retainOpen?: boolean
}>(), { title: '', storageKey: 'grasp.conversation.panelWidth', panelWidth: 440, panelEnabled: true, showToolbar: true, splitModes: false, retainOpen: false })
const emit = defineEmits<{ leaveSide: [] }>()
const stage = shallowRef<SidebarStage>()
provide(sidebarKey, { stage })
// A chat-only host can still show the side chat without a stage.
const drawerOpen = defineModel<boolean>('open', { default: false })
const open = computed(() => !!props.sideChat || drawerOpen.value)
const mode = defineModel<ConversationPanelMode | null>('mode', { default: null })
provide(conversationPanelVisibleKey, computed(() => !props.sideChat && drawerOpen.value && props.panelEnabled))
const { t } = useI18n()
const { isMobile } = useBreakpoint()
const inlineNav = computed(() => !props.nested && props.showToolbar && isMobile.value && mobileNavAvailable.value)
useInlineMobileNav(inlineNav)
const root = ref<HTMLElement | null>(null)
const main = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const panelToggles = new Map<ConversationPanelMode, HTMLButtonElement>()
let hiddenSide = ''
const pressedToggle = ref<ConversationPanelMode | null>(null)
const closeButton = ref<HTMLButtonElement | null>(null)
const SASH_WIDTH = 4
const SNAP_DISTANCE = 16
const COVER_STORAGE = 'cover'

const canvasWidth = ref(0)
const preferredWidth = ref(props.panelWidth)
const covered = ref(false)
const dragging = ref(false)
const measured = computed(() => canvasWidth.value > 0)
const compact = computed(() => measured.value && canvasWidth.value < 800)
const maxWidth = computed(() => Math.max(0, Math.round(canvasWidth.value - SASH_WIDTH)))
const width = computed(() => {
  if (covered.value && measured.value) return maxWidth.value
  const preferred = Number.isFinite(preferredWidth.value) && preferredWidth.value > 0 ? preferredWidth.value : props.panelWidth
  return measured.value ? Math.min(maxWidth.value, preferred) : preferred
})
const ariaMax = computed(() => (measured.value ? maxWidth.value : props.panelWidth))
const suppressChat = computed(() => props.panelEnabled && open.value && (compact.value || covered.value))
const chatCovered = computed(() => covered.value && open.value && props.panelEnabled && !compact.value)
const mastheadInert = computed(() => props.panelEnabled && open.value && compact.value)
const sessionNameProvided = computed(() => props.sessionName !== undefined)
const sessionNameLabel = computed(() => (props.sessionName ?? '').trim())
const sessionNamePending = computed(() => sessionNameProvided.value && !sessionNameLabel.value)
const activePanel = computed(() =>
  (props.splitModes && mode.value && conversationPanels[mode.value]) || conversationPanels.artifacts || conversationPanels.resources,
)
const panelTitle = computed(() => props.sideChat ? t('pages.conversation.sideChat.title') : (!props.splitModes && props.title) || t(props.splitModes && activePanel.value.id === 'artifacts' ? activePanel.value.tipKey : activePanel.value.titleKey))
const headingIcon = computed(() => props.splitModes ? activePanel.value.icon : 'artifact')
const artifactPanelOpen = computed(() => !props.sideChat && drawerOpen.value && (!props.splitModes || mode.value === 'artifacts'))
const unreadCount = ref(0)
const panelControls = computed(() => resolveConversationToolbar({
  surface: props.toolbar?.surface ?? 'conversation',
  panelEnabled: props.panelEnabled,
  splitModes: props.splitModes,
}).panels.filter(panel => !panel.extension || props.sessionId).map(panel => {
  const split = props.splitModes
  const combined = split && panel.id === 'artifacts'
  const active = (!props.sideChat || combined) && (split ? mode.value === panel.id : open.value)
  const panelOpen = open.value && active
  const count = panel.badge?.count({ artifactEdits: unreadCount.value }) ?? 0
  return {
    id: panel.id,
    component: panel.toggle,
    register: (value: Element | ComponentPublicInstance | null) => setPanelToggle(panel.id, value),
    bindings: {
      icon: split ? panel.icon : 'chat-artifacts',
      testId: panel.testId,
      split,
      active,
      label: panel.badge?.ariaLabel({
        open: panelOpen,
        count,
        openLabel: t(combined ? 'pages.conversationWorkspace.openSidebar' : panel.openKey),
        closeLabel: t(combined ? 'pages.conversationWorkspace.closeSidebar' : panel.closeKey),
        translate: (key, params) => params ? t(key, params) : t(key),
      }) ?? t(active ? panel.closeKey : panel.openKey),
      title: split ? t(panel.tipKey) : undefined,
      text: split ? undefined : t(panel.titleKey),
      badge: panel.badge && { component: panel.badge.component, count, panelOpen },
      onClick: split ? () => toggleMode(panel.id) : togglePanel,
    },
  }
}))
watch([() => props.scopeKey, () => props.artifacts], ([scope, current], [previousScope, previous]) => {
  if (scope !== previousScope || !props.showToolbar || !props.panelEnabled || artifactPanelOpen.value) return
  unreadCount.value += getFeatures().artifacts?.changedArtifacts(previous, current) ?? 0
})
let observer: ResizeObserver | undefined
let returnFocus: HTMLElement | null = null
let pointerStart = 0
let pointerWidth = 0

function readWidth() {
  try {
    const raw = localStorage.getItem(props.storageKey)
    if (raw === COVER_STORAGE) {
      covered.value = true
      preferredWidth.value = props.panelWidth
      return
    }
    const value = Number(raw)
    covered.value = false
    preferredWidth.value = raw && Number.isFinite(value) && value > SNAP_DISTANCE ? value : props.panelWidth
  } catch {
    covered.value = false
    preferredWidth.value = props.panelWidth
  }
}
function saveWidth() {
  if (props.sideChat && !props.chats && covered.value) return
  try {
    if (covered.value) {
      localStorage.setItem(props.storageKey, COVER_STORAGE)
      return
    }
    const stored = width.value
    if (!(stored > 0)) return
    localStorage.setItem(props.storageKey, String(stored))
  } catch { /* private storage */ }
}
function defaultOpenWidth() {
  if (!measured.value) return props.panelWidth
  return Math.min(props.panelWidth, maxWidth.value)
}

// Keep the same passage visible when opening a pane changes line wrapping.
function capturePassage(): (() => void) | undefined {
  const scroll = main.value?.querySelector<HTMLElement>('[data-conversation-scroll]')
  if (!scroll) return
  const nearBottom = scroll.scrollHeight - scroll.scrollTop - scroll.clientHeight < 56
  const viewportTop = scroll.getBoundingClientRect().top
  const anchor = Array.from(scroll.querySelectorAll<HTMLElement>('[data-chat-anchor]')).find(el => el.getBoundingClientRect().bottom > viewportTop)
  const offset = anchor ? anchor.getBoundingClientRect().top - viewportTop : 0
  const top = scroll.scrollTop
  return () => {
    if (!scroll.isConnected) return
    if (nearBottom) scroll.scrollTop = scroll.scrollHeight
    else if (anchor?.isConnected) scroll.scrollTop += anchor.getBoundingClientRect().top - scroll.getBoundingClientRect().top - offset
    else scroll.scrollTop = top
  }
}
function restorePassage(restore?: () => void) { void nextTick(() => restore?.()) }
function dismiss(forgetWidth: boolean) {
  if (props.sideChat && !props.chats) return emit('leaveSide')
  if (props.chats?.active.value) {
    // A collapsed sidebar should not leave a deep link that reopens on reload.
    hiddenSide = props.chats.active.value
    props.chats.home()
  }
  if (forgetWidth || covered.value) {
    covered.value = false
    if (forgetWidth) preferredWidth.value = defaultOpenWidth()
    saveWidth()
  }
  dragging.value = false
  drawerOpen.value = false
  if (props.splitModes) mode.value = null
}
function close() { dismiss(false) }
function hidePanel() { dismiss(true) }
function togglePanel() {
  if (open.value) close()
  else drawerOpen.value = true
}
function toggleMode(next: ConversationPanelMode) {
  pressedToggle.value = next
  if (props.sideChat && !props.chats) {
    emit('leaveSide')
    mode.value = next
    drawerOpen.value = true
  } else if (mode.value === next) close()
  else {
    if (next === 'artifacts' && hiddenSide && props.chats?.tabs.value.includes(hiddenSide)) {
      props.chats.open(hiddenSide)
    }
    mode.value = next
    drawerOpen.value = true
  }
}
function setPanelToggle(id: ConversationPanelMode, value: Element | ComponentPublicInstance | null) {
  const element = value && '$el' in value ? value.$el : value
  if (element instanceof HTMLButtonElement) panelToggles.set(id, element)
  else panelToggles.delete(id)
}
function onSearchKey(event: KeyboardEvent) {
  if (event.key !== '/' || event.defaultPrevented || event.ctrlKey || event.altKey || event.metaKey || event.isComposing) return
  if (!stage.value || !props.chats || !open.value || activePanel.value.extension) return
  if ((event.target as Element)?.closest('input, textarea, select, [contenteditable], [role="textbox"]')) return
  event.preventDefault()
  if (props.sideChat) props.chats.home()
  stage.value.newTab()
}
function onPanelKeydown(event: KeyboardEvent) {
  if (event.defaultPrevented) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    close()
  } else if (compact.value && event.key === 'Tab') {
    const controls = Array.from(panel.value?.querySelectorAll<HTMLElement>('button:not(:disabled), a[href], input:not(:disabled), textarea:not(:disabled), select:not(:disabled), iframe, [tabindex="0"]') || []).filter(el => el.getClientRects().length)
    const first = controls[0]
    const last = controls.at(-1)
    if (first && event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus() }
    else if (last && !event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
  }
}
function startResize(event: PointerEvent) {
  if (event.button !== 0) return
  pointerStart = event.clientX
  pointerWidth = width.value
  dragging.value = true
  ;(event.currentTarget as HTMLElement).setPointerCapture?.(event.pointerId)
  event.preventDefault()
}
function commitWidth(next: number) {
  if (!Number.isFinite(next)) return
  const rounded = Math.round(next)
  if (!measured.value) {
    if (rounded > SNAP_DISTANCE) {
      covered.value = false
      preferredWidth.value = rounded
    }
    return
  }
  const max = maxWidth.value
  if (max - rounded <= SNAP_DISTANCE) {
    covered.value = true
    return
  }
  if (rounded <= SNAP_DISTANCE) {
    hidePanel()
    return
  }
  covered.value = false
  preferredWidth.value = Math.min(rounded, max)
}
function resize(event: PointerEvent) {
  if (!dragging.value) return
  const restore = capturePassage()
  commitWidth(pointerWidth + pointerStart - event.clientX)
  restorePassage(restore)
}
function endResize() {
  if (!dragging.value) return
  dragging.value = false
  saveWidth()
}
function coverPanel() {
  if (!measured.value) return
  covered.value = true
}
function toggleCoverage() {
  if (!covered.value) coverPanel()
  else {
    covered.value = false
    saveWidth()
  }
}
function resizeByKey(event: KeyboardEvent) {
  const key = event.key
  if (key !== 'ArrowLeft' && key !== 'ArrowRight' && key !== 'Home' && key !== 'End' && key !== 'Enter') return
  event.preventDefault()
  const restore = capturePassage()
  if (key === 'Home') hidePanel()
  else if (key === 'End') coverPanel()
  else if (key === 'Enter') {
    covered.value = false
    preferredWidth.value = defaultOpenWidth()
  } else commitWidth(key === 'ArrowLeft' ? width.value + 24 : width.value - 24)
  if (open.value) saveWidth()
  restorePassage(restore)
}
watch(artifactPanelOpen, value => { if (value) unreadCount.value = 0 }, { flush: 'sync' })
watch(() => props.sideChat, async active => {
  if (!props.chats) readWidth()
  if (active) {
    if (!props.chats) covered.value = false
    await nextTick()
    if (compact.value) panel.value?.querySelector('button')?.focus()
  } else if (drawerOpen.value) {
    void nextTick(() => window.dispatchEvent(new CustomEvent(CONVERSATION_PANEL_SHOWN_EVENT)))
  }
})
function focusBack() {
  const target = closeButton.value ?? panel.value?.querySelector('button')
  target?.focus()
}
watch(open, async value => {
  const restore = capturePassage()
  if (value) hiddenSide = ''
  if (value) returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  await nextTick()
  restore?.()
  if (value && compact.value) focusBack()
  if (!value) {
    const fallback = panelToggles.get(props.splitModes ? pressedToggle.value ?? activePanel.value.id : 'artifacts')
    const target = returnFocus?.isConnected ? returnFocus : fallback
    target?.focus({ preventScroll: true })
  }
})
watch(open, (value, prev) => {
  if (!value || prev !== false) return
  // Drawer was display:none while the preview stayed mounted. Tell it to repaint after layout.
  void nextTick(() => window.dispatchEvent(new CustomEvent(CONVERSATION_PANEL_SHOWN_EVENT)))
})
watch(drawerOpen, (value) => {
  if (!props.splitModes) return
  if (!value) {
    if (mode.value) mode.value = null
  } else if (!mode.value || !conversationPanels[mode.value]) mode.value = activePanel.value.id
})
watch(mode, (value) => {
  if (!props.splitModes) return
  const shouldOpen = value != null
  if (drawerOpen.value !== shouldOpen) drawerOpen.value = shouldOpen
})
watch(() => props.scopeKey, () => {
  if (!props.retainOpen) {
    drawerOpen.value = false
    if (props.splitModes) mode.value = null
  }
  unreadCount.value = 0
  dragging.value = false
  hiddenSide = ''
  returnFocus = null
})
watch(() => props.storageKey, readWidth)
watch(() => props.panelEnabled, enabled => { if (!enabled) { drawerOpen.value = false; unreadCount.value = 0 } })
watch(compact, async value => {
  if (value && open.value) {
    await nextTick()
    focusBack()
  }
})
onMounted(() => {
  canvasWidth.value = root.value?.clientWidth || window.innerWidth
  readWidth()
  if (props.sideChat && !props.chats) covered.value = false
  if (covered.value && props.panelEnabled && !open.value) drawerOpen.value = true
  if (typeof ResizeObserver !== 'undefined' && root.value) {
    observer = new ResizeObserver(([entry]) => {
      if (!entry || entry.contentRect.width === canvasWidth.value) return
      const restore = capturePassage()
      canvasWidth.value = entry.contentRect.width
      restorePassage(restore)
    })
    observer.observe(root.value)
  }
})
onBeforeUnmount(() => { observer?.disconnect() })
defineExpose({ toggleFromArtifactIcon: togglePanel, hidePanel, close })
</script>

<template>
  <div ref="root" class="conversation-workspace chat-thread" @keydown="onSearchKey" :class="{ 'is-compact': compact, 'is-resizing': dragging, 'is-covered': chatCovered }" data-testid="conversation-workspace" :data-panel-open="open && panelEnabled ? 'true' : 'false'">
    <header v-if="showToolbar" class="conversation-toolbar">
      <button v-if="inlineNav" type="button" class="conversation-nav" data-testid="conversation-mobile-nav" :aria-label="t('shell.aria.openNav')" :title="t('shell.aria.openNav')" @click="openMobileNav"><Icon name="menu" :size="18" aria-hidden="true" /></button>
      <slot name="toolbar">
        <slot name="leading" />
        <span class="conversation-heading">
          <slot name="session-icon"><Icon name="chat" :size="15" class="shrink-0" aria-hidden="true" /></slot>
          <span v-if="sessionNamePending" class="conversation-title-skeleton" data-testid="conversation-title-skeleton" aria-hidden="true"><span /></span>
          <span v-else class="min-w-0 truncate" data-testid="conversation-title" :title="sessionNameLabel || undefined">{{ sessionNameLabel || t('pages.conversationWorkspace.conversation') }}</span>
        </span>
        <div class="ml-auto flex shrink-0 items-center gap-2">
          <slot name="actions" />
          <ConversationToolbarWidgets v-if="toolbar" :context="toolbar" />
          <div v-if="panelEnabled && splitModes" class="flex items-center gap-0.5">
            <component v-for="control in panelControls" :key="control.id" :is="control.component" :ref="control.register" v-bind="control.bindings" />
          </div>
          <template v-else-if="panelEnabled">
            <component v-for="control in panelControls" :key="control.id" :is="control.component" :ref="control.register" v-bind="control.bindings" />
          </template>
        </div>
      </slot>
    </header>
    <div class="conversation-body">
      <div class="conversation-chat-column">
        <div v-if="$slots.masthead" class="conversation-masthead" data-testid="conversation-masthead" :inert="mastheadInert ? true : undefined"><slot name="masthead" /></div>
        <div ref="main" class="conversation-main" :inert="suppressChat ? true : undefined" :aria-hidden="suppressChat ? 'true' : undefined" data-testid="conversation-main"><slot /></div>
      </div>
      <div v-if="panelEnabled && open && !compact" role="separator" tabindex="0" aria-orientation="vertical" aria-valuemin="0" :aria-valuemax="ariaMax" :aria-valuenow="width" :aria-label="t('pages.conversationWorkspace.resizePanel')" class="conversation-sash" data-testid="conversation-panel-sash" @pointerdown="startResize" @pointermove="resize" @pointerup="endResize" @pointercancel="endResize" @keydown="resizeByKey" />
      <aside v-if="panelEnabled" v-show="open" ref="panel" class="conversation-panel" :style="compact ? undefined : { width: width + 'px' }" :role="compact ? 'dialog' : 'complementary'" :aria-modal="compact && open ? 'true' : undefined" :aria-label="panelTitle" :data-drawer-mode="sideChat ? 'side-chat' : splitModes ? (mode || 'closed') : undefined" data-testid="conversation-artifact-panel" @keydown="onPanelKeydown">
        <!-- Split drawer: the toolbar toggles already name and close it, so desktop skips this row. -->
        <header v-if="!sideChat && (!splitModes || (compact && (!chats || activePanel.extension)))" class="conversation-panel-heading">
          <Icon v-if="!compact" :name="headingIcon" :size="15" class="shrink-0 text-txt3" />
          <span class="min-w-0 flex-1 truncate text-xs font-medium text-txt2" :title="panelTitle">{{ panelTitle }}</span>
          <button ref="closeButton" type="button" class="conversation-close" data-testid="conversation-panel-close" :aria-label="compact ? t('pages.conversationWorkspace.backToChat') : t(activePanel.closeKey)" @click="close"><Icon :key="compact ? 'back' : 'close'" :name="compact ? 'arrow-left' : 'close'" :size="16" /><span v-if="compact" class="text-xs">{{ t('pages.conversationWorkspace.backToChat') }}</span></button>
        </header>
        <SideChatTabs v-if="chats && !activePanel.extension"
          unified :chats="chats" :stage="stage" :expanded="covered" :compact="compact"
          @back="close" @expand="toggleCoverage" />
        <slot v-if="sideChat" name="side-chat" :compact="compact" :expanded="covered" :expand="toggleCoverage" />
        <component :is="activePanel.component" v-show="!sideChat && !activePanel.extension"><slot name="panel" /></component>
        <ConversationPanelExtension
          v-if="!sideChat && open && activePanel.extension && sessionId"
          :key="JSON.stringify([sessionId, activePanel.id])"
          :component="activePanel.extension"
          :session-id="sessionId"
        />
      </aside>
    </div>
  </div>
</template>

<style scoped>
.conversation-workspace { display: flex; position: relative; min-width: 0; min-height: 0; height: 100%; flex: 1; flex-direction: column; overflow: hidden; background: rgb(var(--c-surface)); }
.conversation-toolbar { display: flex; min-height: 44px; flex: none; align-items: center; gap: 12px; padding: 4px 16px; border-bottom: 1px solid rgb(var(--c-line) / .65); }
.conversation-heading { display: inline-flex; min-width: 0; flex: 1 1 auto; align-items: center; gap: 8px; overflow: hidden; color: rgb(var(--c-txt2)); font-size: 12px; font-weight: 500; }
.conversation-nav { display: inline-flex; width: 44px; height: 44px; flex: none; align-items: center; justify-content: center; margin-left: -12px; margin-right: -8px; border-radius: 10px; color: rgb(var(--c-txt2)); }
.conversation-nav:hover { background: rgb(var(--c-txt) / .05); color: rgb(var(--c-txt)); }
.conversation-nav:focus-visible { outline: 2px solid rgb(var(--c-accent) / .5); outline-offset: 2px; }
.conversation-title-skeleton { display: flex; width: 7.5rem; align-items: center; }
.conversation-title-skeleton > span { display: block; width: 60%; height: 8px; border-radius: 9999px; background: rgb(var(--c-txt) / 0.08); }
.conversation-panel-toggle, .conversation-close { display: inline-flex; min-height: 34px; align-items: center; justify-content: center; gap: 7px; overflow: visible; border: 1px solid transparent; border-radius: 9px; padding: 0 10px; color: rgb(var(--c-txt2)); font-size: 12px; transition: background var(--dur-ui), color var(--dur-ui), border-color var(--dur-ui); }
.conversation-panel-toggle:hover, .conversation-close:hover { background: rgb(var(--c-txt) / .05); color: rgb(var(--c-txt)); }
.conversation-panel-toggle[aria-expanded="true"] { border-color: rgb(var(--c-accent) / .12); background: rgb(var(--c-accent-dim)); color: rgb(var(--c-accent-2)); }
.conversation-panel-toggle:focus-visible, .conversation-close:focus-visible { outline: 2px solid rgb(var(--c-accent) / .5); outline-offset: 2px; }
.conversation-body { display: flex; position: relative; min-width: 0; min-height: 0; flex: 1; overflow: hidden; }
.conversation-chat-column { display: flex; min-width: 0; min-height: 0; flex: 1; flex-direction: column; overflow: hidden; }
.conversation-masthead { flex: none; min-width: 0; }
.conversation-main { display: flex; min-width: 0; min-height: 0; flex: 1; flex-direction: column; overflow: hidden; }
.conversation-panel { display: flex; min-width: 0; min-height: 0; flex: none; flex-direction: column; overflow: hidden; border-left: 1px solid rgb(var(--c-line)); background: rgb(var(--c-surface)); animation: conversation-panel-reveal 160ms ease-out; }
.conversation-panel-heading { display: flex; min-height: 44px; flex: none; align-items: center; gap: 8px; padding: 4px 10px 4px 16px; border-bottom: 1px solid rgb(var(--c-line) / .65); }
.conversation-panel-content { display: flex; min-width: 0; min-height: 0; flex: 1; flex-direction: column; overflow: hidden; }
.conversation-sash { position: relative; width: 4px; flex: none; cursor: col-resize; touch-action: none; background: transparent; }
.conversation-sash:hover, .conversation-sash:focus-visible, .is-resizing .conversation-sash, .is-covered .conversation-sash { background: rgb(var(--c-accent) / .4); outline: 0; }
.is-covered .conversation-chat-column { flex: 0 0 0px; width: 0; overflow: visible; }
.is-covered .conversation-main { flex: 0 0 0px; width: 0; overflow: hidden; visibility: hidden; }
.is-covered .conversation-masthead { position: absolute; z-index: 25; top: 0; left: 4px; width: min(28rem, calc(100% - 3rem)); padding-inline: 8px 12px; background: rgb(var(--c-surface)); visibility: visible; pointer-events: auto; }
.is-resizing { user-select: none; }
.is-compact .conversation-panel { position: absolute; z-index: 20; inset: 0; width: 100%; border-left: 0; }
.is-compact .conversation-panel-heading { padding-inline: 12px; }
.is-compact .conversation-close, .is-compact .conversation-panel-toggle { min-height: 44px; }
@keyframes conversation-panel-reveal { from { opacity: .4; } to { opacity: 1; } }
@media (prefers-reduced-motion: reduce) {
  .conversation-panel-toggle, .conversation-close { transition: none; }
  .conversation-panel { animation: none; }
}
</style>

<style>
/* The desktop sidebar starts at 14px. The conversation page starts at 12px. */
.conversation-pane .conversation-heading {
  color: rgb(var(--c-txt));
  font-size: 15px;
  line-height: 22px;
  gap: 10px;
}
@media (min-width: 768px) {
  .conversation-pane .conversation-toolbar {
    margin-top: 2px;
    min-height: 64px;
    padding-top: 5px; /* Balance the 1px bottom border. */
  }
  .conversation-pane .conversation-heading > button { margin-inline: -2px; }
  .conversation-pane .conversation-heading .session-avatar { width: 28px; height: 28px; }
}
@media (max-width: 767px) {
  .conversation-pane .conversation-toolbar { padding-inline: 0; gap: 4px; }
  .conversation-pane .conversation-nav { margin: 0; }
  .conversation-pane .conversation-heading { font-size: 14px; line-height: 20px; gap: 6px; }
}
/* Give the toolbar the outer gutter, keeping the transcript and composer inset. */
@media (max-width: 345px) {
  .workspace-shell-content:has(.conversation-pane .conversation-nav) { padding-inline: 4px; }
  .conversation-pane .conversation-toolbar:has(.conversation-nav) + .conversation-body { margin-inline: 12px; }
}
@container chat-pane (max-width: 640px) {
  .conversation-pane .conversation-heading > .truncate {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    white-space: normal;
    overflow-wrap: anywhere;
    text-wrap: balance;
  }
}
</style>
