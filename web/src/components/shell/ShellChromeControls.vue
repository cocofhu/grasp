<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '../ui/Icon.vue'
import LangSelect from '../ui/LangSelect.vue'
import StatusMetrics from './StatusMetrics.vue'
import { theme, toggleTheme } from '@/lib/shared/theme'
import { isDraining } from '@/lib/composables/useShutdownState'
import { requestNotificationsPageReset } from '@/lib/composables/useNotificationsPageEntry'
import { locale, setLocale, type AppLocale } from '@/lib/shared/locale'
import { relTime } from '@/lib/shared/format'
import { useSessionNotifications } from '@/lib/conversation/useSessionNotifications'

/** Avoid stopPolling when a sibling chrome instance (sidebar + drawer) remains mounted. */
let chromePollMounts = 0

const props = withDefaults(
  defineProps<{
    /** bar = horizontal (e2e harness); sidebar = compact stack in nav chrome */
    layout?: 'bar' | 'sidebar'
  }>(),
  { layout: 'sidebar' },
)

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const panelOpen = ref(false)
const bellWrapEl = ref<HTMLElement | null>(null)
const panelStyle = ref<Record<string, string>>({})

const {
  previewItems,
  remainingCount,
  unreadCount,
  notificationMotionKey,
  hasUnreadFailed,
  badgeLabel,
  markAllRead,
  startPolling,
  stopPolling,
} = useSessionNotifications()

const themeTitle = computed(() =>
  t(theme.value === 'dark' ? 'shell.theme.toLight' : 'shell.theme.toDark'),
)

const metricsVariant = computed(() => (props.layout === 'sidebar' ? 'compact' : 'auto'))

watch(
  () => route.path,
  () => {
    panelOpen.value = false
  },
)

function onLocaleSelect(v: AppLocale) {
  void setLocale(v)
}

function placePanel() {
  const root = bellWrapEl.value
  if (!root) return
  const rect = root.getBoundingClientRect()
  const width = Math.min(380, window.innerWidth - 16)
  let left = rect.right - width
  if (left < 8) left = 8
  if (left + width > window.innerWidth - 8) left = window.innerWidth - width - 8
  const spaceBelow = window.innerHeight - rect.bottom - 12
  const preferBelow = spaceBelow >= 220 || spaceBelow >= rect.top
  if (preferBelow) {
    panelStyle.value = {
      position: 'fixed',
      top: `${Math.round(rect.bottom + 6)}px`,
      left: `${Math.round(left)}px`,
      width: `${width}px`,
    }
  } else {
    panelStyle.value = {
      position: 'fixed',
      bottom: `${Math.round(window.innerHeight - rect.top + 6)}px`,
      left: `${Math.round(left)}px`,
      width: `${width}px`,
    }
  }
}

async function togglePanel() {
  panelOpen.value = !panelOpen.value
  if (panelOpen.value) {
    await nextTick()
    placePanel()
  }
}

function closePanel() {
  panelOpen.value = false
}

function onDocClick(ev: MouseEvent) {
  if (!panelOpen.value) return
  const root = bellWrapEl.value
  const panel = document.querySelector('[data-testid="session-notifications-panel"]')
  const t = ev.target
  if (!(t instanceof Node)) return
  if (root?.contains(t) || panel?.contains(t)) return
  closePanel()
}

function onDocKeydown(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && panelOpen.value) {
    closePanel()
  }
}

function onResize() {
  if (panelOpen.value) placePanel()
}

function statusLabel(status: string) {
  return status === 'failed'
    ? t('common.status.failed')
    : t('common.status.completed')
}

function itemTitle(item: {
  title: string
  titleNeutral?: boolean
  sessionId: string
  status: 'completed' | 'failed'
}) {
  if (item.titleNeutral) {
    return t('shell.notifications.neutralTitle', {
      name: item.sessionId,
      status: statusLabel(item.status),
    })
  }
  return item.title
}

