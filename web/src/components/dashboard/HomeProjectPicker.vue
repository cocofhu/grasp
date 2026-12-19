<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import SoloPickerShell from '@/components/solo/SoloPickerShell.vue'
import ProjectIcon from '@/components/projects/ProjectIcon.vue'
import Icon from '@/components/ui/Icon.vue'
import { useProjects } from '@/lib/solo/useProjects'

defineProps<{ disabled: boolean; counts: ReadonlyMap<string, number> }>()
const { t } = useI18n()
const { projects, home, selection, manager } = useProjects()
const options = computed(() => projects.value.map((project) => ({
  id: project.id,
  personal: project.personal,
  label: project.personal ? t('projects.personal') : project.name,
})))
const current = computed(() => options.value.find((option) => option.id === home.value?.id))

function matches(query: string) {
  return options.value.filter((option) => option.label.toLowerCase().includes(query))
}
</script>

<template>
  <SoloPickerShell
    class="home-project"
    test-id="home-project"
    :label="current?.label || t('projects.pick')"
    :disabled="disabled"
    :search-placeholder="t('projects.pick')"
    :panel-width="288"
    panel-align="end"
    flat
  >
    <template #trigger>
      <ProjectIcon :personal="current?.personal" />
      <span class="sr-only">{{ t('projects.location') }}</span>
    </template>
    <template #default="{ close, query }">
      <button
        v-for="option in matches(query)"
        :key="option.id"
        type="button"
        role="option"
        data-picker-opt
        :aria-selected="current?.id === option.id"
        @click="selection = option.id; close()"
      >
        <ProjectIcon :personal="option.personal" :size="17" />
        <span class="min-w-0 flex-1 truncate" :title="option.label">{{ option.label }}</span>
        <span class="shrink-0 text-xs text-txt2">{{ t('projects.count', { count: counts.get(option.id) || 0 }) }}</span>
        <Icon name="check" :size="15" class="shrink-0 text-accent-2" :class="{ invisible: current?.id !== option.id }" />
      </button>
      <div v-if="!matches(query).length" class="solo-picker-empty" role="status">{{ t('projects.noMatch') }}</div>
    </template>
    <template #footer="{ close }">
      <button type="button" data-picker-opt @click="close(false); manager = { kind: 'project' }">
        <Icon name="plus" :size="17" class="text-txt2" />{{ t('projects.newProject') }}
      </button>
    </template>
  </SoloPickerShell>
</template>

<style scoped>
.home-project {
  max-width: min(32%, 220px);
  margin-right: 4px;
}
.home-project :deep(.solo-picker__trigger) {
  gap: 7px;
  padding-inline: 10px;
  border-radius: 10px;
  background: rgb(var(--c-accent) / .065);
}
.home-project :deep(.solo-picker__trigger:hover:not(:disabled)),
.home-project :deep(.solo-picker__trigger[aria-expanded='true']) {
  background: rgb(var(--c-accent) / .12);
}
@container home-composer (max-width: 520px) {
  .home-project {
    max-width: calc(100% - 64px);
  }
  .home-project :deep(.solo-picker__trigger) {
    min-height: 38px;
  }
}
</style>
