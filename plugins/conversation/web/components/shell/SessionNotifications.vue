<script lang="ts">
// The desktop sidebar and the mobile drawer can both be mounted.
let chromePollMounts = 0
</script>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { requestNotificationsPageReset } from '../../contracts/useNotificationsPageEntry'

import { relTime } from '@/plugins/api/shared/format'
import { notificationStatus, useNotificationLabels, useSessionNotifications } from '../../contracts/useSessionNotifications'

withDefaults(
  defineProps<{
    layout?: 'bar' | 'sidebar'
  }>(),
  { layout: 'sidebar' },
)

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { itemTitle, statusLabel } = useNotificationLabels()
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
  refresh,
  loading,
  previewError,
  writeError,
  startPolling,
  stopPolling,
} = useSessionNotifications()

watch(
  () => route.path,
  () => {
    panelOpen.value = false
  },
)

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
        <p v-if="writeError" role="alert" class="px-3 py-2 text-xs text-err">{{ t('shell.notifications.saveError') }}</p>
        <div v-if="previewError" role="alert" class="flex items-center justify-center gap-2 py-4 text-xs">
          {{ t('shell.notifications.loadError') }}
          <button type="button" class="text-accent" data-testid="session-notifications-retry" @click="refresh()">
            {{ t('common.loading.retry') }}
          </button>
        </div>
        <p v-else-if="loading && !previewItems.length" role="status" class="p-4 text-center text-sm">{{ t('pages.notifications.loading') }}</p>
        <div
          v-else-if="!previewItems.length"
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
          :data-status="notificationStatus(item.status)"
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
              :class="notificationStatus(item.status) === 'failed' ? 'text-err' : ''"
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
</template>

<style scoped>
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
