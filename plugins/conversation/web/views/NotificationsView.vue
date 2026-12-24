<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Pagination from '@/components/ui/Pagination.vue'
import { useNotificationsPageEntry } from '../contracts/useNotificationsPageEntry'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { relTime } from '@/plugins/api/shared/format'
import {
  notificationStatus,
  NOTIFICATION_PAGE_SIZE,
  useNotificationLabels,
  useSessionNotifications,
} from '../contracts/useSessionNotifications'
import type { NotificationReadFilter } from '../api/notificationsClient'

type ReadFilter = NotificationReadFilter

const PAGE_SIZE = NOTIFICATION_PAGE_SIZE

const { t } = useI18n()
const { statusLabel, statusIcon, itemTitle } = useNotificationLabels()
const router = useRouter()
const { ready, user } = useAuth()
const { enterNonce } = useNotificationsPageEntry()

const {
  listItems,
  listTotal,
  unreadCount,
  allCount,
  readCount,
  markRead,
  markAllRead,
  refreshPage,
  leavePage,
  pageError,
  writeError,
  pageLoading,
} = useSessionNotifications()

const filter = ref<ReadFilter>('all')
const page = ref(1)

/** Whole-list fade when filter/page changes (g3.2). */
const listFadeKey = computed(() => `${filter.value}|${page.value}`)

const filterCounts = computed<Record<ReadFilter, number>>(() => ({
  all: allCount.value,
  unread: unreadCount.value,
  read: readCount.value,
}))

const pagedItems = computed(() => listItems.value)

const filteredTotal = computed(() => listTotal.value)

const pagerSummary = computed(() =>
  t('pages.notifications.pagerSummary', { total: filteredTotal.value, pageSize: PAGE_SIZE }),
)

const showLoading = computed(
  () => pageLoading.value && !listItems.value.length,
)

function setFilter(next: ReadFilter) {
  filter.value = next
  page.value = 1
  void refreshPage({ page: 1, filter: next, source: 'page' })
}

function resetToAllFirstPage() {
  filter.value = 'all'
  page.value = 1
  void refreshPage({ page: 1, filter: 'all', source: 'page' })
}

function clampPage() {
  const last = Math.max(1, Math.ceil(filteredTotal.value / PAGE_SIZE))
  if (page.value > last) page.value = last
}

watch(enterNonce, () => {
  resetToAllFirstPage()
})

watch(page, (next, prev) => {
  if (next === prev) return
  void refreshPage({ page: next, filter: filter.value, source: 'page' })
})

watch([filteredTotal, pageLoading], () => {
  if (!pageLoading.value && !pageError.value) clampPage()
})

async function onItemClick(item: { sessionId: string }) {
  markRead(item.sessionId)
  await router.push('/conversations/' + encodeURIComponent(item.sessionId))
}

watch(() => ready.value ? user.value?.username : undefined, resetToAllFirstPage, { immediate: true })

onBeforeUnmount(leavePage)

defineExpose({
  page,
  filter,
  PAGE_SIZE,
})
</script>

