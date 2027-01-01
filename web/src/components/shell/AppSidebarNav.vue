<script setup lang="ts">
import { getFeatures } from '@/plugins/api/features'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { computed, ref, watch, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '../ui/Icon.vue'
import { sidebarNavGroups } from '@/data/sidebarNav'
import { settingsItemActive, settingsNavItems } from '@/data/settingsNav'
import { useSidebarNavigation } from '@/plugins/api/composables/useSidebarNavigation'

defineProps<{ rail?: boolean; workspaceLists?: boolean }>()
const emit = defineEmits<{ (e: 'navigate'): void }>()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { widgets } = getFeatures()
const { settingsChrome: inSettings, requestMode, newRequestPending, chatFilter, chatSearchOpen } = useSidebarNavigation()
const settingsChrome = computed(() => inSettings.value && !chatFilter.value)
const navRoot = ref<HTMLElement | null>(null)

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
  chatFilter.value = null
  emit('navigate')
}

async function startRequest() {
  onNavigate()
  if (route.fullPath !== '/dashboard') await router.push('/dashboard')
  if (route.path === '/dashboard') newRequestPending.value = true
}

const drawerLinks = sidebarNavGroups[0]?.items.filter(item => item.to !== '/dashboard') ?? []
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
            v-if="item.badge?.()"
            class="force-radius-full flex h-5 min-w-5 items-center justify-center rounded-full bg-accent px-1.5 text-[11px] font-semibold text-white"
            :data-testid="item.to === '/notifications' ? 'nav-notifications-badge' : undefined"
          >{{ item.badge?.() }}</span>
        </RouterLink>
      </template>
    </div>

    <div v-else key="workspace" class="nav-chrome-pane" data-testid="nav-workspace-chrome">
    <div v-if="workspaceLists" class="flex items-center gap-1">
      <button
        v-hover-ink
        type="button"
        class="nav-item nav-create-action min-w-0 flex-1"
        data-testid="nav-new-request"
        @click="startRequest"
      >
        <Icon name="new-request" :size="rail ? 17 : 20" />
        <span>{{ t('nav.dashboard') }}</span>
      </button>
      <button
        v-hover-ink
        type="button"
        class="nav-item nav-create-action nav-find-action"
        data-testid="nav-find-chat"
        aria-haspopup="dialog"
        aria-keyshortcuts="Control+k Meta+k"
        :aria-label="t('nav.findChat')"
        :title="t('nav.findChat') + ' (Ctrl K / ⌘ K)'"
        @click="onNavigate(); chatSearchOpen = true"
      >
        <Icon name="search" :size="19" />
      </button>
    </div>
    <div v-if="!rail" class="workspace-links">
      <RouterLink
        v-for="item in drawerLinks"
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
          v-if="item.badge?.()"
          class="force-radius-full flex h-5 min-w-5 items-center justify-center rounded-full bg-accent px-1.5 text-[11px] font-semibold text-white"
        >{{ item.badge?.() }}</span>
      </RouterLink>
    </div>

    <template v-if="workspaceLists">
      <component v-for="item in widgets('shell.sidebar')" :key="item.id" :is="item.component" @navigate="onNavigate" />
    </template>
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
.settings-directory .nav-item.active,
.workspace-links .nav-item.active {
  color: rgb(var(--c-txt));
  background: var(--sidebar-active-bg);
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
.nav-create-action {
  width: 100%;
  min-height: 40px;
  margin-bottom: 12px;
  padding: 0 10px;
  gap: 8px;
  color: rgb(var(--c-txt));
  font-weight: 600;
  --hover-ink-color: rgb(var(--c-txt) / .045);
}
.nav-find-action {
  width: 40px;
  justify-content: center;
  flex-shrink: 0;
}
.nav-create-action .app-icon { color: rgb(var(--c-txt2)); }
@media (max-width: 767px) {
  .nav-find-action { width: 44px; }
  .nav-create-action { min-height: 44px; margin-bottom: 2px; gap: 10px; }
}
.workspace-links {
  margin-bottom: 9px;
  border-bottom: 1px solid rgb(var(--c-line) / .7);
  padding-bottom: 8px;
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
