<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'

import { useSidebarNavigation } from '@/plugins/api/composables/useSidebarNavigation'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { useProjects } from './useProjects'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'

import Icon from '@/components/ui/Icon.vue'
import TaskRow from '../components/projects/TaskRow.vue'
import { projectColor } from './ProjectIcon.vue'
import SidebarChatSearch from '@plugins/conversation/web/contracts/SidebarChatSearch.vue'

defineEmits<{ navigate: [] }>()
const { t } = useI18n()
const { user } = useAuth()
const route = useRoute()
const { home, refresh, reveal } = useProjects()
const sessions = useConversations()
const { chatFilter } = useSidebarNavigation()

function closeSearch() {
  chatFilter.value = null
}
const tasks = computed(() => {
  const project = home.value
  if (!project) return []
  const activeTasks = new Set(sessions.active.value.map((row) => row.taskId))
  return project.spaces.filter(
    (space) => space.kind === 'default' && (space.id !== project.defaultSpaceId || activeTasks.has(space.taskId)),
  )
})
const chatSpace = computed(() => sessions.sessions.value.find((s) => s.id === route.params.id)?.spaceId)
watch(
  [chatSpace, () => home.value?.id],
  ([id]) => {
    if (id) reveal(id)
  },
  { immediate: true },
)
function refreshAll() {
  if (!user.value || document.hidden) return
  void refresh()
  void sessions.refresh()
}
let timer: number | undefined
watch(() => user.value?.username, refreshAll)
onMounted(() => {
  refreshAll()
  timer = window.setInterval(refreshAll, 15000)
  document.addEventListener('visibilitychange', refreshAll)
})
onBeforeUnmount(() => {
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', refreshAll)
})

const current = computed(() => {
  const id = chatSpace.value || route.query?.space
  return home.value?.spaces.find((space) => space.id === id)?.taskId
})
</script>
<template>
  <div class="task-stack">
    <SidebarChatSearch
      v-if="chatFilter"
      :key="chatFilter + home?.id"
      :project="home"
      :running="chatFilter === 'running'"
      @close="closeSearch"
      @navigate="$emit('navigate')"
    />
    <template v-if="!chatFilter && home">
      <button type="button" class="nav-item w-full" data-testid="project-search" @click="chatFilter = 'search'">
        <Icon name="search" :size="17" />{{ t('projects.search') }}
      </button>
      <div v-if="tasks.length" class="project" :style="{ '--project-color': projectColor(home.id, home.icon) }">
        <TaskRow
          v-for="space in tasks"
          :key="space.id"
          :project="home"
          :space="space"
          :current="space.taskId === current"
          @navigate="$emit('navigate')"
        />
      </div>
      <p v-else class="empty">{{ t('projects.firstTask') }}</p>
    </template>
  </div>
</template>
<style scoped>
.empty {
  padding: 12px;
  font-size: 13px;
  color: rgb(var(--c-txt3));
  line-height: 1.7;
}
</style>

<style>
.task-stack .project {
  --rail: 17px;
  --level-indent: 24px;
  --icon-left: calc(var(--rail) - 8px);
  --row: 34px;
  --heading: 38px;
  --track: light-dark(#dfe3e8, #373841);
  --task-gap: 10px;
  --chat-gap: 10px;
}
.task-stack .project .space-chats {
  margin-left: var(--level-indent);
}
.task-stack .project .space-chats .fork {
  left: calc(var(--rail) - var(--level-indent));
  width: var(--level-indent);
  z-index: 2;
  height: calc((var(--heading) + var(--row)) / 2 - var(--task-gap) - var(--chat-gap));
  bottom: calc(100% - var(--row) / 2 + var(--chat-gap));
}
.task-stack .project .space-chats .fork path {
  vector-effect: non-scaling-stroke;
  stroke-linecap: round;
  stroke-width: 1.2;
}
.task-stack .project .workspace-run:not(:last-child)::before {
  z-index: 2;
  width: 1px;
  top: calc(var(--heading) / 2 + var(--task-gap));
  bottom: calc(var(--task-gap) - var(--heading) / 2);
}
/* Each row paints only its own half of a connector, above its selection fill. */
.task-stack .project .chat-row::before {
  width: 1px;
  left: var(--rail);
  top: 0;
  bottom: 0;
  background: linear-gradient(
    to bottom,
    var(--incoming, var(--branch)) 0 calc(50% - var(--chat-gap)),
    transparent 0 calc(50% + var(--chat-gap)),
    var(--outgoing, var(--branch)) 0
  );
}
.task-stack .project .chat-row:first-of-type::before {
  --incoming: transparent;
}
.task-stack .project .chat-row:last-child::before {
  --outgoing: transparent;
}
.task-stack .project .chat-link .conversation-dot {
  left: calc(var(--rail) + 6px);
  top: calc(50% + 3px);
  width: 6px;
  height: 6px;
  outline-width: 1.5px;
  pointer-events: none;
}
.task-stack
  .project
  .chat-link
  .conversation-dot:not(
    :is(.conversation-dot--busy, .conversation-dot--starting, .conversation-dot--closing, .conversation-dot--error)
  ) {
  opacity: 0;
}
.task-stack .project .chat-link .conversation-dot--busy::after {
  inset: -1.5px;
}
/* Keep the glyph centers aligned to the existing tree columns. */
.task-stack .project .workspace-run:not(:last-child):has(.space-chats) {
  padding-bottom: 4px;
}
.task-stack .project .workspace-run.current {
  --branch: color-mix(in srgb, var(--project-color) 42%, var(--track));
}
.task-stack .project :is(.space-heading, .chat-row) {
  border-radius: 10px;
}
.task-stack .project :is(.space-heading, .chat-row)::after {
  inset: 1px 0;
  border-radius: 9px;
}
.task-stack .project .space-heading.nested {
  font-size: 14px;
  font-weight: 600;
  line-height: 1.35;
  min-height: var(--heading);
}
.task-stack .project .space-name {
  min-height: var(--heading);
  padding-right: 0;
}
/* Separate the create action from the list. The mobile drawer already divides them. */
.app-desktop-sidebar .nav-create-action + .task-stack {
  position: relative;
}
.app-desktop-sidebar .nav-create-action + .task-stack::before {
  content: '';
  position: absolute;
  inset: -9px 10px auto;
  height: 1px;
  background: rgb(var(--c-line) / 0.78);
}
.app-desktop-sidebar .nav-chrome-pane .nav-create-action {
  font-size: 15px;
  margin-bottom: 18px;
}
.task-stack .project .space-heading .tree-icon {
  width: 18px;
  height: 18px;
  margin-inline: -1px;
  color: light-dark(#7d8390, #a0a5b2);
  fill: none;
  stroke-width: 1.45;
  transition: color 0.16s;
}
.task-stack .project .workspace-run.current > .space-heading .tree-icon,
.task-stack .project .space-heading:is(.is-hover-ink, :has(:focus-visible)) .tree-icon {
  color: var(--project-color);
}
@media (prefers-reduced-motion: reduce) {
  .task-stack .project .space-heading .tree-icon {
    transition: none;
  }
}
.task-stack .project .chat-row .session-avatar {
  width: 16px;
  height: 16px;
  margin-inline: 0;
}
.task-stack .project .chat-row.selected .chat-title {
  font-weight: 500;
}
@media (pointer: coarse) {
  .task-stack .project {
    --level-indent: 22px;
    --row: 44px;
    --heading: 44px;
  }
  .task-stack .project :is(.space-name, .chat-link) {
    gap: 6px;
  }
}
</style>
