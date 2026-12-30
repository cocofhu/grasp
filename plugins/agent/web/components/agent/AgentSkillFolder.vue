<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import Icon from '@/components/ui/Icon.vue'
import { useToast } from '@/plugins/api/composables/useToast'
import { fileTree, isMdPath, langForPath, treeRows, useFilePanelSize } from '../../lib/agent/agentFileTree'
import { skillFolders, skillLinkPath, skillPathError, type SkillEntry } from '../../lib/agent/agentSkills'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'
import AgentSkillFileDialog from './AgentSkillFileDialog.vue'
import MarkdownSplitEditor from './MarkdownSplitEditor.vue'
import MarkdownViewToggle from './MarkdownViewToggle.vue'

const props = defineProps<{ entry: SkillEntry; draft: AgentStudioDraft; isMobile?: boolean; dropDir?: string }>()
const emit = defineEmits<{ back: []; remove: []; upload: [kind: 'files' | 'folder'] }>()
const { t } = useI18n()
const toast = useToast()
const { panelEl, compactFiles } = useFilePanelSize(() => !!props.isMobile)
const markdown = ref<InstanceType<typeof MarkdownSplitEditor>>()
const showFiles = ref(false)
const actions = [
  { kind: 'new', icon: 'doc', label: 'pages.agentStudio.explorer.newFile' },
  { kind: 'files', icon: 'arrow-up', label: 'pages.agentStudio.library.uploadFiles' },
  { kind: 'folder', icon: 'folder', label: 'pages.agentStudio.library.uploadFolder' },
] as const
const addMenu = ref(false)
const trigger = ref<HTMLButtonElement>()
const collapsed = ref(new Set<string>())
const selection = ref('SKILL.md')
const dialog = ref<{ source?: string; dir?: string }>()
const removing = ref(false)
const current = computed(() => props.entry.files.find(file => file.path === props.entry.root + selection.value) ?? props.entry.file)
const relative = computed(() => current.value.path.slice(props.entry.root.length))
const isEntry = computed(() => current.value === props.entry.file)
const isMarkdown = computed(() => isMdPath(current.value.path))
const tree = computed(() => fileTree(props.entry.files.filter(file => file !== props.entry.file).map(file => file.path.slice(props.entry.root.length))))
const rows = computed(() => [
  { name: 'SKILL.md', path: 'SKILL.md', dir: false, depth: 0 },
  ...treeRows(tree.value, path => !collapsed.value.has(path)),
])

defineExpose({ open, startEditing: () => markdown.value?.startEditing() })

function closeMenu(event?: FocusEvent) {
  if (event?.relatedTarget instanceof Node && (event.currentTarget as Element).contains(event.relatedTarget)) return
  addMenu.value = false
  if (!event) trigger.value?.focus()
}
function pick(kind: typeof actions[number]['kind']) {
  closeMenu()
  if (kind === 'new') dialog.value = {}
  else emit('upload', kind)
}

function open(path: string) {
  selection.value = path
  showFiles.value = false
  for (const dir of collapsed.value) {
    if (path.startsWith(dir + '/')) collapsed.value.delete(dir)
  }
}