function itemContext(item: { sessionId: string; title: string }) {
  const wf = item.title
  return wf ? `${wf} · ${item.sessionId}` : item.sessionId
}

async function onItemClick() {
  closePanel()
  requestNotificationsPageReset()
  await router.push({ path: '/notifications' })
}

function onMarkAllRead() {
  markAllRead()
}

function viewAll() {
  closePanel()
  requestNotificationsPageReset()
  void router.push({ path: '/notifications' })
}

onMounted(() => {
  chromePollMounts += 1
  if (chromePollMounts === 1) startPolling()
  document.addEventListener('click', onDocClick)
  document.addEventListener('keydown', onDocKeydown)
  window.addEventListener('resize', onResize)
})

onBeforeUnmount(() => {
  chromePollMounts = Math.max(0, chromePollMounts - 1)
  if (chromePollMounts === 0) stopPolling()
  document.removeEventListener('click', onDocClick)
  document.removeEventListener('keydown', onDocKeydown)
  window.removeEventListener('resize', onResize)
})

defineExpose({
  panelOpen,
  togglePanel,
})
</script>

<template>
  <div
    class="shell-chrome-controls"
    data-testid="shell-chrome-controls"
    :data-layout="layout"
    :class="
      layout === 'bar'
        ? 'flex items-center gap-3'
        : 'flex flex-col gap-2.5'
    "
  >
    <StatusMetrics :variant="metricsVariant" />

    <div
      :class="
        layout === 'bar'
          ? 'flex items-center gap-3'
          : 'flex items-center gap-0.5'
      "
    >
      <span
        v-if="isDraining()"
        class="rounded-md inline-flex items-center gap-1.5 border border-warn/45 bg-warn/10 px-2.5 py-1 text-xs font-medium text-warn"
        :title="t('shell.shutdown.drainingTitle')"
      >
        <span class="inline-flex h-1.5 w-1.5 animate-pulse rounded-full bg-warn" />
        {{ t('shell.shutdown.draining') }}
      </span>
      <LangSelect
        :model-value="locale"
        :variant="layout === 'sidebar' ? 'ghost' : 'default'"
        @update:model-value="onLocaleSelect"
      />
      <span v-if="layout === 'sidebar'" class="min-w-0 flex-1" aria-hidden="true" />
      <button
        type="button"
        class="shell-theme-toggle flex items-center justify-center rounded-md text-txt2 transition hover:bg-elevated hover:text-txt focus-visible:bg-elevated focus-visible:text-txt motion-reduce:transition-none"
        :class="layout === 'sidebar' ? 'h-8 w-8' : 'h-9 w-9'"
        :title="themeTitle"
        data-testid="shell-theme-toggle"
        @click="toggleTheme"
      >
        <span class="shell-theme-icon-stack" aria-hidden="true">
          <span
            class="shell-theme-icon shell-theme-icon-moon"
            :class="{ 'is-active': theme !== 'dark' }"
            data-testid="shell-theme-icon-moon"
          >
            <Icon name="moon" :interactive="theme !== 'dark'" :size="layout === 'sidebar' ? 16 : 18" />
          </span>
          <span
            class="shell-theme-icon shell-theme-icon-sun"
            :class="{ 'is-active': theme === 'dark' }"
            data-testid="shell-theme-icon-sun"
          >
            <Icon name="sun" :interactive="theme === 'dark'" :size="layout === 'sidebar' ? 16 : 18" />
          </span>
        </span>
      </button>
      <div ref="bellWrapEl" class="relative">
        <button
          type="button"
          class="relative flex items-center justify-center text-txt2 hover:bg-elevated hover:text-txt"
          :class="[
            layout === 'sidebar' ? 'h-8 w-8' : 'h-9 w-9',
            panelOpen ? 'bg-elevated text-txt' : '',
          ]"
          data-testid="session-notifications-bell"
          :aria-label="t('shell.notifications.title')"
          aria-haspopup="true"
          :aria-expanded="panelOpen ? 'true' : 'false'"
          @click.stop="togglePanel"
        >
          <Icon name="bell" :motion-key="notificationMotionKey" :size="layout === 'sidebar' ? 16 : 18" />
          <span
            v-if="badgeLabel"
            :key="badgeLabel"
            class="shell-unread-badge absolute inline-flex items-center justify-center font-bold leading-none text-white"
            :class="[
              layout === 'sidebar'
                ? 'force-radius-full right-[3px] top-[3px] h-3.5 min-w-3.5 rounded-full px-[3px] text-[9px] shadow-[0_0_0_1.5px_rgb(var(--c-surface))]'
                : 'right-0.5 top-0.5 h-4 min-w-4 px-1 text-[10px]',
              hasUnreadFailed ? 'bg-err' : 'bg-accent',
            ]"
            data-testid="session-notifications-badge"
          >{{ badgeLabel }}</span>
        </button>
      </div>
    </div>

    <Teleport to="body">
      <div
        v-if="panelOpen"
        class="session-notifications-panel z-[60] flex max-h-[min(420px,70vh)] flex-col rounded-xl border border-line bg-surface p-1.5"
        role="menu"
        :aria-label="t('shell.notifications.title')"
        data-testid="session-notifications-panel"
        :style="panelStyle"
        @click.stop
      >
        <div class="mb-1 flex min-h-[40px] items-center justify-between gap-2 border-b border-line px-2 pb-1.5 pt-0.5">
          <h3 class="m-0 text-[13px] font-medium text-txt">{{ t('shell.notifications.title') }}</h3>
          <div class="flex items-center gap-2">
            <span v-if="unreadCount > 0" class="text-[11px] tabular-nums text-txt3" data-testid="session-notifications-unread">
              {{ t('shell.notifications.unreadCount', { n: unreadCount }) }}
            </span>
            <button
              v-if="unreadCount > 0"
              type="button"
              class="session-notifications-action rounded-[7px] border-0 bg-transparent px-2 py-1 text-[11px] text-txt2"
              data-testid="session-notifications-mark-all"
              @click="onMarkAllRead"
            >
              {{ t('shell.notifications.markAllRead') }}
            </button>
          </div>
        </div>

        <div class="min-h-0 flex-1 overflow-auto">
          <div
            v-if="!previewItems.length"
            class="px-5 py-9 text-center"
            data-testid="session-notifications-empty"
          >
            <p class="m-0 text-[13px] text-txt2">{{ t('shell.notifications.empty') }}</p>
            <p class="mt-1.5 text-xs text-txt3">{{ t('shell.notifications.emptyHint') }}</p>
            <p class="mt-1.5 text-xs text-txt3">{{ t('shell.notifications.emptySessionsHint') }}</p>
          </div>
          <button
            v-for="item in previewItems"
            :key="item.sessionId"
            type="button"
            class="session-notifications-action relative block w-full rounded-[7px] py-2 pl-2 pr-6 text-left"
            data-testid="session-notifications-item"
            :data-session-id="item.sessionId"
            :data-status="item.status"
            :data-unread="item.unread ? 'true' : 'false'"
            :data-before-baseline="item.beforeBaseline ? 'true' : 'false'"
            @click="onItemClick()"
          >
            <span
              v-if="item.unread"
              class="absolute right-2.5 top-[15px] h-1.5 w-1.5 rounded-full bg-accent"
              data-testid="session-notifications-unread-dot"
              aria-hidden="true"
            />
            <div
              class="mb-0.5 truncate text-[13px]"
              :class="item.unread ? 'font-medium text-txt' : 'text-txt2'"
              data-testid="session-notifications-title"
            >{{ itemTitle(item) }}</div>
            <div class="truncate text-[11px] text-txt3" data-testid="session-notifications-meta">
              <span
                :class="item.status === 'failed' ? 'text-err' : ''"
                data-testid="session-notifications-status"
              >{{ statusLabel(item.status) }}</span>
              · {{ itemContext(item) }}
              · {{ relTime(item.finishedApprox || item.startedAt) }}
              <template v-if="item.beforeBaseline">
                ·
                <span data-testid="session-notifications-before-baseline">{{
                  t('shell.notifications.beforeBaseline')
                }}</span>
              </template>
            </div>
          </button>
        </div>

        <div class="mt-1 flex flex-col gap-0.5 border-t border-line pt-1">
          <div
            v-if="remainingCount > 0"
            class="px-2 pt-1 text-[11px] text-txt3"
            data-testid="session-notifications-more"
          >
            {{ t('shell.notifications.moreHint', { n: remainingCount }) }}
          </div>
          <button
            type="button"
            class="session-notifications-action flex h-9 w-full items-center rounded-[7px] border-0 bg-transparent px-2 text-left text-[13px] text-txt2"
            data-testid="session-notifications-view-all"
            @click="viewAll"
          >
            {{ t('shell.notifications.viewAll') }}
          </button>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
