<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { useWorkspaceContext } from '@/lib/composables/useWorkspaceContext'
import { useAuth } from '@/lib/composables/useAuth'
import { spacePath, useProjects } from '@/lib/solo/useProjects'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import { projects as defaultLabels } from '@/locales/zh-CN/projects.json'
import WorkspaceVisibility from './WorkspaceVisibility.vue'
import ProjectBranch from './ProjectBranch.vue'

defineEmits<{ navigate: [] }>()
const { t } = useI18n()
const { user } = useAuth()
const route = useRoute()
const { workspace } = useWorkspaceContext()
const groupName = computed(() => {
  const name = workspace.value?.name
  // The server stores models.DefaultWorkspaceName before a locale is selected.
  return name && name !== defaultLabels.workspace ? name : t('projects.workspace')
})
const showProjects = ref(true)
const { refresh, projects, error, manager, reveal } = useProjects()
const sessions = useSoloSessions()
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
    if (id) {
      showProjects.value = true
      reveal(String(id))
    }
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
    <header class="project-heading">
      <h2 class="text-xs font-semibold text-txt3">{{ t('projects.title') }}</h2>
      <RouterLink
        to="/settings/repositories"
        class="project-action"
        :aria-label="t('projects.manage')"
        :title="t('projects.manage')"
        @click="$emit('navigate')"
      >
        <Icon name="settings" :size="16" />
      </RouterLink>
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
    <div v-if="hidden.length" class="mx-3 mb-2 space-y-2 text-xs text-txt3">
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
    <button
      v-if="roots.length"
      type="button"
      class="workspace-group"
      :aria-expanded="showProjects"
      data-testid="project-group"
      @click="showProjects = !showProjects"
    >
      <Icon name="server" :size="17" class="shrink-0 text-txt2" />
      <span class="truncate">{{ groupName }}</span>
      <span class="project-count">{{ roots.length }}</span>
      <Icon :name="showProjects ? 'chevron-down' : 'chevron-right'" :size="14" class="ml-auto shrink-0 text-txt3" />
    </button>
    <div v-show="showProjects">
      <ProjectBranch
        v-for="{ project, root } in roots"
        :key="root.id"
        :project="project"
        :space="root"
        :active-space-id="chatSpace"
        @navigate="$emit('navigate')"
      />
    </div>
  </div>
</template>

<style scoped>
.project-heading {
  display: flex;
  align-items: center;
  gap: 3px;
  margin: 10px 4px 6px;
  border-top: 1px solid rgb(var(--c-line) / .7);
  padding: 9px 0 0 6px;
}
.project-heading h2 { margin-right: auto; }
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
  color: rgb(var(--c-accent-2));
  background: rgb(var(--c-accent) / .08);
}
.workspace-group {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 9px;
  padding: 8px 10px;
  margin-bottom: 4px;
  color: rgb(var(--c-txt));
  font-size: 13px;
  font-weight: 600;
  border-radius: 10px;
  background: rgb(var(--c-txt) / .045);
  border: 1px solid rgb(var(--c-txt) / .06);
}
.workspace-group:hover { background: rgb(var(--c-txt) / .075); }
.project-count {
  min-width: 18px;
  padding-inline: 4px;
  border: 1px solid rgb(var(--c-txt) / .12);
  border-radius: 9px;
  font-size: 11px;
  line-height: 16px;
  font-weight: 500;
  color: rgb(var(--c-txt2));
}
@media (pointer: coarse) {
  .project-action { width: 36px; height: 36px; }
  .workspace-group { min-height: 44px; }
}
</style>
