<script setup lang="ts">
import SlidingTabs from '@/components/ui/SlidingTabs.vue'
import { ref, computed, watch, nextTick, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import Icon from '@/components/ui/Icon.vue'
import MarkdownViewToggle, { type MarkdownViewMode } from './MarkdownViewToggle.vue'
import { renderMarkdown } from '@/plugins/api/shared/markdown'
import {
  hasFrontmatter,
  parseFrontmatter,
  updateFrontmatterField,
  isSkillMarkdown,
  type FrontmatterFields,
} from '@/plugins/api/shared/frontmatter'
import type * as monaco from 'monaco-editor/esm/vs/editor/editor.api'

const props = withDefaults(
  defineProps<{
    modelValue: string
    filePath: string
    /** split = desktop side-by-side editor, stack = mobile edit/preview toggle */
    variant?: 'split' | 'stack'
    /** Host renders the edit/split/preview toggle in its own toolbar (no in-pane header). */
    externalToolbar?: boolean
  }>(),
  { variant: 'split' },
)
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>()

const { t } = useI18n()

const isStack = computed(() => props.variant === 'stack')
const stackMode = ref<'edit' | 'preview'>('edit')

const SPLIT_KEY = 'agent-md-split-ratio'
const VIEW_MODE_KEY = 'agent-md-view-mode'
const VIEW_MODES: MarkdownViewMode[] = ['edit', 'split', 'preview']

const splitRatio = ref(0.5)
const fmCollapsed = ref(true)
const previewManual = ref(false)
const descriptionInput = ref<HTMLTextAreaElement>()
const previewScroll = ref<HTMLElement | null>(null)
const splitBody = ref<HTMLElement | null>(null)
const dragging = ref(false)
const editorRef = ref<InstanceType<typeof CodeEditor> | null>(null)

const isSkill = computed(() => isSkillMarkdown(props.filePath))
const parsed = computed(() => parseFrontmatter(props.modelValue))
const hasMetadata = computed(() => isSkill.value && !!parsed.value.fm)
// A file without a header stays in source mode as the user types the YAML fences.
const sourceMode = ref(isSkill.value && !hasMetadata.value)
const structured = computed(() => hasMetadata.value && !sourceMode.value)
const editorText = computed(() => structured.value ? parsed.value.body : props.modelValue)
const previewHtml = computed(() => renderMarkdown(parsed.value.body))
const stackFmRaw = computed(() => !isSkill.value && props.modelValue.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n/)?.[1])

function field(key: keyof FrontmatterFields) {
  return computed({
    get: () => parsed.value.fm?.[key] || '',
    set: (value: string) => emit('update:modelValue', updateFrontmatterField(props.modelValue, key, value)),
  })
}
const skillName = field('name')
const description = field('description')

function onEditorInput(value: string) {
  // Preserve the complete YAML prefix, including unknown fields, comments and line endings.
  const prefix = props.modelValue.slice(0, props.modelValue.length - editorText.value.length)
  emit('update:modelValue', prefix + value)
}

function loadSplitRatio() {
  try {
    const v = parseFloat(localStorage.getItem(SPLIT_KEY) || '0.5')
    if (!Number.isNaN(v)) splitRatio.value = Math.min(0.72, Math.max(0.28, v))
  } catch {
    /* ignore */
  }
}

function saveSplitRatio() {
  try {
    localStorage.setItem(SPLIT_KEY, String(splitRatio.value))
  } catch {
    /* ignore */
  }
}

/** Sync read so first paint matches stored preference (avoid layout flash). */
function loadViewMode(): MarkdownViewMode {
  try {
    const v = localStorage.getItem(VIEW_MODE_KEY) as MarkdownViewMode | null
    return v && VIEW_MODES.includes(v) ? v : 'edit'
  } catch {
    return 'edit'
  }
}

/** Desktop split variant only; single-column editing by default. */
const viewMode = ref<MarkdownViewMode>(loadViewMode())
const editing = computed(() => isStack.value ? stackMode.value === 'edit' : viewMode.value !== 'preview')

function relayoutEditor() {
  nextTick(() => {
    try {
      editorRef.value?.getEditor()?.layout()
    } catch {
      /* ignore */
    }
  })
}

function setViewMode(next: MarkdownViewMode) {
  viewMode.value = next
  try {
    localStorage.setItem(VIEW_MODE_KEY, next)
  } catch {
    /* ignore quota / private mode */
  }
  // Do not rewrite SPLIT_KEY on mode change; split reuses in-memory/local splitRatio.
  relayoutEditor()
}