<template>
  <div class="notifications-page flex h-full min-h-0 min-w-0 flex-col" data-testid="notifications-page">
    <header class="notifications-header">
      <h1>{{ t('pages.notifications.title') }}</h1>
    </header>

    <div class="notifications-toolbar">
      <div class="notifications-filters" role="group" :aria-label="t('pages.notifications.title')">
        <button
          v-for="opt in (['all', 'unread', 'read'] as const)" :key="opt" type="button"
          class="notification-filter min-h-11 border-b-2 border-transparent px-4 text-[12px]"
          :class="filter === opt ? 'border-accent text-txt' : 'text-txt2'" :data-testid="`notifications-filter-${opt}`"
          :aria-pressed="filter === opt" @click="setFilter(opt)"
        >
          {{ t(`pages.notifications.filter.${opt}`) }}
          <span class="notification-filter-count">{{ filterCounts[opt] }}</span>
        </button>
      </div>
      <div class="notifications-actions">
        <span class="notification-unread-summary" data-testid="notifications-unread-count">
          <span v-if="unreadCount" class="notification-summary-dot" aria-hidden="true" />
          {{ t('shell.notifications.unreadCount', { n: unreadCount }) }}
        </span>
        <button
          type="button"
          class="notification-mark-all h-8 max-md:min-h-11 rounded-md border border-line bg-transparent px-3 text-[12px] font-medium text-txt2 enabled:hover:border-accent/60 enabled:hover:bg-accent/5 enabled:hover:text-accent disabled:cursor-not-allowed disabled:opacity-40"
          data-testid="notifications-mark-all" :disabled="unreadCount === 0" @click="markAllRead()"
        >
          <Icon name="check" :size="14" />{{ t('shell.notifications.markAllRead') }}
        </button>
      </div>
    </div>

    <p v-if="writeError" role="alert" class="py-2 text-sm text-err">{{ t('shell.notifications.saveError') }}</p>
    <div class="notifications-body flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <div class="notifications-scroll min-h-0 flex-1 overflow-y-auto">
        <div v-if="pageError" role="alert" class="flex items-center justify-center gap-2 py-8 text-sm">
          {{ t('shell.notifications.loadError') }}
          <button type="button" class="text-accent" data-testid="notifications-retry" @click="refreshPage({ page, filter })">
            {{ t('common.loading.retry') }}
          </button>
        </div>
        <div v-else-if="showLoading" class="flex h-full items-center justify-center px-6 py-14 text-center text-sm text-txt3" data-testid="notifications-loading">
          {{ t('pages.notifications.loading') }}
        </div>
        <div v-else-if="!pagedItems.length" class="flex h-full items-center justify-center px-6 py-14">
          <EmptyState icon="bell"
            :title="filter === 'all' ? t('shell.notifications.empty') : t('pages.notifications.filterEmpty')"
            :desc="filter === 'all' ? `${t('shell.notifications.emptyHint')} ${t('shell.notifications.emptySessionsHint')}` : t('pages.notifications.filterEmptyHint')"
          />
        </div>
        <div v-else>
          <Transition name="ui-fade" mode="out-in">
            <div :key="listFadeKey" data-testid="notifications-list-fade">
              <button
                v-for="item in pagedItems" :key="item.sessionId" type="button" class="notification-row"
                :class="{ 'is-unread': item.unread }" data-testid="notifications-item"
                :data-session-id="item.sessionId" :data-status="notificationStatus(item.status)" :data-unread="item.unread ? 'true' : 'false'"
                :data-before-baseline="item.beforeBaseline ? 'true' : 'false'" @click="onItemClick(item)"
              >
                <span class="notification-signal" aria-hidden="true" />
                <span v-if="item.unread" class="sr-only">{{ t('pages.notifications.filter.unread') }}</span>
                <span class="notification-content">
                  <span class="notification-title" :title="itemTitle(item)">{{ itemTitle(item) }}</span>
                  <span class="notification-meta">
                    <span class="notification-status">
                      <Icon :key="item.status" :name="statusIcon(item.status)" :size="12" />{{ statusLabel(item.status) }}
                    </span>
                    <span class="notification-source" :title="item.sessionId">{{ item.sessionId }}</span>
                    <span class="notification-session-id" :title="item.sessionId">{{ item.sessionId }}</span>
                    <span v-if="item.beforeBaseline" class="notification-baseline" data-testid="notifications-before-baseline">{{ t('shell.notifications.beforeBaseline') }}</span>
                  </span>
                </span>
                <span class="notification-trailing">
                  <time class="notification-time" :datetime="item.finishedApprox || item.startedAt" :title="item.finishedApprox || item.startedAt">{{ relTime(item.finishedApprox || item.startedAt) }}</time>
                  <span class="notification-open">
                    {{ t('shell.notifications.clickForDetail') }}
                    <Icon name="arrow-right" :size="12" />
                  </span>
                </span>
              </button>
            </div>
          </Transition>
        </div>
      </div>
      <Pagination v-if="filteredTotal > PAGE_SIZE" v-model:page="page" class="shrink-0" data-testid="notifications-pagination"
        :page-size="PAGE_SIZE" :total="filteredTotal" :summary-override="pagerSummary" summary-test-id="notifications-pager-summary"
      />
    </div>

  </div>
</template>

<style scoped>
.notifications-header {
  flex: none;
  margin-bottom: 20px;
}

.notifications-header h1 {
  margin: 0;
  color: rgb(var(--c-txt));
  font-size: 20px;
  font-weight: 600;
  letter-spacing: -.02em;
}

.notifications-toolbar {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 24px;
  border-bottom: 1px solid rgb(var(--c-line));
}

.notifications-filters {
  display: flex;
  align-self: stretch;
}

.notification-filter {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin-bottom: -1px;
  font-size: 13px;
}

.notification-filter[aria-pressed="true"] {
  border-bottom-color: rgb(var(--c-accent));
  color: rgb(var(--c-txt));
  font-weight: 600;
}

