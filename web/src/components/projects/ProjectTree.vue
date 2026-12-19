<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { useSidebarNavigation } from '@/lib/composables/useSidebarNavigation'
import { useAuth } from '@/lib/composables/useAuth'
import { spacePath, useProjects } from '@/lib/conversation/useProjects'
import { useConversations } from '@/lib/conversation/useConversations'
import WorkspaceVisibility from './WorkspaceVisibility.vue'
import ProjectBranch from './ProjectBranch.vue'
import SidebarChatSearch from './SidebarChatSearch.vue'

defineEmits<{ navigate: [] }>()
const { t } = useI18n()
const { user } = useAuth()
const route = useRoute()
const { refresh, projects, error, manager, reveal } = useProjects()
const sessions = useConversations()
const { chatFilter } = useSidebarNavigation()
const searchButton = ref<HTMLButtonElement>()
function closeSearch() {
  chatFilter.value = null
  void nextTick(() => searchButton.value?.focus())
}
const roots = computed(() =>
  projects.value.flatMap((project) => {
    const root = project.spaces.find((s) => s.id === project.defaultSpaceId)
    return root ? [{ project, root }] : []
  }),
)
const showHidden = ref(false)
const query = ref('')
const hidden = computed(() =>
  projects.value.flatMap((project) =>
    project.spaces.filter((s) => s.hidden).map((space) => ({ space, path: spacePath(project, space) })),
  ),
)
const matches = computed(() =>
  hidden.value.filter((row) => row.path.toLocaleLowerCase().includes(query.value.trim().toLocaleLowerCase())),
)
const chatSpace = computed(() => sessions.sessions.value.find((s) => s.id === route.params.id)?.spaceId)
watch(
  [chatSpace, () => roots.value.length],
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
</script>

<template>
  <div>
    <SidebarChatSearch
      v-if="chatFilter"
      :key="chatFilter"
      :running="chatFilter === 'running'"
      @close="closeSearch"
      @navigate="$emit('navigate')"
    />
    <header v-else class="project-heading">
      <h2 class="mr-auto text-xs font-semibold text-txt3">{{ t('projects.title') }}</h2>
      <button
        ref="searchButton"
        type="button"
        class="project-action"
        :title="t('projects.search')"
        data-testid="search-chats"
        :aria-label="t('projects.search')"
        @click="chatFilter = 'search'"
      >
        <Icon name="search" :size="16" />
      </button>
      <button
        type="button"
        class="project-action"
        :title="t('projects.newProject')"
        data-testid="new-project-action"
        :aria-label="t('projects.newProject')"
        @click="manager = { kind: 'project' }"
      >
        <Icon name="plus" :size="18" />
      </button>
    </header>
    <button v-if="error || sessions.error.value" class="my-1 px-3 text-xs text-err" @click="refreshAll">
      {{ error || sessions.error.value }} · {{ t('common.buttons.retry') }}
    </button>
    <div v-if="!chatFilter && hidden.length" class="mx-3 mb-2 space-y-2 text-xs text-txt3">
      <button type="button" data-testid="hidden-spaces" :aria-expanded="showHidden" @click="showHidden = !showHidden">
        {{ t('projects.hidden', { count: hidden.length }) }}
      </button>
      <template v-if="showHidden">
        <input
          v-model="query"
          class="input w-full !text-xs"
          type="search"
          :aria-label="t('projects.findHidden')"
          :placeholder="t('projects.findHidden')"
        />
        <p v-if="!matches.length">{{ t('projects.noMatch') }}</p>
        <div v-for="{ space, path } in matches" :key="space.id" class="flex items-center justify-between gap-2">
          <button
            class="truncate text-txt2"
            :title="path"
            @click="
              manager = {
                kind: space.removalPending ? 'delete' : 'inspect',
                projectId: space.projectId,
                spaceId: space.id,
              }
            "
          >
            {{ path }}
          </button>
          <WorkspaceVisibility v-if="!space.removalPending" :space="space" class="shrink-0 text-accent-2" />
        </div>
      </template>
    </div>
    <template v-if="!chatFilter">
      <ProjectBranch
        v-for="{ project, root } in roots"
        :key="root.id"
        :project="project"
        :space="root"
        :active-space-id="chatSpace"
        @navigate="$emit('navigate')"
      />
    </template>
  </div>
</template>

<style scoped>
.project-heading {
  display: flex;
  align-items: center;
  gap: 2px;
  margin: 0 4px 3px;
  padding-left: 6px;
}
.project-action {
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  border-radius: 7px;
  color: rgb(var(--c-txt2));
}
.project-action:hover,
.project-action:focus-visible {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-txt) / .075);
}
@media (pointer: coarse) {
  .project-action { width: 36px; height: 36px; }
}
</style>
