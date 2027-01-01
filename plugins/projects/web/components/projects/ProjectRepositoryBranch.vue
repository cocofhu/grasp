<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'

defineProps<{ id: string; enabled: boolean }>()
const branch = defineModel<string>()
const { t } = useI18n()
</script>

<template>
  <label class="branch" :class="{ selected: enabled }" :title="branch || t('projects.baseDefault')">
    <Icon name="branch" :size="14" :interactive="false" />
    <span class="editor">
      <span aria-hidden="true">{{ branch || t('pages.repositories.form.defaultBranch') }}</span>
      <input v-model="branch" :disabled="!enabled" :data-testid="'repository-branch-' + id"
        :aria-label="t('projects.projectBranch')" :placeholder="t('projects.baseDefault')"
        autocapitalize="off" autocorrect="off" spellcheck="false" />
    </span>
    <Icon name="edit" :size="12" :interactive="false" class="edit" />
  </label>
</template>

<style scoped>
.branch {
  position: relative;
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 106px;
  max-width: 42cqi;
  padding: 0 9px;
  height: 30px;
  border: 1px solid transparent;
  border-radius: 8px;
  color: light-dark(#777781, #9c9bac);
  font-size: 12px;
}
.branch :deep(svg) { flex-shrink: 0; }
.branch.selected {
  color: light-dark(#595866, #cccbd7);
  background: light-dark(#f5f5f9, #2a2932);
  cursor: text;
}
.branch.selected:hover { background: rgb(var(--c-accent) / .09); }
.branch.selected:focus-within {
  width: 42cqi;
  background: rgb(var(--c-surface));
  border-color: #9783fc;
  box-shadow: 0 0 0 2px rgb(var(--c-accent) / .12);
}
.editor {
  position: relative;
  flex: 1;
  min-width: 0;
}
.editor > * {
  display: block;
  line-height: 24px;
  white-space: pre;
  overflow: hidden;
}
.editor span { text-overflow: ellipsis; }
.branch:focus-within .editor span { visibility: hidden; }
.editor input {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  background: transparent;
  outline: none;
  opacity: 0;
}
.editor input:focus { opacity: 1; }
.editor input::placeholder { color: inherit; opacity: .7; }
.edit { opacity: 0; margin-left: auto; }
.selected .edit { opacity: .7; }
@container (max-width: 400px) {
  .branch { min-width: 88px; }
}
@container (max-width: 365px) {
  .branch { padding-inline: 6px; gap: 4px; height: 34px; min-width: 76px; max-width: 41cqi; }
  .edit { display: none; }
}
@container (max-width: 280px) {
  .branch { padding-inline: 5px; min-width: 60px; }
  .branch :deep(svg) { display: none; }
}
@media (prefers-reduced-motion: no-preference) {
  .branch { transition: background-color .18s, border-color .18s, color .18s; }
}
</style>
