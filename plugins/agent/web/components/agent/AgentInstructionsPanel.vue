<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import MarkdownSplitEditor from './MarkdownSplitEditor.vue'
import { instructionsPath } from '../../lib/agent/agentSkills'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'

const props = defineProps<{ draft: AgentStudioDraft; isMobile: boolean }>()
const editor = ref<InstanceType<typeof MarkdownSplitEditor>>()
const own = computed(() => props.draft.files.find(file => file.path === instructionsPath))

// An empty file should be writable even if the last Markdown view was preview-only.
watch(editor, instance => {
  if (!own.value?.content) instance?.startEditing?.()
})

function edit(content: string) {
  if (own.value) own.value.content = content
  else props.draft.files.push({ path: instructionsPath, content })
}
defineExpose({ editor })
</script>

<template>
  <section data-testid="agent-instructions" class="flex min-h-0 min-w-0 flex-1 flex-col pt-3 sm:pt-4">
    <div class="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border border-line">
      <MarkdownSplitEditor
        ref="editor"
        :model-value="own?.content ?? ''"
        :file-path="instructionsPath" :external-toolbar="!isMobile"
        :variant="isMobile ? 'stack' : 'split'" @update:model-value="edit"
      />
    </div>
  </section>
</template>
