<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AgentCardGrid from './AgentCardGrid.vue'
import Icon from '@/components/ui/Icon.vue'
import { useToast } from '@/plugins/api/composables/useToast'
import { copyToClipboard } from '@/plugins/api/shared/copyToClipboard'
import type { SkillEntry } from '../../lib/agent/agentSkills'

defineProps<{
  entries: SkillEntry[]
}>()
const emit = defineEmits<{ open: [entry: SkillEntry] }>()
const { t } = useI18n()
const toast = useToast()

async function copyCommand(name: string) {
  if (await copyToClipboard('/skill ' + name)) toast.success(t('common.markdown.copied'))
  else toast.error(t('common.toast.copyFailed'))
}
</script>

<template>
  <AgentCardGrid data-testid="skill-grid">
    <li
      v-for="entry in entries" :key="entry.name"
      class="relative flex min-w-0 flex-col rounded-xl border border-line bg-surface px-4 pb-3 pt-4 transition-[border-color,box-shadow] hover:border-accent/40 hover:shadow-sm focus-within:border-accent/60"
    >
      <div class="flex min-w-0 items-center gap-2.5">
        <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-accent-dim text-accent-2">
          <Icon name="skills" :size="17" :interactive="false" />
        </span>
        <button
          type="button"
          class="group flex min-w-0 flex-1 items-center gap-2 text-left text-sm font-semibold text-txt outline-none after:absolute after:inset-0 after:rounded-xl hover:text-accent-2 focus-visible:after:ring-2 focus-visible:after:ring-accent/60"
          :data-testid="'skill-edit-' + entry.name"
          :aria-label="t('pages.agentStudio.library.edit', { name: entry.name })"
          :title="entry.title" @click="emit('open', entry)"
        >
          <span class="min-w-0 flex-1 truncate">{{ entry.title }}</span>
          <Icon name="edit" :size="15" class="shrink-0 text-txt3 group-hover:text-accent-2" />
        </button>
      </div>
      <p class="mb-3 mt-2.5 line-clamp-2 min-h-10 break-words text-[13px] leading-5 text-txt2">
        {{ entry.description || t('pages.agentStudio.library.noDescription') }}
      </p>
      <div class="mt-auto flex min-w-0 items-center gap-2">
        <button
          type="button" :data-testid="'skill-copy-' + entry.name"
          class="relative inline-flex min-w-0 items-center gap-1.5 rounded-md bg-elevated px-2 py-1 text-xs text-txt2 hover:bg-accent-dim hover:text-accent-2 focus-visible:outline-accent"
          :aria-label="t('pages.agentStudio.library.copy', { name: entry.name })"
          :title="t('pages.agentStudio.library.copy', { name: entry.name })"
          @click="copyCommand(entry.name)"
        >
          <code class="truncate">/skill {{ entry.name }}</code>
          <Icon name="copy" :size="12" class="shrink-0" />
        </button>
        <span class="ml-auto inline-flex shrink-0 items-center gap-1 text-xs tabular-nums text-txt3" :title="t('pages.agentStudio.library.files')">
          <Icon name="folder" :size="13" :interactive="false" />{{ t('pages.agentStudio.library.fileCount', entry.files.length) }}
        </span>
      </div>
    </li>
  </AgentCardGrid>
</template>
