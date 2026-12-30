<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onDeactivated, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { useToast } from '@/plugins/api/composables/useToast'
import Icon from '@/components/ui/Icon.vue'
import { droppedFiles, pickedFiles, readSkillFiles, SkillUploadError, validateSkillFiles, type SkillUpload } from '../../lib/agent/skillUploads'
import AgentSkillCreateDialog from './AgentSkillCreateDialog.vue'
import AgentSkillGrid from './AgentSkillGrid.vue'
import AgentSkillFolder from './AgentSkillFolder.vue'
import { buildFrontmatter } from '@/plugins/api/shared/frontmatter'
import { skillEntries } from '../../lib/agent/agentSkills'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'

const props = defineProps<{ draft: AgentStudioDraft; isMobile: boolean }>()
const { t } = useI18n()
const entries = computed(() => skillEntries(props.draft.files))
const current = ref('')
const editing = computed(() => entries.value.find(entry => entry.name === current.value))
const folder = ref<InstanceType<typeof AgentSkillFolder>>()
const toast = useToast()
const fileInput = ref<HTMLInputElement>()
const dirInput = ref<HTMLInputElement>()
const dropDir = ref<string>()
const reading = ref(false)
const creating = ref(false)
const removing = ref(false)

function clearDrag() {
  dropDir.value = undefined
}
onDeactivated(clearDrag)

function targetDir(event: DragEvent) {
  const dir = event.target instanceof Element && event.target.closest<HTMLElement>('[data-skill-dir]')?.dataset.skillDir
  return editing.value && dir ? dir + '/' : ''
}

function dragOver(event: DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  event.stopPropagation()
  event.dataTransfer.dropEffect = reading.value ? 'none' : 'copy'
  if (!reading.value) dropDir.value = targetDir(event)
}
function dragLeave(event: DragEvent) {
  if (event.relatedTarget instanceof Node && (event.currentTarget as Element).contains(event.relatedTarget)) return
  clearDrag()
}
function drop(event: DragEvent) {
  clearDrag()
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  event.stopPropagation()
  if (!reading.value) void upload(droppedFiles(event.dataTransfer), targetDir(event))
}
function pick(event: Event) {
  const input = event.target as HTMLInputElement
  const files = pickedFiles(input.files ?? [])
  input.value = ''
  if (files.length && !reading.value) void upload(files, '')
}

let disposed = false
onBeforeUnmount(() => { disposed = true })

async function upload(source: SkillUpload[] | Promise<SkillUpload[]>, dir: string) {
  const draft = props.draft
  const root = editing.value?.root
  const prefix = (root ?? 'skills/') + dir
  reading.value = true
  try {
    const files = await readSkillFiles(await source, prefix)
    if (disposed || props.draft !== draft || root !== editing.value?.root) return
    const imported = validateSkillFiles(files, draft.files, !!root)
    draft.files.push(...files)
    if (root) {
      await nextTick()
      folder.value?.open(files[0].path.slice(root.length))
    } else if (imported.length === 1) {
      current.value = imported[0]
    }
    toast.success(t('pages.agentStudio.library.uploaded', files.length))
  } catch (err) {
    if (disposed) return
    const { key, path } = err instanceof SkillUploadError ? err : new SkillUploadError('readFailed')
    toast.error(t('pages.agentStudio.library.' + key, { path }))
  } finally {
    reading.value = false
  }
}

function showCards() {
  current.value = ''
  creating.value = removing.value = false
}
watch(() => props.draft.name, showCards)

function create(name: string) {
  props.draft.files.push({
    path: 'skills/' + name + '/SKILL.md',
    content: buildFrontmatter({ name }) + '# ' + name + '\n\n',
  })
  current.value = name
  creating.value = false
  void nextTick(() => folder.value?.startEditing())
}
function remove() {
  if (!editing.value) return
  const prefix = editing.value.root
  props.draft.files = props.draft.files.filter(file => !file.path.startsWith(prefix))
  showCards()
}
</script>

