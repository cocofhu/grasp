<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { getFeatures } from '@/plugins/api/features'
import Icon from '@/components/ui/Icon.vue'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import type { ReferenceDropOutcome } from '@/plugins/api/reference'

const props = defineProps<{
  disabled?: boolean
  /** Files are refused (dropEffect none) while dragged references still land. */
  noFiles?: boolean
  /** Set to accept dragged references (sessions, artifacts) as well as files. */
  acceptReference?: (ref: MessageReference) => ReferenceDropOutcome
}>()
const emit = defineEmits<{ files: [files: File[]] }>()
const { t } = useI18n()
const referenceFeature = getFeatures().reference
const depth = ref(0)
const dragging = ref<'files' | 'reference'>('files')
const notice = ref('')
const reset = () => { depth.value = 0 }
const blocked = (kind: 'files' | 'reference') => props.disabled || (kind === 'files' && props.noFiles)

function dragKind(e: DragEvent): 'files' | 'reference' | null {
  if (props.acceptReference && referenceFeature?.hasReferenceDrag(e)) return 'reference'
  return Array.from(e.dataTransfer?.types || []).includes('Files') ? 'files' : null
}
function enter(e: DragEvent) {
  const kind = dragKind(e)
  if (!kind) return
  e.preventDefault()
  dragging.value = kind
  if (!blocked(kind)) depth.value++
}
function over(e: DragEvent) {
  const kind = dragKind(e)
  if (!kind) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = blocked(kind) ? 'none' : 'copy'
  dragging.value = kind
  if (!blocked(kind)) depth.value = Math.max(1, depth.value)
}
function leave() { depth.value = Math.max(0, depth.value - 1) }
function drop(e: DragEvent) {
  const kind = dragKind(e)
  if (!kind) return
  const reference = kind === 'reference' && !blocked(kind) ? referenceFeature?.readReferenceDrag(e) : null
  // A drag from another product may contain a source this editor cannot
  // resolve. Let the textarea insert only the browser's plain-text flavor.
  if (kind === 'reference' && !blocked(kind) && e.target instanceof HTMLTextAreaElement &&
      !reference && e.dataTransfer?.getData('text/plain')) {
    reset()
    return
  }
  e.preventDefault()
  e.stopPropagation()
  reset()
  if (blocked(kind)) return
  notice.value = ''
  if (kind === 'reference') return dropReference(reference)
  const items = Array.from(e.dataTransfer?.items || [])
  const directories = items.filter(item => item.kind === 'file' && item.webkitGetAsEntry?.()?.isDirectory)
  const fileItems = items.filter(item => item.kind === 'file')
  const files = fileItems.length
    ? fileItems.filter(item => !item.webkitGetAsEntry?.()?.isDirectory).map(item => item.getAsFile()).filter((file): file is File => !!file)
    : Array.from(e.dataTransfer?.files || [])
  if (directories.length) notice.value = t('common.attachments.noDirectories')
  if (files.length) emit('files', files)
}
function dropReference(reference?: MessageReference | null) {
  const outcome = reference ? props.acceptReference!(reference) : 'unsupported'
  if (outcome !== 'ok') notice.value = t(`common.referenceDrop.${outcome}`, { n: 5 })
}
function keydown(e: KeyboardEvent) { if (e.key === 'Escape') reset() }
watch(() => props.disabled, reset)
onMounted(() => {
  window.addEventListener('dragend', reset)
  window.addEventListener('drop', reset, true)
  window.addEventListener('blur', reset)
  window.addEventListener('keydown', keydown)
})
onBeforeUnmount(() => {
  window.removeEventListener('dragend', reset)
  window.removeEventListener('drop', reset, true)
  window.removeEventListener('blur', reset)
  window.removeEventListener('keydown', keydown)
})
</script>

<template>
  <div class="relative min-w-0" data-attachment-drop-zone @dragenter="enter" @dragover="over" @dragleave="leave" @drop="drop">
    <slot />
    <p v-if="notice" class="mt-1 text-xs text-err" role="alert" data-testid="attachment-drop-notice">{{ notice }}</p>
    <div
      v-if="depth > 0 && !disabled"
      class="pointer-events-none absolute inset-0 z-20 flex items-center justify-center gap-2 rounded-xl border-2 border-dashed border-accent bg-surface/95 px-3 py-4 text-sm font-medium text-accent"
      role="status"
      data-testid="attachment-drop-hint"
      :data-kind="dragging"
    >
      <template v-if="dragging === 'reference'"><Icon name="chat-artifacts" :size="20" />{{ t('common.referenceDrop.hint') }}</template>
      <template v-else><Icon name="paperclip" :size="20" />{{ t('common.attachments.dropHere') }}</template>
    </div>
  </div>
</template>