function onEditorScroll(payload: { scrollTop: number; scrollHeight: number; clientHeight: number }) {
  if (previewManual.value || !previewScroll.value) return
  const { scrollTop, scrollHeight, clientHeight } = payload
  const pb = previewScroll.value
  const ratio = scrollTop / (scrollHeight - clientHeight || 1)
  pb.scrollTop = ratio * (pb.scrollHeight - pb.clientHeight)
}

function onPreviewWheel() {
  previewManual.value = true
}

let previewScrollTimer: ReturnType<typeof setTimeout> | null = null
function onPreviewScroll() {
  if (previewScrollTimer) clearTimeout(previewScrollTimer)
  previewScrollTimer = setTimeout(() => {
    previewManual.value = false
  }, 2000)
}

function onEditorReady(editor: monaco.editor.IStandaloneCodeEditor) {
  editor.onDidScrollChange(() => {
    previewManual.value = false
  })
}

function onSashMouseDown(e: MouseEvent) {
  if (viewMode.value !== 'split') return
  dragging.value = true
  e.preventDefault()
}

function onMouseMove(e: MouseEvent) {
  if (!dragging.value || !splitBody.value || viewMode.value !== 'split') return
  const rect = splitBody.value.getBoundingClientRect()
  // Clamp only — never auto-collapse at ratio extremes.
  splitRatio.value = Math.min(0.72, Math.max(0.28, (e.clientX - rect.left) / rect.width))
}

function onMouseUp() {
  if (dragging.value) {
    dragging.value = false
    saveSplitRatio()
  }
}

watch(() => props.filePath, () => {
  fmCollapsed.value = true
  sourceMode.value = isSkill.value && !hasMetadata.value
  stackMode.value = 'edit'
})
watch(isStack, (stack) => {
  if (stack) stackMode.value = 'edit'
})

onMounted(() => {
  loadSplitRatio()
  document.addEventListener('mousemove', onMouseMove)
  document.addEventListener('mouseup', onMouseUp)
})

// Editing a new file should not overwrite the preferred Markdown view.
function startEditing() {
  if (viewMode.value === 'preview') viewMode.value = 'edit'
  stackMode.value = 'edit'
  if (hasMetadata.value) {
    sourceMode.value = false
    fmCollapsed.value = false
    void nextTick(() => {
      descriptionInput.value?.focus({ preventScroll: true })
      descriptionInput.value?.select()
    })
  }
  relayoutEditor()
}
defineExpose({ viewMode, setViewMode, startEditing })

onBeforeUnmount(() => {
  document.removeEventListener('mousemove', onMouseMove)
  document.removeEventListener('mouseup', onMouseUp)
  if (previewScrollTimer) clearTimeout(previewScrollTimer)
})
</script>

