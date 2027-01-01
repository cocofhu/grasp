<script setup lang="ts">
import { getFeatures } from '@/plugins/api/features'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '../ui/Icon.vue'
import { theme, toggleTheme } from '@/plugins/api/shared/theme'
import { isDraining } from '@/plugins/api/composables/useShutdownState'

const { widgets } = getFeatures()
const emit = defineEmits<{ navigate: [] }>()
withDefaults(
  defineProps<{
    /** bar = horizontal (e2e harness); sidebar = compact stack in nav chrome */
    layout?: 'bar' | 'sidebar'
  }>(),
  { layout: 'sidebar' },
)

const { t } = useI18n()
const themeTitle = computed(() =>
  t(theme.value === 'dark' ? 'shell.theme.toLight' : 'shell.theme.toDark'),
)
</script>

<template>
  <div
    class="shell-chrome-controls"
    data-testid="shell-chrome-controls"
    :data-layout="layout"
    :class="
      layout === 'bar'
        ? 'flex items-center gap-3'
        : 'flex flex-col gap-0.5'
    "
  >
    <template v-if="layout === 'bar'">
      <component v-for="item in widgets('shell.status')" :key="item.id" :is="item.component" variant="auto" />
    </template>
    <span
      v-if="isDraining()"
      class="rounded-md inline-flex items-center gap-1.5 border border-warn/45 bg-warn/10 px-2.5 py-1 text-xs font-medium text-warn"
      :title="t('shell.shutdown.drainingTitle')"
    >
      <span class="inline-flex h-1.5 w-1.5 animate-pulse rounded-full bg-warn" />
      {{ t('shell.shutdown.draining') }}
    </span>
    <component v-for="item in widgets('shell.leading')" :key="item.id" :is="item.component" @navigate="emit('navigate')" />

    <div
      :class="
        layout === 'bar'
          ? 'flex items-center gap-3'
          : 'flex items-center gap-0.5'
      "
    >
      <div v-if="layout === 'sidebar'" class="min-w-0 flex-1">
        <component v-for="item in widgets('shell.status')" :key="item.id" :is="item.component" variant="compact" />
      </div>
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
      <component v-for="item in widgets('shell.trailing')" :key="item.id" :is="item.component" :layout="layout" />
    </div>
  </div>
</template>

<style scoped>
.shell-chrome-controls[data-layout='sidebar']::before {
  content: '';
  margin: 0 9px 7px;
  border-top: 1px solid rgb(var(--c-line) / .85);
}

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

@media (prefers-reduced-motion: reduce) {
  .shell-theme-icon {
    transition: none;
    transform: rotate(0deg) scale(1);
  }

  .shell-theme-icon:not(.is-active) {
    opacity: 0;
  }
}
</style>
