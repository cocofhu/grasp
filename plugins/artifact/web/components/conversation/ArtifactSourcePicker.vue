<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import Icon from '@/components/ui/Icon.vue'

const source = defineModel<string>({ required: true })
const { t } = useI18n()
const keyboard = ref(false)
const choices = computed(() => [
  { id: '', label: t('pages.reactArtifactStage.allSources'), icon: 'layers' },
  { id: 'local', label: t('pages.reactArtifactStage.local'), icon: 'chat' },
  { id: 'shared', label: t('pages.reactArtifactStage.shared'), icon: 'users' },
  { id: 'referenced', label: t('pages.reactArtifactStage.referenced'), icon: 'paperclip' },
])
const selected = computed(() => choices.value.find(choice => choice.id === source.value) ?? choices.value[0]!)
</script>

<template>
  <ConversationPickerShell :label="selected.label" class="source-picker" test-id="artifact-grid-source"
    :panel-width="176" panel-align="end" flat compact @open="keyboard = false">
    <template #default="{ close }">
      <div class="source-options" :class="{ keyboard }" @keydown="keyboard = true" @pointermove="keyboard = false">
        <button v-for="choice in choices" :key="choice.id" type="button" data-picker-opt role="option"
          class="source-option" :data-testid="'artifact-source-' + (choice.id || 'all')"
          :aria-selected="choice.id === source" @click="source = choice.id; close()">
          <Icon :name="choice.icon" :size="16" class="shrink-0 text-txt2" :interactive="false" />
          {{ choice.label }}
          <Icon v-if="choice.id === source" name="check" :size="15" class="ml-auto" :interactive="false" />
        </button>
      </div>
    </template>
  </ConversationPickerShell>
</template>

<style scoped>
.source-picker :deep(.conversation-picker__trigger) {
  height: 28px;
  padding: 0 7px;
  gap: 5px;
  border-radius: 7px;
  color: rgb(var(--c-txt2));
  font-weight: 400;
}
.source-picker :deep(.conversation-picker__trigger:hover:not(:disabled)),
.source-picker :deep(.conversation-picker__trigger[aria-expanded=true]) {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-txt) / .055);
}
.source-options:not(.keyboard):has(.source-option:hover) .source-option[data-picker-opt]:focus-visible:not(:hover),
.source-options.keyboard:has(:focus-visible) .source-option[data-picker-opt]:hover:not(:focus-visible) {
  background: transparent;
  outline: none;
}
@media (pointer: coarse) {
  .source-picker :deep(.conversation-picker__trigger) { height: 40px; }
  .source-options .source-option[data-picker-opt][role=option] { min-height: 44px; }
}
</style>
