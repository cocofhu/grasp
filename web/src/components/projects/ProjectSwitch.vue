<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ConversationPickerShell from '@/components/conversation/ConversationPickerShell.vue'
import ProjectIcon from '@/components/projects/ProjectIcon.vue'
import Icon from '@/components/ui/Icon.vue'
import { useProjects } from '@/lib/conversation/useProjects'
import { useConversations } from '@/lib/conversation/useConversations'
import { useSidebarNavigation } from '@/lib/composables/useSidebarNavigation'
import { useI18n } from 'vue-i18n'
const { t } = useI18n()
const { projects, lastProjectRoute: backTo, home, selection, manager, editingIcon: editing } = useProjects()
const { active, sessions } = useConversations()
const { chatFilter } = useSidebarNavigation()
const route = useRoute(),
  router = useRouter()
const current = computed(() => sessions.value.find((row) => row.id === route.params.id))
watch(
  [() => route.fullPath, () => current.value?.id, () => !!projects.value.length],
  () => {
    const project = current.value?.projectId
    if (project && route.params.id) {
      selection.value = project
      backTo.set(project, route.fullPath)
    }
    if (route.path === '/dashboard' && home.value) backTo.set(home.value.id, route.fullPath)
  },
  { immediate: true },
)
function occupied(id: string) {
  return active.value.some((s) => s.projectId === id && (s.busy || s.status === 'starting'))
}
async function choose(id: string) {
  chatFilter.value = null
  if (id === home.value?.id) return
  if (home.value && route.path === '/dashboard') backTo.set(home.value.id, route.fullPath)
  const project = projects.value.find((p) => p.id === id)
  if (!project) return
  const visible = active.value.filter((c) => c.projectId === id && project.spaces.some((s) => s.id === c.spaceId))
  const last = backTo.get(id)
  const fallback = visible[0] ? '/conversations/' + visible[0].id : '/dashboard'
  selection.value = id
  await router.push(
    last && (last.startsWith('/dashboard') || visible.some((c) => last === '/conversations/' + c.id)) ? last : fallback,
  )
}
</script>
<template>
  <div class="project-slot">
    <ConversationPickerShell
      class="task-project"
      test-id="task-project"
      :label="home?.name || t('projects.pick')"
      :search-placeholder="t('projects.find')"
      :panel-width="268"
      flat
    >
      <template #trigger>
        <ProjectIcon :project-id="home?.id" :draft="home?.icon" :size="17" />
      </template>
      <template #default="{ close, query }">
        <button
          type="button"
          data-picker-opt
          role="option"
          v-for="p in projects.filter((p) => p.name.toLowerCase().includes(query))"
          :key="p.id"
          :data-testid="'switch-' + p.id"
          :aria-selected="home?.id === p.id"
          @click="close(false); choose(p.id)"
        >
          <ProjectIcon :project-id="p.id" :draft="p.icon" :size="18" />
          <span class="min-w-0 flex-1 truncate">{{ p.name }}</span>
          <i v-if="occupied(p.id)" class="busy" :title="t('shell.statusMetrics.running')"></i>
          <Icon v-if="home?.id === p.id" name="check" :size="15" />
        </button>
        <div v-if="!projects.some((p) => p.name.toLowerCase().includes(query))" class="conversation-picker-empty">
          {{ t('projects.noMatch') }}
        </div>
      </template>
      <template #footer="{ close }">
        <div class="project-actions">
          <button
            type="button"
            data-picker-opt
            data-testid="new-project"
            @click="close(); manager = { kind: 'project' }"
          >
            <Icon name="plus" :size="16" />{{ t('projects.newProject') }}
          </button>
          <button
            v-if="home"
            type="button"
            data-picker-opt
            data-testid="edit-mark"
            @click="close(); editing = home"
          >
            <Icon name="edit" :size="16" />{{ t('projects.editIcon') }}
          </button>
          <button
            v-if="home"
            type="button"
            data-picker-opt
            data-testid="project-chats"
            @click="close(); chatFilter = 'search'"
          >
            <Icon name="history" :size="16" />{{ t('projects.allChats') }}
          </button>
          <button
            v-if="home"
            type="button"
            data-picker-opt
            data-testid="project-inspect"
            @click="close(); manager = { kind: 'inspect', projectId: home.id, spaceId: home.defaultSpaceId }"
          >
            <Icon name="settings" :size="16" />{{ t('projects.inspectProject') }}
          </button>
        </div>
      </template>
    </ConversationPickerShell>
  </div>
