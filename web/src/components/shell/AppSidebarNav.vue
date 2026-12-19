<script setup lang="ts">
import { RouterLink, useRoute } from 'vue-router'
import { computed, ref, watch, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '../ui/Icon.vue'
import { sidebarNavGroups } from '@/data/sidebarNav'
import { settingsItemActive, settingsNavItems } from '@/data/settingsNav'
import { useSessionNotifications } from '@/lib/run/useSessionNotifications'
import { useSidebarNavigation } from '@/lib/composables/useSidebarNavigation'
import ProjectTree from '@/components/projects/ProjectTree.vue'

const props = defineProps<{ drawer?: boolean; rail?: boolean; workspaceLists?: boolean }>()
const emit = defineEmits<{ (e: 'navigate'): void }>()
const { t } = useI18n()
const route = useRoute()
const { unreadCount } = useSessionNotifications()
const { settingsChrome, requestMode } = useSidebarNavigation()
const navRoot = ref<HTMLElement | null>(null)

function badgeFor(to: string) {
  return to === '/notifications' ? unreadCount.value : 0
}
function isActive(to: string) {
  return route.path === to
}
function prefersReducedMotion() {
  return window.matchMedia?.('(prefers-reduced-motion: reduce)')?.matches
}
onMounted(() => { chromeHasMounted.value = true })

/** First paint (direct /agents etc.) must not play the push animation. */
const chromeHasMounted = ref(false)
const chromeSlideName = ref('chrome-none')

watch(settingsChrome, (now) => {
  if (!chromeHasMounted.value || prefersReducedMotion()) {
    chromeSlideName.value = 'chrome-none'
    return
  }
  chromeSlideName.value = now ? 'chrome-slide-left' : 'chrome-slide-right'
})

const chromeUseCss = computed(() => chromeSlideName.value !== 'chrome-none')

function onNavigate() {
  emit('navigate')
}

const primaryGroup = sidebarNavGroups[0]
const primaryItems = computed(() => props.rail
  ? primaryGroup?.items.filter((item) => item.to === '/dashboard') ?? []
  : primaryGroup?.items ?? [])
</script>

<template>
  <nav
    ref="navRoot"
    class="sidebar-workspace-nav scroll-area min-h-0 flex-1 overflow-y-auto px-3 py-2"
    data-testid="app-sidebar-nav"
    :data-nav-mode="settingsChrome ? 'settings' : 'workspace'"
  >
    <div class="nav-chrome-viewport">
    <Transition :name="chromeSlideName" :css="chromeUseCss">
    <!-- Settings chrome: back to home + category list (plan g2.2) -->
    <div v-if="settingsChrome" key="settings" class="nav-chrome-pane mb-3 settings-directory" data-testid="nav-settings-chrome">
      <RouterLink
        v-hover-ink
        to="/dashboard"
        class="nav-item settings-back-link"
        data-testid="nav-back-home"
        @click.capture="requestMode($event, '/dashboard', 'workspace')"
        @click="onNavigate"
      >
        <Icon name="arrow-left" :size="16" />
        <span class="flex-1">{{ t('nav.backWorkspace') }}</span>
      </RouterLink>
      <template v-for="item in settingsNavItems" :key="item.to">
        <div
          v-if="item.groupKey"
          class="settings-group-heading"
          data-testid="settings-nav-group"
        >
          {{ t(item.groupKey) }}
        </div>
        <RouterLink
          v-hover-ink
          :to="item.to"
          class="nav-item mb-0.5"
          :class="{ active: settingsItemActive(item, route.path) }"
          :aria-current="settingsItemActive(item, route.path) ? 'page' : undefined"
          @click.capture="requestMode($event, item.to, 'settings')"
          @click="onNavigate"
        >
          <Icon :name="item.icon" :size="17" />
          <span class="flex-1">{{ t(item.labelKey) }}</span>
          <span
            v-if="badgeFor(item.to)"
            class="force-radius-full flex h-5 min-w-5 items-center justify-center rounded-full bg-accent px-1.5 text-[11px] font-semibold text-white"
            :data-testid="item.to === '/notifications' ? 'nav-notifications-badge' : undefined"
          >{{ badgeFor(item.to) }}</span>
        </RouterLink>
      </template>
    </div>

    <!-- Primary navigation and the project tree. -->
    <div v-else-if="primaryGroup" key="workspace" class="nav-chrome-pane">
    <div class="workspace-links" data-testid="nav-workspace-chrome">
      <RouterLink
        v-for="item in primaryItems"
        :key="item.to"
        v-hover-ink
        :to="item.to"
        class="nav-item mb-0.5"
        :class="{ active: isActive(item.to) }"
        @click.capture="requestMode($event, item.to, item.to === '/settings' ? 'settings' : 'workspace')"
        @click="onNavigate"
      >
        <Icon :name="item.icon" :size="20" />
        <span class="flex-1">{{ t(item.labelKey) }}</span>
        <span
          v-if="badgeFor(item.to)"
          class="force-radius-full flex h-5 min-w-5 items-center justify-center rounded-full bg-accent px-1.5 text-[11px] font-semibold text-white"
        >{{ badgeFor(item.to) }}</span>
      </RouterLink>
    </div>

    <ProjectTree v-if="workspaceLists" @navigate="onNavigate" />
    </div>
    </Transition>
    </div>
  </nav>
</template>

<style scoped>
.settings-directory .settings-group-heading {
  margin-top: 20px;
  margin-bottom: 6px;
  padding: 0 10px;
  color: rgb(var(--c-txt3));
  font-size: 11px;
  font-weight: 500;
  line-height: 18px;
}
.settings-directory .nav-item {
  min-height: 34px;
  padding: 7px 10px;
  gap: 10px;
  color: rgb(var(--c-txt));
  font-size: 13px;
  font-weight: 400;
  line-height: 20px;
  --hover-ink-color: rgb(var(--c-txt) / .045);
}
.settings-directory .nav-item.active {
  color: rgb(var(--c-txt));
  background: light-dark(#f1f1f1, rgb(var(--c-txt) / .065));
  font-weight: 500;
}
.settings-directory .settings-back-link {
  margin-bottom: 12px;
  color: rgb(var(--c-txt3));
}
.settings-directory .nav-item :deep(svg) {
  flex-shrink: 0;
  color: currentColor;
  stroke-width: 1.65;
}
@media (max-width: 767px) {
  .settings-directory .nav-item { min-height: 44px; }
  .settings-directory .settings-group-heading { margin-top: 18px; }
}
.workspace-links .nav-item {
  min-height: 38px;
  padding: 0 10px;
  color: rgb(var(--c-txt));
  font-weight: 500;
  --hover-ink-color: rgb(var(--c-txt) / .045);
}
.workspace-links .nav-item:not(.active) .app-icon {
  color: rgb(var(--c-txt2));
}
.workspace-links .nav-item.active {
  background: rgb(var(--c-accent) / .095);
  color: rgb(var(--c-accent-2));
}
@media (pointer: coarse) {
  .workspace-links .nav-item { min-height: 44px; }
}
.nav-chrome-viewport {
  position: relative;
  overflow: hidden;
}

.nav-chrome-pane {
  width: 100%;
}

.chrome-slide-left-enter-active,
.chrome-slide-left-leave-active,
.chrome-slide-right-enter-active,
.chrome-slide-right-leave-active {
  transition:
    transform 320ms cubic-bezier(0.22, 1, 0.36, 1),
    opacity 320ms ease;
}

.chrome-slide-left-leave-active,
.chrome-slide-right-leave-active {
  position: absolute;
  inset-inline: 0;
  top: 0;
}

.chrome-slide-left-enter-from {
  transform: translateX(100%);
  opacity: 0.4;
}

.chrome-slide-left-leave-to {
  transform: translateX(-100%);
  opacity: 0.4;
}

.chrome-slide-right-enter-from {
  transform: translateX(-100%);
  opacity: 0.4;
}

.chrome-slide-right-leave-to {
  transform: translateX(100%);
  opacity: 0.4;
}

@media (prefers-reduced-motion: reduce) {
  .chrome-slide-left-enter-active,
  .chrome-slide-left-leave-active,
  .chrome-slide-right-enter-active,
  .chrome-slide-right-leave-active {
    transition: none;
  }
}

</style>
