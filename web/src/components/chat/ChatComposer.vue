<script setup lang="ts">
import AttachmentDropZone from '@/components/chat/AttachmentDropZone.vue'
import { computed, inject, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { textareaCaretRect } from '@/lib/shared/textareaCaret'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import AnnotationChip from '@/components/run/AnnotationChip.vue'
import { emptyComposerAction } from '@/lib/chat/emptyComposerAction'
import ComposerPrimaryAction from '@/components/run/ComposerPrimaryAction.vue'
import ComposerShell from '@/components/run/ComposerShell.vue'
import ComposerReferenceChips from '@/components/solo/ComposerReferenceChips.vue'
import ReferencePicker from '@/components/solo/ReferencePicker.vue'
import ReferencePlusMenu from '@/components/solo/ReferencePlusMenu.vue'
import type { ChatComposerDraft } from '@/lib/chat/useChatComposerDraft'
import { isComposingKey } from '@/lib/chat/composerKeys'
import type { MessageReference } from '@/lib/api/apiTypes'
import { blockedReferenceDrop } from '@/lib/solo/referenceDrag'
import type { ReferenceScope, ReferenceTab, ScopedReferenceSearch } from '@/lib/solo/useReferenceSearch'
import type { ReactAnnotation } from '@/lib/shared/types'
import ChatAttachments from './ChatAttachments.vue'
import ChatComposerTextarea from './ChatComposerTextarea.vue'
import SlashCommandMenu from './SlashCommandMenu.vue'

const props = withDefaults(defineProps<{
  draft: ChatComposerDraft
  picks: ReactAnnotation[]
  placeholder: string
  scope: ReferenceScope
  caretPicker?: boolean
  commandSkills?: readonly string[]
  allowContextCommands?: boolean
  scopedSearch?: ScopedReferenceSearch
  allowWorkspace?: boolean
  disabled?: boolean
  testPrefix: string
  pickTestId: string
}>(), { allowWorkspace: true, allowContextCommands: true })
const emit = defineEmits<{ send: []; 'remove-pick': [index: number]; preview: [src: string, label: string] }>()
const { t } = useI18n()
const { attach, mention, input, composing, textareaComponent } = props.draft
const idleAction = inject(emptyComposerAction, undefined)?.action
const primary = computed(() => {
  if (!idleAction?.value || props.disabled || composing.value || input.value.trim()) return
  if (attach.attachments.value.length || mention.refs.value.length || props.picks.length) return
  return idleAction.value
})
const { fileInput } = attach
const { picker, trigger, pickerTab } = mention
const plusOpen = ref(false)
const plus = ref<HTMLElement>()
const commandMenu = ref<InstanceType<typeof SlashCommandMenu>>()

function onKeydown(event: KeyboardEvent) {
  if (mention.onKeydown(event)) return
  if (isComposingKey(event, composing.value)) return
  if (commandMenu.value?.handleKeydown(event)) return
  if (event.key !== 'Enter' || event.shiftKey) return
  event.preventDefault()
  if (!props.disabled) emit('send')
}

function onDropReference(ref: MessageReference) {
  return blockedReferenceDrop(ref, props.scope, props.allowWorkspace) ?? mention.insert(ref)
}

function onPaste(event: ClipboardEvent) {
  attach.onPaste(event)
  mention.onPaste(event, props.allowWorkspace, (ref) => !blockedReferenceDrop(ref, props.scope, props.allowWorkspace))
}

function pickFiles() {
  plusOpen.value = false
  fileInput.value?.click()
}

// A centered composer may have more space below its caret. Keep the picker
// attached to that line as the on-screen keyboard or textarea changes size.
const dropZone = ref<InstanceType<typeof AttachmentDropZone>>()
const direction = ref<'up' | 'down'>(props.caretPicker ? 'down' : 'up')
const pickerStyle = ref<Record<string, string>>()
watch(() => props.caretPicker && !props.disabled ? trigger.value?.start : undefined, (start, _, clean) => {
  const el = props.draft.textarea.value
  const root = dropZone.value?.$el as HTMLElement | undefined
  if (start == null || !el || !root) return
  const viewport = window.visualViewport
  const place = () => {
    const box = root.getBoundingClientRect()
    const field = el.getBoundingClientRect()
    const caret = textareaCaretRect(el, start)
    const top = Math.max(field.top, Math.min(field.bottom, field.top + caret.top))
    const bottom = Math.min(field.bottom, top + caret.height)
    const width = Math.min(530, box.width)
    const left = Math.max(0, Math.min(field.left + caret.left - 10 - box.left, box.width - width))
    const viewTop = viewport?.offsetTop ?? 0
    const below = viewTop + (viewport?.height ?? window.innerHeight) - bottom
    const up = below < 330 && top - viewTop > below
    direction.value = up ? 'up' : 'down'
    pickerStyle.value = {
      left: `${left}px`, right: 'auto', width: `${width}px`,
      top: up ? 'auto' : `${bottom - box.top + 4}px`,
      bottom: up ? `${box.bottom - top + 4}px` : 'auto',
    }
  }
  place()
  const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(place) : undefined
  observer?.observe(root)
  el.addEventListener('scroll', place)
  viewport?.addEventListener('resize', place)
  viewport?.addEventListener('scroll', place)
  window.addEventListener('resize', place)
  clean(() => {
    observer?.disconnect()
    el.removeEventListener('scroll', place)
    viewport?.removeEventListener('resize', place)
    viewport?.removeEventListener('scroll', place)
    window.removeEventListener('resize', place)
  })
}, { flush: 'post' })

function openPicker(tab: ReferenceTab) {
  plusOpen.value = false
  mention.open(tab)
}

// The phone picker is teleported to the page. Touching a tab may blur the
// textarea before the tab receives its click.
let pickingReference = false
function onPointerDown(event: Event) {
  const target = event.target as Element | null
  if (!plus.value?.contains(target)) plusOpen.value = false
  pickingReference = !!target?.closest?.('.ref-picker')
  if (trigger.value && !pickingReference && target !== props.draft.textarea.value) trigger.value = null
}

function onInputBlur() {
  if (!pickingReference) trigger.value = null
}


onMounted(() => document.addEventListener('pointerdown', onPointerDown, true))
onBeforeUnmount(() => document.removeEventListener('pointerdown', onPointerDown, true))
</script>

<template>
  <AttachmentDropZone ref="dropZone" :disabled="disabled" :accept-reference="onDropReference" @files="attach.addFiles">
    <Transition name="ref-pop">
      <ReferencePicker
        v-if="trigger && !disabled"
        ref="picker"
        :placement="direction"
        :style="pickerStyle"
        :scope="scope"
        :scoped-search="scopedSearch"
        :allow-workspace="allowWorkspace"
        :query="trigger.query"
        :taken="mention.targets.value"
        :full="mention.full.value"
        :initial-tab="pickerTab"
        @pick="mention.pick"
      />
    </Transition>
    <p v-if="attach.notice.value" class="mb-2 text-[12px]" :class="attach.notice.value.kind === 'error' ? 'text-err' : 'text-ok'" role="status">
      {{ attach.notice.value.text }}
    </p>
    <ChatAttachments :images="attach.attachments.value" @preview="(...args) => emit('preview', ...args)" @remove="attach.removeAttachment" />
    <div v-if="picks.length" class="mb-2 flex flex-wrap gap-1.5">
      <AnnotationChip v-for="(pick, index) in picks" :key="index" :ann="pick" removable :test-id="pickTestId" @remove="emit('remove-pick', index)" />
    </div>
    <div class="relative">
      <SlashCommandMenu
        v-if="commandSkills"
        ref="commandMenu"
        v-model="input"
        :textarea="draft.textarea.value"
        :skills="commandSkills"
        :disabled="disabled || !!trigger"
        :composing="composing"
        :allow-context="allowContextCommands"
        :test-prefix="testPrefix"
      />
      <ComposerShell wrap-toolbar :show-footer="false">
        <template #input>
          <input ref="fileInput" type="file" multiple class="hidden" @change="attach.onPickFiles" />
          <ComposerReferenceChips :composer="mention" :test-id="`${testPrefix}-composer-references`">
            <ChatComposerTextarea
              ref="textareaComponent"
              v-model="input"
              :disabled="disabled"
              :placeholder="placeholder"
              :aria-label="placeholder"
              :data-testid="`${testPrefix}-input`"
              @keydown="onKeydown"
              @input="mention.updateTrigger"
              @click="mention.updateTrigger"
              @keyup="(e: KeyboardEvent) => (e.key === 'ArrowLeft' || e.key === 'ArrowRight' || e.key === 'Home' || e.key === 'End') && mention.updateTrigger()"
              @blur="onInputBlur"
              @compositionstart="composing = true"
              @compositionend="composing = false; mention.updateTrigger()"
              @paste="onPaste"
            />
          </ComposerReferenceChips>
        </template>
        <template #toolbar-start>
          <div class="composer-tools flex min-w-0 flex-1 items-center gap-2">
            <div ref="plus" class="relative shrink-0">
              <button
                type="button"
                class="chat-action-button"
                :disabled="disabled"
                :aria-label="t('pages.solo.chat.attach')"
                :title="t('pages.solo.chat.attach')"
                aria-haspopup="menu"
                :aria-expanded="plusOpen"
                :data-testid="`${testPrefix}-plus`"
                @click="plusOpen = !plusOpen"
              >
                <Icon name="plus" :size="18" />
              </button>
              <ReferencePlusMenu :placement="caretPicker ? 'down' : 'up'" :open="plusOpen" :allow-workspace="allowWorkspace" :test-prefix="`${testPrefix}-plus`" @upload="pickFiles" @reference="openPicker" @pick="plusOpen = false" />
            </div>
            <slot name="model" />
          </div>
          <slot name="context" />
        </template>
        <template #toolbar-end>
          <ComposerPrimaryAction
            v-if="primary"
            kind="confirm"
            :disabled="primary.disabled"
            :title="primary.title"
            :label="primary.label"
            :testid="primary.testid"
            @click="primary.invoke"
          />
          <slot v-else name="actions" />
        </template>
      </ComposerShell>
    </div>
  </AttachmentDropZone>
</template>