</template>
<style scoped>
.project-slot {
  display: flex;
  min-width: 0;
  max-width: calc(100% - 74px);
}
.project-slot .task-project {
  max-width: 100%;
  min-width: 0;
}
.project-slot :deep(.conversation-picker__trigger) {
  background: transparent;
  display: flex;
  gap: 7px;
  max-width: 100%;
  min-width: 0;
  height: 32px;
  padding: 0 8px;
  border-radius: 8px;
  align-items: center;
  justify-content: flex-start;
  color: rgb(var(--c-txt2));
}
.project-slot :deep(.conversation-picker__trigger:is(:hover, [aria-expanded='true'])) {
  background: rgb(var(--c-txt) / 0.055);
  color: rgb(var(--c-txt));
}
.project-slot :deep(.conversation-picker__label) {
  font-weight: 550;
  font-size: 13px;
  letter-spacing: -0.01em;
  flex: 0 1 auto;
}
.project-slot :deep(.conversation-picker__chev) {
  margin-left: 0;
}
.project-slot :deep(.project-icon) {
  flex-shrink: 0;
}
.busy {
  display: block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #16ae74;
}
@media (pointer: coarse) {
  .project-slot :deep(.conversation-picker__trigger) {
    height: 38px;
  }
}
</style>

<style>
/* The project picker is teleported, so keep these rules local to its panel. */
.project-slot .task-project .conversation-picker__trigger {
  min-height: 34px;
}
.project-slot .task-project .conversation-picker__label {
  font-size: 14px;
  font-weight: 600;
  line-height: 20px;
}
.conversation-picker__panel[data-testid='task-project-panel'] {
  --project-row-height: 42px;
  --project-type: 14px;
  --project-leading: 20px;
}
[data-testid='task-project-panel'] .conversation-picker__search {
  height: 36px;
  padding-left: 37px;
  font-size: var(--project-type);
  line-height: var(--project-leading);
}
[data-testid='task-project-panel'] .conversation-picker__search-icon {
  top: 50%;
  left: 11px;
  width: 16px;
  height: 16px;
  transform: translateY(-50%);
}
[data-testid='task-project-panel']
  :is(.conversation-picker__list, .conversation-picker__footer)
  button[data-picker-opt] {
  min-height: var(--project-row-height);
  font-size: var(--project-type);
  font-weight: 500;
  line-height: var(--project-leading);
  gap: 10px;
}
[data-testid='task-project-panel'] .conversation-picker__list button[data-picker-opt][aria-selected='true'] {
  font-weight: 600;
}
[data-testid='task-project-panel'] button[data-picker-opt] > :is(svg, .project-icon, .busy) {
  flex: none;
}
[data-testid='task-project-panel'] .conversation-picker__footer {
  margin-top: 3px;
  padding-top: 3px;
}
[data-testid='task-project-panel'] .conversation-picker__footer button > svg {
  width: 18px;
  height: 18px;
}
@media (pointer: coarse) {
  .conversation-picker__panel[data-testid='task-project-panel'] {
    --project-row-height: 44px;
    --project-type: 15px;
    --project-leading: 22px;
  }
  [data-testid='task-project-panel'] .conversation-picker__search {
    font-size: 16px;
  }
}
[data-testid='task-project-panel'] .project-actions {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
[data-testid='task-project-panel'] .project-actions button[data-picker-opt] {
  width: auto;
  gap: 6px;
  padding-inline: 9px;
  white-space: nowrap;
}
[role='dialog']:has(.new-identity, .mark-editor) > div:first-child > button:focus-visible {
  outline: 1px solid rgb(var(--c-txt) / 0.3);
  outline-offset: 0;
}
</style>
