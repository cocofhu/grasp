<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppActionMenu from '@/components/ui/AppActionMenu.vue'
import Icon from '@/components/ui/Icon.vue'
import AppSwitch from '@/components/ui/AppSwitch.vue'
import { useRoutingCopy } from '@/lib/agent/modelRouting'

const props = withDefaults(defineProps<{ name: string; active?: boolean; prefix: string; recordId: string; showEdit?: boolean; showToggle?: boolean }>(), { active: true, showEdit: true, showToggle: true })
const emit = defineEmits<{ edit: []; toggle: []; remove: [] }>()
const c = useRoutingCopy()
const { t } = useI18n()
function testId(action: string) { return `${props.prefix}-${action}-${props.recordId}` }
</script>

<template>
  <div class="model-record-actions">
    <button v-if="showEdit" type="button" class="model-record-edit" :aria-label="c.edit" :title="c.edit" :data-testid="testId('edit')" @click="emit('edit')"><Icon name="edit" :size="15" /></button>
    <AppActionMenu compact focus-on-click class="model-record-more" :menu-label="name" v-slot="{ close }" :label="`${t('pages.agentStudio.tree.moreActions')} · ${name}`"
      :data-testid="testId('more')" :menu-testid="testId('menu')">
      <button type="button" role="menuitem" tabindex="-1" class="model-record-delete" :aria-label="`${c.remove} · ${name}`" :data-testid="testId('delete')" @click="close(); emit('remove')"><Icon name="trash" :size="14" />{{ c.remove }}</button>
    </AppActionMenu>
    <AppSwitch v-if="showToggle" :model-value="active" :aria-label="`${active ? c.disable : c.enable} · ${name}`" :data-testid="testId('toggle')" @update:model-value="emit('toggle')" />
  </div>
</template>

<style scoped>
.model-record-actions { display: flex; align-items: center; gap: 5px; }
.model-record-edit, .model-record-actions :deep(.model-record-more) { display: inline-flex; height: 28px; align-items: center; justify-content: center; border: 0; border-radius: var(--radius-6); background: transparent; color: rgb(var(--c-txt2)); cursor: pointer; }
.model-record-edit { width: 28px; color: rgb(var(--c-txt3)); }
.model-record-actions :deep(.model-record-more) { width: 28px; color: rgb(var(--c-txt3)); }
.model-record-edit:hover, .model-record-actions :deep(.model-record-more):hover { background: rgb(var(--c-elevated)); color: rgb(var(--c-txt)); }
.model-record-actions :deep(button:focus-visible), .model-record-delete:focus-visible { outline: 2px solid rgb(var(--c-accent) / .5); outline-offset: 2px; }
.model-record-delete { display: flex; width: 100%; min-height: 32px; align-items: center; gap: 9px; border: 0; border-radius: var(--radius-5); padding: 6px 9px; background: transparent; color: rgb(var(--c-err)); text-align: left; font-size: var(--font-size-control); cursor: pointer; }
.model-record-delete:hover, .model-record-delete:focus-visible { background: rgb(var(--c-elevated)); }
</style>
