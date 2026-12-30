<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { readSkillText } from '../../lib/agent/skillUploads'
import { skillFolders, skillPathError, type SkillEntry } from '../../lib/agent/agentSkills'

const props = defineProps<{ entry: SkillEntry; dir?: string; source?: string }>()
const emit = defineEmits<{ close: []; submit: [relative: string, content: string] }>()
const { t } = useI18n()
const path = ref(props.source?.slice(props.entry.root.length) ?? props.dir ?? '')
const input = ref<HTMLInputElement>()
const picker = ref<HTMLInputElement>()
const imported = ref<{ name: string; content: string }>()
const reading = ref(false)
const failed = ref(false)
const folder = computed(() => path.value.slice(0, path.value.lastIndexOf('/') + 1))
const error = computed(() => skillPathError(props.entry, path.value, props.source))
const incomplete = computed(() => !path.value || path.value.endsWith('/'))
const disabled = computed(() => failed.value || reading.value || !!error.value || props.entry.root + path.value === props.source)

function changeFolder(dir: string) {
  path.value = (folder.value === dir ? '' : dir) + path.value.slice(folder.value.length)
  input.value?.focus()
}

async function importText(event: Event) {
  const el = event.target as HTMLInputElement
  const file = el.files?.[0]
  el.value = ''
  if (!file || reading.value) return
  reading.value = true
  failed.value = false
  try {
    const content = await readSkillText(file)
    imported.value = { name: file.name, content }
    path.value = folder.value + file.name
  } catch {
    failed.value = true
  } finally {
    reading.value = false
  }
}

function submit() {
  if (!disabled.value) emit('submit', path.value, imported.value?.content || '')
}
</script>

<template>
  <AppModal
    open :width="490" :title="t(source ? 'pages.agentStudio.library.moveFile' : 'pages.agentStudio.explorer.newFile')"
    close-on-esc trap-focus :close-on-backdrop="false" :close-label="t('common.buttons.close')" @close="emit('close')"
  >
    <div class="flex flex-col gap-4 text-[13px] text-txt">
      <div>
        <label class="flex flex-col gap-2">
          <span class="flex items-center gap-1.5 text-txt2">
            <Icon name="folder" :size="15" /><code class="truncate">{{ entry.root }}</code>
          </span>
          <input
            ref="input" v-model="path" data-testid="skill-file-path" autofocus required autocomplete="off" spellcheck="false"
            class="h-10 w-full rounded-lg border border-line bg-base px-3 font-mono outline-none focus:border-accent focus:ring-2 focus:ring-accent/10"
            :placeholder="t('pages.agentStudio.explorer.filePlaceholder')" :aria-label="t('pages.agentStudio.explorer.fileName')"
            :aria-invalid="!incomplete && !!error" @input="failed = false" @keydown.enter.prevent="submit"
          />
        </label>
        <p v-if="!incomplete && error" role="alert" class="mt-1.5 text-xs text-err">{{ t(error) }}</p>
      </div>
      <div class="grid grid-cols-3 gap-2">
        <button
          v-for="preset in skillFolders" :key="preset.dir" type="button" :data-testid="'skill-dir-' + preset.label"
          class="flex min-w-0 flex-col gap-1.5 rounded-lg border p-2 text-left transition-colors hover:border-accent/60 sm:p-3"
          :aria-pressed="folder === preset.dir" :class="folder === preset.dir ? 'border-accent/60 bg-accent-dim text-accent-2' : 'border-line text-txt2'"
          @click="changeFolder(preset.dir)"
        >
          <span class="flex items-center gap-1.5 font-medium"><Icon :name="preset.icon" :size="15" />{{ t('pages.agentStudio.library.' + preset.label) }}</span>
          <code class="text-[11px]">{{ preset.dir }}</code>
        </button>
      </div>
      <template v-if="!source">
        <input ref="picker" type="file" class="hidden" data-testid="skill-file-input" @change="importText" />
        <div class="flex flex-wrap items-center gap-2">
          <span v-if="imported" class="flex min-w-0 items-center gap-2 rounded-md bg-elevated px-2 py-1.5">
            <Icon name="paperclip" :size="14" /><span class="truncate">{{ imported.name }}</span>
            <button type="button" :aria-label="t('pages.agentStudio.library.clearImport')" @click="imported = undefined"><Icon name="close" :size="14" /></button>
          </span>
          <template v-else>
            <AppButton variant="outline" icon="paperclip" size="sm" :loading="reading" @click="picker?.click()">{{ t('pages.agentStudio.library.importFile') }}</AppButton>
            <span class="text-xs" :class="failed ? 'text-err' : 'text-txt3'" :role="failed ? 'alert' : undefined">{{ t(failed ? 'pages.agentStudio.library.importFailed' : 'pages.agentStudio.library.textOnly') }}</span>
          </template>
        </div>
      </template>
    </div>
    <template #footer>
      <AppButton variant="ghost" @click="emit('close')">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="primary" data-testid="skill-file-submit" :disabled="disabled" @click="submit">
        {{ t(source ? 'common.buttons.confirm' : 'pages.agentStudio.library.createEdit') }}
      </AppButton>
    </template>
  </AppModal>
</template>