/*
 * Sidebar and bar share one stack.
 * Inactive moon sits at rotate(-90deg) scale(0.55); inactive sun at
 * rotate(90deg) scale(0.55); the active icon is upright at scale(1).
 * Opacity and transform run 280ms ease. Without a view transition this
 * transition is what the user sees. With one, each icon is snapshotted
 * on its own and global.css plays the same spin on the visible layer.
 * Reduced motion paints the active icon immediately.
 * Unread badge pops only when its visible text mounts or changes (the
 * label is the Vue key). Removing it does not play a leave animation.
 */
.shell-theme-icon-stack {
  position: relative;
  display: inline-flex;
  width: 1.125rem;
  height: 1.125rem;
  align-items: center;
  justify-content: center;
}

.shell-theme-icon {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  opacity: 0;
  transform: rotate(-90deg) scale(0.55);
  transition:
    opacity 280ms ease,
    transform 280ms ease;
  pointer-events: none;
  view-transition-name: match-element;
}

.shell-theme-icon-moon {
  view-transition-class: theme-icon-moon;
}

.shell-theme-icon-sun {
  transform: rotate(90deg) scale(0.55);
  view-transition-class: theme-icon-sun;
}

.shell-theme-icon.is-active {
  opacity: 1;
  transform: rotate(0deg) scale(1);
}

