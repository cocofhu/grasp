<script setup lang="ts">
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import Icon from '@/components/ui/Icon.vue'
import ProjectIcon from './ProjectIcon.vue'
import { useProjects } from './useProjects'

defineProps<{ occupied: (id: string) => boolean }>()
const emit = defineEmits<{ select: [id: string]; navigate: [] }>()
const { t } = useI18n()
const router = useRouter()
const { projects, home, manager } = useProjects()

function openArchives() {
  emit('navigate')
  void router.push({ path: '/project', query: { tab: 'archives' } })
}
</script>
<template>
  <div class="project-slot">
    <ConversationPickerShell
      class="task-project"
      test-id="task-project"
      :label="home?.name || t('projects.pick')"
      :search-placeholder="t('projects.find')"
      :panel-width="280"
      flat
      compact
    >
      <template #trigger>
        <ProjectIcon class="switch-icon" :project-id="home?.id" :draft="home?.icon" :size="19" />
      </template>
      <template #label="{ label }">
        <span class="switch-name min-w-0 flex-1 truncate" :title="label">{{ label }}</span>
        <span v-if="home?.shared" class="shrink-0 text-txt3" :title="t('projects.members.shared')">
          <Icon name="users" :size="15" :interactive="false" />
          <span class="sr-only">{{ t('projects.members.shared') }}</span>
        </span>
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
          @click="close(false); emit('select', p.id)"
        >
          <ProjectIcon class="switch-icon" :project-id="p.id" :draft="p.icon" :size="17" />
          <span class="switch-name min-w-0 flex-1 truncate" :title="p.name">{{ p.name }}</span>
          <small v-if="p.shared" class="text-txt3">{{ t('projects.members.shared') }}</small>
          <i v-if="occupied(p.id)" class="busy" :title="t('shell.statusMetrics.running')"></i>
          <Icon v-if="home?.id === p.id" name="check" :size="15" :interactive="false" />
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
          <button type="button" data-picker-opt data-testid="project-archives" @click="close(); openArchives()">
            <Icon name="folder" :size="15" />{{ t('projects.life.archives') }}
          </button>
        </div>
      </template>
    </ConversationPickerShell>
  </div>
</template>
<style scoped>
.project-slot {
  min-width: 0;
}
.project-slot .task-project {
  max-width: none;
}
.project-slot :deep(.conversation-picker__trigger) {
  height: 34px;
  gap: 10px;
  padding: 0 8px;
  outline-offset: -2px;
}
.project-slot .task-project :deep(.conversation-picker__trigger:is(:hover, [aria-expanded='true'])) {
  background: rgb(var(--c-txt) / .045);
}
.switch-name {
  font-family: Inter, "PingFang SC", "Microsoft YaHei UI", "Microsoft YaHei", "Noto Sans CJK SC", system-ui, sans-serif;
  font-size: 14px;
  line-height: 20px;
  text-autospace: normal;
}
.project-slot :deep(.conversation-picker__chev) {
  width: 16px;
  height: 16px;
  color: rgb(var(--c-txt2));
  opacity: .64;
  transition-property: opacity, transform;
}
@media (hover: hover) and (pointer: fine) {
  .project-slot :deep(.conversation-picker__chev) {
    opacity: 0;
  }
}
.project-slot :deep(.conversation-picker__trigger:is(:hover, :focus-visible, [aria-expanded='true']) .conversation-picker__chev) {
  opacity: 1;
}
@media (prefers-reduced-motion: reduce) {
  .project-slot :deep(.conversation-picker__chev) {
    transition: none;
  }
}
.switch-icon, .busy {
  flex: none;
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
    height: 44px;
  }
}
</style>

<style>
/* The project picker is teleported, so keep these rules local to its panel. */
.conversation-picker__panel[data-testid='task-project-panel'] {
  --project-row-height: 36px;
}
[data-testid='task-project-panel'] .conversation-picker__search-wrap {
  margin: 0 3px 5px;
  padding-bottom: 4px;
  border-bottom: 1px solid rgb(var(--c-line) / .75);
}
[data-testid='task-project-panel'] .conversation-picker__search-wrap:focus-within {
  border-color: rgb(var(--c-line-strong));
}
[data-testid='task-project-panel'] .conversation-picker__search-wrap:focus-within .conversation-picker__search-icon {
  color: rgb(var(--c-txt));
}
[data-testid='task-project-panel'] .conversation-picker__search {
  height: var(--project-row-height);
  padding-left: 33px;
  border: 0;
  background: transparent;
  font-size: 14px;
}
[data-testid='task-project-panel'] .conversation-picker__search-icon {
  top: calc(var(--project-row-height) / 2);
  left: 6px;
  width: 16px;
  height: 16px;
  transform: translateY(-50%);
}
.conversation-picker__panel[data-testid='task-project-panel']
  :is(.conversation-picker__list, .conversation-picker__footer)
  button[data-picker-opt] {
  min-height: var(--project-row-height);
  gap: 10px;
}
[data-testid='task-project-panel'] .conversation-picker__list button[aria-selected='true'] {
  font-weight: 500;
}
@media (pointer: coarse) {
  .conversation-picker__panel[data-testid='task-project-panel'] {
    --project-row-height: 44px;
  }
  [data-testid='task-project-panel'] .conversation-picker__search {
    font-size: 16px;
  }
}
[data-testid='task-project-panel'] .project-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
}
.conversation-picker__panel[data-testid='task-project-panel'] .project-actions button[data-picker-opt] {
  width: auto;
  gap: 5px;
  padding-inline: 7px;
  color: rgb(var(--c-txt2));
  white-space: nowrap;
}
[role='dialog']:has(.new-identity, .mark-editor) > div:first-child > button:focus-visible {
  outline: 1px solid rgb(var(--c-txt) / 0.3);
  outline-offset: 0;
}
</style>
