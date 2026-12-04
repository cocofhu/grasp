<script setup lang="ts">
import { toRef } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ReactAnnotation } from '@/lib/shared/types'
import { useReviewTextSelection } from '@/lib/inbox/useReviewTextSelection'
import { useToast } from '@/lib/composables/useToast'

const props = defineProps<{
  enabled: boolean
  root: HTMLElement | null | undefined
}>()

const emit = defineEmits<{
  add: [ann: ReactAnnotation]
}>()

const toast = useToast()
const { t } = useI18n()

const { visible, style, clearSelection, takeSelection, preserveOnMouseDown } = useReviewTextSelection({
  enabled: toRef(props, 'enabled'),
  root: toRef(props, 'root'),
  onCrossField: () => toast.warn(t('pages.structuredProduct.selectOneField')),
})

function onAdd() {
  const sel = takeSelection()
  if (!sel?.quote) {
    toast.warn(t('pages.structuredProduct.noSelection'))
    return
  }
  emit('add', {
    quote: sel.quote,
    jsonPath: sel.jsonPath,
    label: sel.label || sel.jsonPath,
  })
  clearSelection()
}
</script>

<template>
  <Teleport to="body">
    <div
      v-show="enabled && visible"
      data-selection-add-to-chat
      data-testid="selection-add-to-chat"
      class="rounded-lg fixed z-50 inline-flex items-center border border-accent-2/55 bg-elevated shadow-lg"
      :style="style"
      role="toolbar"
      :aria-label="t('pages.structuredProduct.selectionToolbar')"
    >
      <button
        type="button"
        class="whitespace-nowrap px-2.5 py-1.5 text-control font-medium text-accent-2 hover:bg-accent/18"
        data-testid="selection-add-to-chat-btn"
        @mousedown="preserveOnMouseDown"
        @click="onAdd"
      >
        {{ t('pages.structuredProduct.addToChat') }}
        <span v-if="t('pages.structuredProduct.addToChatHint')" class="text-caption font-normal text-txt3">{{ t('pages.structuredProduct.addToChatHint') }}</span>
      </button>
    </div>
  </Teleport>
</template>