<template>
  <section
    data-testid="agent-skills" class="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
    :aria-busy="reading" @dragenter.capture="dragOver" @dragover.capture="dragOver"
    @dragleave.capture="dragLeave" @drop.capture="drop" @dragend="clearDrag"
  >
    <input ref="fileInput" type="file" multiple class="hidden" data-testid="skill-upload-files" @change="pick" />
    <input ref="dirInput" type="file" webkitdirectory multiple class="hidden" data-testid="skill-upload-directory" @change="pick" />
    <AgentSkillFolder
      v-if="editing" ref="folder" :key="editing.name" :entry="editing" :draft="draft" :is-mobile="isMobile"
      :drop-dir="dropDir" class="mt-3 sm:mt-4" @back="showCards" @remove="removing = true"
      @upload="$event === 'folder' ? dirInput?.click() : fileInput?.click()"
    />
    <template v-else>
      <header class="toolbar-inline-row flex shrink-0 flex-wrap items-center justify-end gap-2 sm:my-1.5">
        <AppButton variant="outline" :icon="isMobile ? undefined : 'arrow-up'" :size="isMobile ? 'sm' : 'md'" class="min-h-9" data-testid="skill-import-folder" @click="dirInput?.click()">
          {{ t('pages.agentStudio.library.uploadFolder') }}
        </AppButton>
        <AppButton v-if="entries.length" variant="primary" :glow="false" :icon="isMobile ? undefined : 'plus'" :size="isMobile ? 'sm' : 'md'" class="min-h-9" data-testid="skill-add" @click="creating = true">
          {{ t('pages.agentStudio.library.add') }}
        </AppButton>
      </header>
      <div class="scroll-area min-h-0 flex-1 overflow-auto pb-14 sm:pb-8">
        <AgentSkillGrid v-if="entries.length" :entries="entries" @open="current = $event.name" />
        <button
          v-else type="button" data-testid="skill-add"
          class="flex min-h-32 w-full flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-accent/40 bg-accent/[.03] p-4 text-sm font-medium text-accent-2 transition-colors hover:border-accent hover:bg-accent-dim focus-visible:outline-accent"
          @click="creating = true"
        >
          <span class="grid size-8 place-items-center rounded-lg bg-accent-dim"><Icon name="plus" :size="19" /></span>
          {{ t('pages.agentStudio.library.add') }}
        </button>
      </div>
    </template>
    <div
      v-if="reading || dropDir !== undefined" role="status" data-testid="skill-drop-hint"
      class="pointer-events-none absolute inset-x-0 bottom-0 top-3 z-30 flex items-end justify-center rounded-xl border-2 border-dashed border-accent bg-accent/[.04] px-3 pb-14 sm:top-4"
    >
      <div class="flex min-w-0 items-center gap-2 rounded-lg border border-accent/40 bg-surface px-4 py-2.5 text-[13px] font-medium text-accent-2 shadow-card">
        <Icon :name="reading ? 'spinner' : 'arrow-up'" :size="16" class="shrink-0" />
        <span class="truncate">{{ reading ? t('pages.agentStudio.library.reading') : editing
          ? t('pages.agentStudio.library.dropInto', { path: editing.name + '/' + dropDir })
          : t('pages.agentStudio.library.dropSkill') }}</span>
      </div>
    </div>
    <AgentSkillCreateDialog
      v-if="creating" :files="draft.files"
      @close="creating = false" @create="create"
    />
    <AppModal close-on-esc trap-focus :close-label="t('common.buttons.close')" :open="removing" :title="t('pages.agentStudio.library.delete')" :width="420" @close="removing = false">
      <p class="text-[13px] leading-6 text-txt2">{{ t('pages.agentStudio.library.confirm', { name: current }) }}</p>
      <template #footer>
        <AppButton variant="ghost" @click="removing = false">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton variant="danger" data-testid="skill-remove" @click="remove">{{ t('pages.agentStudio.explorer.delete') }}</AppButton>
      </template>
    </AppModal>
  </section>
</template>
