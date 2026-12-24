<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import ProjectIcon from '@plugins/projects/web/contracts/ProjectIcon.vue'
import Icon from '@/components/ui/Icon.vue'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'

defineProps<{ disabled: boolean; counts: ReadonlyMap<string, number> }>()
const { t } = useI18n()
const emit = defineEmits<{ select: [id: string] }>()
const { projects, home, manager } = useProjects()

function matches(query: string) {
  return projects.value.filter((project) => project.name.toLowerCase().includes(query))
}
</script>

<template>
  <ConversationPickerShell
    class="home-project"
    test-id="home-project"
    :label="home?.name || t('projects.pick')"
    :disabled="disabled"
    :search-placeholder="t('projects.pick')"
    :panel-width="288"
    panel-align="end"
    flat
  >
    <template #trigger>
      <ProjectIcon :project-id="home?.id" :draft="home?.icon" />
      <span class="sr-only">{{ t('projects.location') }}</span>
    </template>
    <template #default="{ close, query }">
      <button
        v-for="option in matches(query)"
        :key="option.id"
        type="button"
        role="option"
        data-picker-opt
        :aria-selected="home?.id === option.id"
        @click="close(false); emit('select', option.id)"
      >
        <ProjectIcon :project-id="option.id" :draft="option.icon" :size="17" />
        <span class="min-w-0 flex-1 truncate" :title="option.name">{{ option.name }}</span>
        <span class="shrink-0 text-xs text-txt2">{{ t('projects.count', { count: counts.get(option.id) || 0 }) }}</span>
        <Icon name="check" :size="15" class="shrink-0 text-accent-2" :class="{ invisible: home?.id !== option.id }" />
      </button>
      <div v-if="!matches(query).length" class="conversation-picker-empty" role="status">{{ t('projects.noMatch') }}</div>
    </template>
    <template #footer="{ close }">
      <button type="button" data-picker-opt @click="close(false); manager = { kind: 'project' }">
        <Icon name="plus" :size="17" class="text-txt2" />{{ t('projects.newProject') }}
      </button>
    </template>
  </ConversationPickerShell>
</template>

<style scoped>
.home-project {
  max-width: min(32%, 220px);
  margin-right: 4px;
}
.home-project :deep(.conversation-picker__trigger) {
  gap: 7px;
  padding-inline: 10px;
  border-radius: 10px;
  background: rgb(var(--c-accent) / .065);
}
.home-project :deep(.conversation-picker__trigger:hover:not(:disabled)),
.home-project :deep(.conversation-picker__trigger[aria-expanded='true']) {
  background: rgb(var(--c-accent) / .12);
}
@container home-composer (max-width: 520px) {
  .home-project {
    max-width: calc(100% - 64px);
  }
  .home-project :deep(.conversation-picker__trigger) {
    min-height: 38px;
  }
}
</style>