function followLink(event: MouseEvent) {
  if (!(event.target instanceof Element)) return
  const href = event.target.closest('.md a[href]')?.getAttribute('href')?.trim()
  if (!href || /^(?:[a-z][a-z0-9+.-]*:|[/?#])/i.test(href)) return
  event.preventDefault()
  const path = skillLinkPath(relative.value, href)
  if (path && props.entry.files.some(f => f.path === props.entry.root + path)) open(path)
  else toast.error(t('pages.agentStudio.library.unknownFile', { path: href }))
}

function toggleDir(path: string) {
  if (!collapsed.value.delete(path)) collapsed.value.add(path)
}

function submit(path: string, content: string) {
  if (!dialog.value) return
  const { source } = dialog.value
  if (skillPathError(props.entry, path, source)) return
  const target = props.entry.root + path
  if (source) {
    if (isEntry.value || current.value.path !== source) return
    current.value.path = target
  } else {
    props.draft.files.push({ path: target, content })
  }
  dialog.value = undefined
  open(path)
  if (!source && isMdPath(path)) void nextTick(() => markdown.value?.startEditing())
}

function removeFile() {
  if (isEntry.value) return
  props.draft.files = props.draft.files.filter(file => file !== current.value)
  removing.value = false
  open('SKILL.md')
}
</script>

<template>
  <div
    ref="panelEl" data-testid="skill-folder" class="grid min-h-0 min-w-0 flex-1 grid-rows-[minmax(0,1fr)_auto] overflow-hidden rounded-xl border border-line bg-surface"
    :class="compactFiles ? 'grid-cols-1' : 'grid-cols-[clamp(208px,24%,260px)_minmax(0,1fr)]'"
  >
    <aside
      v-if="!compactFiles || showFiles" data-testid="skill-files" :aria-label="t('pages.agentStudio.library.files')"
      class="flex min-h-0 min-w-0 flex-col bg-base/50" :class="{ 'border-r border-line': !compactFiles }"
    >
      <div class="flex h-11 shrink-0 items-center gap-1 border-b border-line pl-3 pr-1.5">
        <span class="truncate text-[13px] font-medium text-txt">{{ t('pages.agentStudio.library.files') }}</span>
        <span class="mr-auto rounded-full bg-elevated px-1.5 text-xs tabular-nums text-txt3">{{ entry.files.length }}</span>
        <div class="relative shrink-0" @focusout="closeMenu" @keydown.esc.stop.prevent="closeMenu()">
          <button
            ref="trigger" type="button" data-testid="skill-file-add" :aria-expanded="addMenu"
            :aria-label="t('pages.agentStudio.library.addFiles')" :title="t('pages.agentStudio.library.addFiles')"
            class="grid place-items-center rounded-lg text-txt2 hover:bg-elevated hover:text-txt aria-expanded:bg-elevated focus-visible:outline-accent"
            :class="compactFiles ? 'size-10' : 'size-8'" @click="trigger?.focus(); addMenu = !addMenu"
          ><Icon name="plus" :size="17" /></button>
          <div v-if="addMenu" class="absolute right-0 top-full z-30 mt-1 w-40 rounded-xl border border-line bg-surface p-1 shadow-card">
            <button
              v-for="action in actions" :key="action.kind" type="button" :data-testid="'skill-pick-' + action.kind"
              class="flex w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-[13px] text-txt2 hover:bg-elevated hover:text-txt focus-visible:bg-elevated"
              :class="compactFiles ? 'min-h-11' : 'min-h-9'" @mousedown.prevent @click="pick(action.kind)"
            >
              <Icon :name="action.icon" :size="16" />{{ t(action.label) }}
            </button>
          </div>
        </div>
        <button v-if="compactFiles" type="button" :aria-label="t('common.buttons.close')" class="grid size-8 place-items-center rounded-lg text-txt2 hover:bg-elevated" @click="showFiles = false">
          <Icon name="close" :size="16" />
        </button>
      </div>
      <div class="scroll-area min-h-0 flex-1 overflow-auto p-2">
        <div
          v-for="row in rows" :key="row.path" :data-skill-dir="row.dir ? row.path : undefined" class="group flex items-center rounded-lg transition-colors"
          :class="row.dir && dropDir === row.path + '/' ? 'bg-accent-dim text-accent-2 ring-1 ring-inset ring-accent' : relative === row.path ? 'bg-accent-dim font-medium text-accent-2' : 'text-txt2 hover:bg-elevated hover:text-txt'"
        >
          <button
            type="button" :data-testid="'skill-path-' + row.path" :title="row.path"
            class="flex min-w-0 flex-1 items-center gap-2 rounded-lg pr-2 text-left text-[13px] focus-visible:outline-accent"
            :class="compactFiles ? 'min-h-11' : 'min-h-9'"
            :style="{ paddingLeft: (8 + Math.min(row.depth, 6) * 16) + 'px' }"
            :aria-expanded="row.dir ? !collapsed.has(row.path) : undefined" :aria-current="relative === row.path ? 'true' : undefined"
            @click="row.dir ? toggleDir(row.path) : open(row.path)"
          >
            <template v-if="row.dir">
              <Icon name="chevron-right" :size="12" class="shrink-0 text-txt3 transition-transform" :class="{ 'rotate-90': !collapsed.has(row.path) }" />
              <Icon name="folder" :size="16" class="-ml-1 shrink-0 text-txt2" />
            </template>
            <Icon
              v-else :name="row.path === 'SKILL.md' ? 'skills' : row.path.startsWith('scripts/') ? 'terminal' : 'doc'"
              :size="16" class="shrink-0" :class="{ 'ml-4': row.depth > 0 }"
            />
            <span class="truncate">{{ row.name }}</span>
            <span v-if="row.path === 'SKILL.md'" class="ml-auto shrink-0 text-[11px] font-normal opacity-80">{{ t('pages.agentStudio.library.entry') }}</span>
          </button>
          <button
            v-if="row.dir" type="button" :aria-label="t('pages.agentStudio.library.addIn', { dir: row.path })"
            :title="t('pages.agentStudio.explorer.newFileInFolder')" :data-testid="'skill-add-in-' + row.path"
            class="mr-1 grid size-8 shrink-0 place-items-center rounded-md text-txt3 hover:bg-surface hover:text-accent-2 focus-visible:outline-accent"
            @click="dialog = { dir: row.path + '/' }"
          ><Icon name="plus" :size="15" /></button>
        </div>
        <div v-if="rows.length === 1" class="mt-4">
          <p class="mb-1 px-2 text-xs font-medium text-txt3">{{ t('pages.agentStudio.library.quickAdd') }}</p>
          <button
            v-for="item in skillFolders" :key="item.dir" type="button" :data-testid="'skill-quick-' + item.label"
            class="flex w-full items-center gap-2 rounded-lg px-2 text-left text-[13px] text-txt2 hover:bg-elevated hover:text-accent-2"
            :class="compactFiles ? 'min-h-11' : 'min-h-9'" @click="dialog = { dir: item.dir }"
          >
            <Icon :name="item.icon" :size="15" />{{ t('pages.agentStudio.library.' + item.label) }}
            <code class="ml-auto truncate text-[11px] text-txt3">{{ item.dir }}</code>
            <Icon name="plus" :size="13" />
          </button>
        </div>
      </div>
    </aside>
    <div v-show="!compactFiles || !showFiles" class="flex min-h-0 min-w-0 flex-1 flex-col" @click="followLink">
      <div class="flex h-11 shrink-0 items-center gap-1 border-b border-line px-2">
        <button
          v-if="compactFiles" type="button" data-testid="skill-show-files" class="flex h-9 min-w-0 flex-1 items-center gap-2 rounded-lg px-1 text-[13px] text-txt hover:bg-elevated"
          :aria-label="t('pages.agentStudio.library.files') + ' ' + relative" @click="showFiles = true"
        >
          <Icon name="folder" :size="16" class="shrink-0 text-accent-2" /><code class="truncate">{{ relative }}</code><Icon name="chevron-down" :size="14" class="shrink-0 text-txt3" />
        </button>
        <code v-else class="min-w-0 flex-1 truncate pl-2 text-xs text-txt" :title="current.path"><span class="text-txt3">{{ entry.root }}</span>{{ relative }}</code>
        <MarkdownViewToggle
          v-if="!compactFiles && isMarkdown && markdown"
          :model-value="markdown.viewMode" @update:model-value="markdown.setViewMode"
        />
        <template v-if="!isEntry">
          <button
            type="button" data-testid="skill-file-rename" :aria-label="t('pages.agentStudio.library.moveFile')" :title="t('pages.agentStudio.library.moveFile')"
            class="grid size-8 shrink-0 place-items-center rounded-md text-txt3 hover:bg-elevated hover:text-txt"
            @click="dialog = { source: current.path }"
          ><Icon name="edit" :size="15" /></button>
          <button
            type="button" data-testid="skill-file-delete" :aria-label="t('pages.agentStudio.library.deleteFile')" :title="t('pages.agentStudio.library.deleteFile')"
            class="grid size-8 shrink-0 place-items-center rounded-md text-txt3 hover:bg-err/10 hover:text-err"
            @click="removing = true"
          ><Icon name="trash" :size="15" /></button>
        </template>
      </div>
      <div :key="current.path" class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        <MarkdownSplitEditor
          v-if="isMarkdown" ref="markdown" v-model="current.content" :file-path="current.path"
          :external-toolbar="!compactFiles" :variant="compactFiles ? 'stack' : 'split'"
        />
        <CodeEditor v-else v-model="current.content" :language="langForPath(current.path)" />
      </div>
    </div>
    <div
      class="flex min-w-0 items-center gap-1 border-t border-line bg-base/50 pr-2"
      :class="compactFiles ? (isMobile ? 'h-12 pl-12' : 'h-12 pl-1.5') : 'h-10 border-r border-line pl-1.5'"
    >
      <button
        type="button" data-testid="skills-back" :aria-label="t('pages.agentStudio.library.back')"
        class="inline-flex shrink-0 items-center gap-1 rounded-lg px-2 text-[13px] font-medium text-txt2 hover:bg-elevated hover:text-txt"
        :class="compactFiles ? 'h-11' : 'h-8'" @click="emit('back')"
      ><Icon name="chevron-left" :size="15" />{{ t(isMobile ? 'pages.agentStudio.tabs.skills' : 'pages.agentStudio.library.back') }}</button>
      <code v-if="compactFiles" class="ml-auto truncate text-xs text-txt3" :title="current.path">{{ isMobile ? entry.name : current.path }}</code>
      <button
        type="button" data-testid="skill-delete" :aria-label="t('pages.agentStudio.library.delete')" :title="t('pages.agentStudio.library.delete')"
        class="grid shrink-0 place-items-center rounded-lg text-txt3 hover:bg-err/10 hover:text-err"
        :class="compactFiles ? 'size-10' : 'ml-auto size-8'" @click="emit('remove')"
      ><Icon name="trash" :size="15" /></button>
    </div>
    <div v-if="!compactFiles" class="flex min-w-0 items-center gap-3 border-t border-line px-3 text-[11px] text-txt3">
      <span class="capitalize">{{ langForPath(current.path) }}</span>
      <span>{{ t('common.format.lines', { n: current.content.split('\n').length }) }}</span>
      <span>{{ t('common.format.chars', { n: current.content.length }) }}</span>
    </div>
    <AgentSkillFileDialog
      v-if="dialog" :entry="entry" :dir="dialog.dir" :source="dialog.source"
      @close="dialog = undefined" @submit="submit"
    />
    <AppModal
      :open="removing" :title="t('pages.agentStudio.library.deleteFile')" :width="420"
      close-on-esc trap-focus :close-label="t('common.buttons.close')" @close="removing = false"
    >
      <p class="break-words text-[13px] leading-6 text-txt2">{{ t('pages.agentStudio.library.confirmFile', { path: relative }) }}</p>
      <template #footer>
        <AppButton variant="ghost" @click="removing = false">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton variant="danger" data-testid="skill-file-remove" @click="removeFile">{{ t('common.buttons.confirmDelete') }}</AppButton>
      </template>
    </AppModal>
  </div>
</template>
