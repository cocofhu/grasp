<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPickerShell from '@/components/conversation/ConversationPickerShell.vue'
import type { WorkspaceMode } from '@/lib/conversation/workspaceChoice'

const props = defineProps<{ modelValue: WorkspaceMode; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [kind: WorkspaceMode] }>()
const choices = ['inherit', 'isolated'] as const
const { t } = useI18n()
function choose(kind: WorkspaceMode, close: () => void) {
  emit('update:modelValue', kind)
  close()
}
</script>
<template>
  <ConversationPickerShell
    class="workspace-mode"
    :class="{ 'mode-isolated': modelValue === 'isolated' }"
    :label="t('projects.workspaceMode.' + modelValue + '.title')"
    :disabled="disabled"
    :panel-width="306"
    panel-align="end"
    flat
    compact
    test-id="workspace-mode"
  >
    <template #trigger>
      <Icon
        :name="modelValue === 'inherit' ? 'layers' : 'workspace-isolated'"
        :size="17"
        :interactive="false"
        class="mode-symbol"
      />
    </template>
    <template #label="{ label }">
      <span class="sr-only">{{ label }}</span>
      <span class="mode-long" aria-hidden="true">{{ label }}</span>
      <span class="mode-short" aria-hidden="true">{{ t('projects.workspaceMode.' + modelValue + '.short') }}</span>
    </template>
    <template #default="{ close }">
      <button
        v-for="kind in choices"
        :key="kind"
        type="button"
        role="option"
        data-picker-opt
        :data-testid="'workspace-mode-' + kind"
        class="mode-option"
        :aria-selected="kind === props.modelValue"
        @click="choose(kind, close)"
      >
        <Icon
          :name="kind === 'inherit' ? 'layers' : 'workspace-isolated'"
          :size="18"
          :interactive="false"
          class="mode-symbol"
        />
        <span class="mode-copy">
          <span>{{ t('projects.workspaceMode.' + kind + '.title') }}</span>
          <span>{{ t('projects.workspaceMode.' + kind + '.help') }}</span>
        </span>
        <Icon v-if="modelValue === kind" class="mode-tick" name="check" :interactive="false" :size="16" />
      </button>
    </template>
  </ConversationPickerShell>
</template>

<style>
/* Only the composer opened inside a task has a choice of worktree. */
.in-workspace .home-composer .workspace-mode {
  flex: none;
  max-width: none;
  margin-right: 5px;
}
.in-workspace .home-composer .workspace-mode .conversation-picker__trigger {
  gap: 6px;
  min-height: 34px;
  padding: 0 7px;
  font-size: 12.5px;
  line-height: 18px;
  font-weight: 500;
  color: rgb(var(--c-txt2));
  white-space: nowrap;
}
.in-workspace .home-composer .workspace-mode.mode-isolated .conversation-picker__trigger {
  color: light-dark(#684db2, #c8b1fa);
}
.in-workspace
  .home-composer
  .workspace-mode
  .conversation-picker__trigger:is(:hover, [aria-expanded='true']):not(:disabled) {
  background: rgb(var(--c-txt) / 0.05);
}
.mode-symbol {
  flex: none;
}
.mode-short {
  display: none;
}
[data-testid='workspace-mode-panel'] .conversation-picker__list {
  display: grid;
  gap: 2px;
}
[data-testid='workspace-mode-panel'] .conversation-picker__list .mode-option {
  display: grid;
  grid-template-columns: 20px minmax(0, 1fr) 17px;
  gap: 9px;
  align-items: start;
  border: none;
  border-radius: 8px;
  padding: 10px;
  font-size: 13px;
  line-height: 20px;
}
[data-testid='workspace-mode-panel'] .conversation-picker__list .mode-option[aria-selected='true'] {
  background: rgb(var(--c-txt) / 0.038);
}
[data-testid='workspace-mode-panel'] .conversation-picker__list .mode-option:is(:hover, :focus-visible) {
  background: rgb(var(--c-accent) / 0.08);
}
[data-testid='workspace-mode-panel'] .mode-symbol {
  justify-self: center;
  margin-top: 1px;
  color: rgb(var(--c-txt2));
}
[data-testid='workspace-mode-panel'] .mode-tick {
  margin-top: 2px;
  color: rgb(var(--c-accent-2));
  stroke-width: 2;
}
.mode-copy {
  display: grid;
  gap: 2px;
  font-weight: 500;
}
.mode-copy > :last-child {
  font-size: 12px;
  font-weight: 400;
  line-height: 18px;
  color: light-dark(#646b78, #aaafbc);
  text-wrap: pretty;
}
@container home-composer (max-width:540px) {
  .workspace-mode .mode-long {
    display: none;
  }
  .workspace-mode .mode-short {
    display: inline;
  }
  .in-workspace .home-composer .workspace-mode {
    margin-right: 0;
  }
  .in-workspace .home-composer .workspace-mode .conversation-picker__trigger {
    font-size: 12px;
    gap: 3px;
    padding-inline: 4px;
    min-height: 38px;
  }
}
@container home-composer (max-width:395px) {
  .workspace-mode .mode-symbol {
    display: none;
  }
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) {
    gap: 2px;
  }
}
/* Keep the agent, model and workspace names together on a single row. */
@container home-composer (max-width:440px) {
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) .conversation-model-effort {
    display: none;
  }
}
@container home-composer (max-width:397px) {
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) :is(.vendor-mark, .conversation-agent-avatar) {
    display: none;
  }
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) .conversation-picker__trigger {
    padding-inline: 3px;
    gap: 3px;
  }
}
@container home-composer (max-width:329px) {
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) {
    padding-inline: 4px;
  }
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) .conversation-picker__trigger {
    padding-inline: 2px;
    gap: 2px;
  }
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) [data-testid='home-plus'] {
    width: 36px;
    min-width: 36px;
  }
}
@container home-composer (max-width:307px) {
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) .composer-tools .conversation-picker__chev {
    display: none;
  }
  .in-workspace .home-composer .chat-toolbar:has(.workspace-mode) .composer-tools {
    gap: 3px;
  }
}
/* The avatar has a negative gutter. Keep the full worktree button inside
   the heading so focusing it cannot scroll the title and close its details. */
.conversation-pane .conversation-heading > .ws-heading {
  margin-inline: 0;
}
</style>