.notification-filter-count {
  color: rgb(var(--c-txt3));
  font-size: 11px;
  font-weight: 400;
  font-variant-numeric: tabular-nums;
}

.notification-filter[aria-pressed="true"] .notification-filter-count {
  color: rgb(var(--c-txt2));
}

.notifications-actions {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 16px;
}

.notification-unread-summary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: rgb(var(--c-txt3));
  font-size: 12px;
  line-height: 1;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.notification-summary-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: rgb(var(--c-accent));
}

.notification-mark-all {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  gap: 6px;
  white-space: nowrap;
  transition: color var(--dur-ui), border-color var(--dur-ui), background-color var(--dur-ui);
}

.notifications-scroll {
  min-width: 0;
}

.notification-row {
  display: grid;
  width: 100%;
  min-width: 0;
  grid-template-columns: 6px minmax(0, 1fr) auto;
  align-items: start;
  column-gap: 14px;
  padding: 17px 10px;
  border: 0;
  border-bottom: 1px solid rgb(var(--c-line) / .6);
  border-radius: 0;
  background: transparent;
  color: rgb(var(--c-txt));
  text-align: left;
  font: inherit;
  cursor: pointer;
  transition: background var(--dur-ui);
}

.notification-row:last-child {
  border-bottom: 0;
}

.notification-row:hover {
  background: rgb(var(--c-elevated) / .5);
}

.notification-row:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / .5);
  outline-offset: -2px;
  background: rgb(var(--c-accent) / .035);
}

.notification-filter:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / .5);
  outline-offset: -2px;
}

.notification-mark-all:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / .5);
  outline-offset: 2px;
}

.notification-signal {
  width: 5px;
  height: 5px;
  margin-top: 8px;
  border-radius: 50%;
  background: rgb(var(--c-accent));
  visibility: hidden;
}

.is-unread .notification-signal {
  visibility: visible;
}

.notification-content {
  display: block;
  min-width: 0;
}

.notification-title {
  display: block;
  overflow: hidden;
  color: rgb(var(--c-txt2));
  font-size: 14px;
  font-weight: 500;
  line-height: 1.65;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.is-unread .notification-title {
  color: rgb(var(--c-txt));
  font-weight: 600;
}

.notification-meta {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
  margin-top: 5px;
  color: rgb(var(--c-txt3));
  font-size: 11px;
  line-height: 1.6;
}

.notification-status {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 5px;
  color: rgb(var(--c-txt2));
}

.notification-row[data-status="failed"] .notification-status {
  color: rgb(var(--c-err));
}

.notification-source {
  max-width: min(100%, 260px);
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.notification-session-id {
  max-width: min(100%, 160px);
  min-width: 0;
  overflow: hidden;
  font: 10px/1.6 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.notification-baseline {
  max-width: 100%;
  font-size: 10px;
  overflow-wrap: anywhere;
}

.notification-trailing {
  display: flex;
  min-width: 110px;
  flex-direction: column;
  align-items: flex-end;
  gap: 6px;
  padding-top: 2px;
}

.notification-time {
  color: rgb(var(--c-txt3));
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.notification-open {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: rgb(var(--c-accent-2));
  font-size: 11px;
  opacity: 0;
  transition: opacity var(--dur-ui);
}

.notification-row:hover .notification-open, .notification-row:focus-visible .notification-open {
  opacity: 1;
}

@media (max-width: 767px) {
  .notifications-header {
    margin-bottom: 16px;
  }
  .notifications-toolbar {
    gap: 0;
  }
  .notifications-actions {
    width: 100%;
    justify-content: space-between;
    gap: 10px;
    padding: 10px 0 12px;
  }
  .notification-row {
    grid-template-columns: 6px minmax(0, 1fr);
    column-gap: 11px;
    padding: 16px 2px;
  }
  .notification-title {
    display: -webkit-box;
    white-space: normal;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow-wrap: anywhere;
  }
  .notification-meta {
    gap: 4px 10px;
  }
  .notification-source {
    max-width: min(100%, 170px);
  }
  .notification-session-id {
    max-width: min(100%, 130px);
  }
  .notification-trailing {
    min-width: 0;
    grid-column: 2;
    flex-direction: row;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    margin-top: 7px;
    padding: 0;
  }
  .notification-open {
    opacity: 1;
  }
}

@media (hover: none) {
  .notification-open {
    opacity: 1;
  }
}

@media (prefers-reduced-motion: reduce) {
  .notification-row, .notification-open, .notification-mark-all {
    transition: none;
  }
}
</style>
