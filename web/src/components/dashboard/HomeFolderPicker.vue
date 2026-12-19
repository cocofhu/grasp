<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import SoloPickerShell from '@/components/solo/SoloPickerShell.vue'
import Icon from '@/components/ui/Icon.vue'
import { useFolders } from '@/lib/solo/useFolders'

defineProps<{ disabled: boolean; counts: ReadonlyMap<string, number> }>()
const { t } = useI18n()
const { folders, home, selection, manager } = useFolders()
const options = computed(() => folders.value.map((folder) => ({
  id: folder.id,
  label: folder.personal ? t('folders.personal') : folder.name,
})))
const current = computed(() => options.value.find((option) => option.id === home.value?.id))

function matches(query: string) {
  return options.value.filter((option) => option.label.toLowerCase().includes(query))
}
</script>

<template>
  <SoloPickerShell
    class="home-folder"
    test-id="home-folder"
    :label="current?.label || t('folders.pick')"
    :disabled="disabled"
    :search-placeholder="t('folders.pick')"
    :panel-width="288"
    panel-align="end"
    flat
  >
    <template #trigger>
      <Icon name="folder" :size="18" class="shrink-0 text-accent-2" />
      <span class="sr-only">{{ t('folders.location') }}</span>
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
        <Icon name="folder" :size="17" class="shrink-0" :class="current?.id === option.id ? 'text-accent-2' : 'text-txt2'" />
        <span class="min-w-0 flex-1 truncate" :title="option.label">{{ option.label }}</span>
        <span class="shrink-0 text-xs text-txt2">{{ t('folders.count', { count: counts.get(option.id) || 0 }) }}</span>
        <Icon name="check" :size="15" class="shrink-0 text-accent-2" :class="{ invisible: current?.id !== option.id }" />
      </button>
      <div v-if="!matches(query).length" class="solo-picker-empty" role="status">{{ t('folders.noMatch') }}</div>
    </template>
    <template #footer="{ close }">
      <button type="button" data-picker-opt @click="close(false); manager = { kind: 'folder' }">
        <Icon name="plus" :size="17" class="text-txt2" />{{ t('folders.newFolder') }}
      </button>
    </template>
  </SoloPickerShell>
</template>

<style scoped>
.home-folder {
  max-width: min(32%, 220px);
  margin-right: 4px;
}
.home-folder :deep(.solo-picker__trigger) {
  gap: 7px;
  padding-inline: 10px;
  border-radius: 10px;
  background: rgb(var(--c-accent) / .065);
}
.home-folder :deep(.solo-picker__trigger:hover:not(:disabled)),
.home-folder :deep(.solo-picker__trigger[aria-expanded='true']) {
  background: rgb(var(--c-accent) / .12);
}
@container home-composer (max-width: 520px) {
  .home-folder {
    max-width: calc(100% - 64px);
  }
  .home-folder :deep(.solo-picker__trigger) {
    min-height: 38px;
  }
}
</style>