/*
 * Hover glyphs rotate the path, not this stack. theme-vt-capture already
 * freezes the stack transform so snapshots stay upright; drop a mid-hover
 * tilt in the same window so it is not baked into the 280ms cross-fade.
 * Only the visible icon is interactive, so the hidden glyph never tilts.
 */
html.theme-vt-capture .shell-theme-icon :deep(.app-icon path) {
  animation: none !important;
}

/* Same popover shell and rows as SidebarAccountMenu (surface, line, 12px, 7px rows). */
.session-notifications-panel {
  box-shadow: 0 10px 32px rgb(0 0 0 / .12);
}
.session-notifications-action {
  transition: background-color 140ms ease, color 140ms ease;
}
.session-notifications-action:hover {
  background: rgb(var(--c-txt) / .05);
  color: rgb(var(--c-txt));
}
.session-notifications-action:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / .55);
  outline-offset: -2px;
}

.shell-unread-badge {
  animation: shell-badge-pop 280ms ease;
}

@keyframes shell-badge-pop {
  from {
    opacity: 0;
    transform: scale(0.55);
  }
  to {
    opacity: 1;
    transform: scale(1);
  }
}

@media (prefers-reduced-motion: reduce) {
  .shell-theme-icon {
    transition: none;
    transform: rotate(0deg) scale(1);
  }

  .shell-theme-icon:not(.is-active) {
    opacity: 0;
  }

  .session-notifications-action {
    transition: none;
  }

  .shell-unread-badge {
    animation: none;
    transition: none;
    opacity: 1;
    transform: scale(1);
  }
}
</style>