<template>
  <div class="flex h-full min-h-0 flex-col bg-surface">
    <!-- stack: edit / preview toggle -->
    <SlidingTabs v-if="isStack" :value="stackMode" indicator-class="bg-accent-dim shadow-[inset_0_-2px_0_var(--color-accent,#7B61FF)]" class="rounded-md overflow-hidden mx-2.5 mb-2.5 mt-2 flex shrink-0 border border-line bg-base" role="tablist">
      <button
        type="button"
        class="min-h-11 flex-1 text-[12px] transition"
        :class="stackMode === 'edit' ? 'text-txt' : 'text-txt3 hover:text-txt2'"
        role="tab"
        :aria-selected="stackMode === 'edit'"
        @click="stackMode = 'edit'"
      >
        {{ t('pages.markdownEditor.edit') }}
      </button>
      <button
        type="button"
        class="min-h-11 flex-1 text-[12px] transition"
        :class="stackMode === 'preview' ? 'text-txt' : 'text-txt3 hover:text-txt2'"
        role="tab"
        :aria-selected="stackMode === 'preview'"
        @click="stackMode = 'preview'"
      >
        {{ t('pages.markdownEditor.preview') }}
      </button>
    </SlidingTabs>

    <p v-if="editing && isSkill && !hasMetadata && hasFrontmatter(modelValue)" role="status" class="px-3 py-2 text-xs text-txt2">
      {{ t('pages.agentStudio.library.invalidMetadata') }}
    </p>
    <p v-if="editing && hasMetadata && !description.trim()" role="status" class="px-3 py-2 text-xs text-txt2">
      {{ t('pages.agentStudio.library.descriptionNeeded') }}
    </p>
    <div v-if="editing && hasMetadata" class="skill-info shrink-0 border-b border-line bg-base/50">
      <div class="flex min-w-0 items-center gap-2 px-3">
        <button
          v-if="structured" type="button" data-testid="skill-metadata" :aria-expanded="!fmCollapsed"
          class="flex min-h-9 min-w-0 flex-1 items-center gap-2 text-xs text-txt2 hover:text-accent-2"
          @click="fmCollapsed = !fmCollapsed"
        >
          <Icon name="chevron-down" :size="13" class="shrink-0 transition-transform" :class="{ '-rotate-90': fmCollapsed }" :interactive="false" />
          <span class="shrink-0 font-medium">{{ t('pages.agentStudio.library.metadata') }}</span>
          <span v-if="fmCollapsed" class="truncate text-txt3">{{ description || t('pages.agentStudio.library.noDescription') }}</span>
        </button>
        <code v-else class="min-w-0 flex-1 truncate text-xs text-txt2">SKILL.md</code>
        <button
          type="button" data-testid="skill-source"
          class="min-h-9 shrink-0 rounded-md px-1.5 text-xs font-medium text-accent-2 hover:underline"
          @click="sourceMode = !sourceMode"
        >{{ t(sourceMode ? 'pages.agentStudio.library.form' : 'pages.agentStudio.library.source') }}</button>
      </div>
      <div v-if="structured && !fmCollapsed" class="skill-fields grid items-start gap-3 px-3 pb-3 pt-1">
        <label class="min-w-0 text-xs font-medium text-txt2">
          {{ t('pages.agentStudio.library.name') }}
          <input v-model="skillName" class="skill-field" autocomplete="off" />
        </label>
        <label class="min-w-0 text-xs font-medium text-txt2">
          {{ t('pages.agentStudio.library.description') }}
          <textarea
            ref="descriptionInput" v-model="description" data-testid="skill-description"
            :rows="isStack ? 2 : 1" class="skill-field resize-y" :placeholder="t('pages.agentStudio.library.exampleDescription')"
          />
        </label>
      </div>
    </div>

    <!-- stack body: single-column editor or preview -->
    <div v-if="isStack" class="flex min-h-0 flex-1 flex-col">
      <div v-show="stackMode === 'edit'" class="flex min-h-0 flex-1 flex-col">
        <CodeEditor
          ref="editorRef"
          :model-value="editorText"
          language="markdown"
          :minimap="false"
          @update:model-value="onEditorInput"
        />
      </div>
      <div
        v-show="stackMode === 'preview'"
        class="scroll-area min-h-0 flex-1 overflow-auto bg-base px-4 py-3.5"
      >
        <pre
          v-if="stackFmRaw"
          class="rounded-md mb-3 whitespace-pre-wrap border border-line bg-elevated px-2.5 py-2 font-mono text-[11px] leading-relaxed text-txt3"
        >FRONTMATTER
{{ stackFmRaw }}</pre>
        <div class="md" v-html="previewHtml" />
      </div>
    </div>

    <!-- split body (desktop): edit / split / preview -->
    <template v-else>
      <div v-if="!externalToolbar" class="flex shrink-0 justify-end border-b border-line px-2 py-1">
        <MarkdownViewToggle :model-value="viewMode" @update:model-value="setViewMode" />
      </div>
      <div ref="splitBody" class="flex min-h-0 flex-1">
        <div
          v-show="viewMode !== 'preview'"
          class="flex h-full min-h-0 min-w-0 flex-col"
          :style="viewMode === 'split' ? { flex: `0 0 ${splitRatio * 100}%` } : { flex: '1 1 auto' }"
        >
          <CodeEditor
            ref="editorRef"
            :model-value="editorText"
            language="markdown"
            :minimap="false"
            @update:model-value="onEditorInput"
            @scroll="onEditorScroll"
            @ready="onEditorReady"
          />
        </div>
        <div
          v-if="viewMode === 'split'"
          class="w-1 shrink-0 cursor-col-resize bg-line transition-colors hover:bg-accent"
          :class="dragging ? 'bg-accent' : ''"
          :title="t('pages.markdownEditor.resizeSash')"
          data-testid="md-preview-sash"
          @mousedown="onSashMouseDown"
        />
        <div
          v-if="viewMode !== 'edit'"
          ref="previewScroll"
          class="scroll-area min-w-0 flex-1 overflow-auto bg-surface"
          data-testid="md-preview-panel"
          @wheel="onPreviewWheel"
          @scroll="onPreviewScroll"
        >
          <div class="md p-4 text-left [&>:first-child]:mt-0" v-html="previewHtml" />
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.skill-info {
  container-type: inline-size;
}
.skill-field {
  @apply mt-1.5 block min-h-9 w-full rounded-md border border-line bg-surface px-2.5 py-1.5 text-[13px] font-normal leading-5 text-txt outline-none focus:border-accent focus:ring-2 focus:ring-accent/10 disabled:opacity-60;
}
@container (min-width: 600px) {
  .skill-fields {
    grid-template-columns: minmax(160px, 24%) minmax(0, 1fr);
  }
}
</style>
