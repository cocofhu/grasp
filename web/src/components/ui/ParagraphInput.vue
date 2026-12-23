<script setup lang="ts">
import AttachmentDropZone from '@/components/ui/AttachmentDropZone.vue'
import ChatFileAttachment from '@/components/ui/ChatFileAttachment.vue'
import ChatAttachmentDetails from '@/components/ui/ChatAttachmentDetails.vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ChatImageThumb from '@/components/ui/ChatImageThumb.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import { imgSrc } from '@/plugins/api/shared/imageSource'
import { useChatImagePreview } from '@/plugins/api/composables/useChatImagePreview'
import { useImageAttachments } from '@/plugins/api/composables/useImageAttachments'
import { attachmentDisplayName, isImageAttachment } from '@/plugins/api/shared/attachments'
import type { ClarifyImage } from '@/plugins/api/shared/types'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import type { ReferenceDropOutcome } from '@plugins/conversation/web/contracts/referenceDrag'
import {
  applyComposerAutoGrow,
  PARAGRAPH_AUTO_GROW_MAX,
  PARAGRAPH_AUTO_GROW_MIN,
  PARAGRAPH_AUTO_GROW_MIN_COMPACT,
} from '@/plugins/api/shared/composerAutoGrow'
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{
  disabled?: boolean
  placeholder?: string
  /** When true, hide image paste/upload UI and only expose textarea. */
  textOnly?: boolean
  /**
   * ComposerShell host: full-width multiline textarea, no side-by-side attach.
   * Attach stays in the shell toolbar via pickFiles().
   */
  embedded?: boolean
  /** Height-constrained hosts (mobile drawer): start at two lines, still auto-grows. */
  compact?: boolean
  /** Accepts dragged references; see AttachmentDropZone. */
  acceptReference?: (ref: MessageReference) => ReferenceDropOutcome
}>()

const { t } = useI18n()
const text = defineModel<string>('text', { default: '' })
const images = defineModel<ClarifyImage[]>('images', { default: () => [] })

const { attachments, fileInput, notice, addFiles, onPickFiles, onPaste, removeAttachment } = useImageAttachments()
const { preview: imagePreview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()

const textareaRef = ref<HTMLTextAreaElement | null>(null)
const overflowScroll = ref(false)
let composerResizeObserver: ResizeObserver | null = null

const defaultPlaceholder = computed(() =>
  props.textOnly ? t('common.paragraphInput.placeholderTextOnly') : t('common.paragraphInput.placeholderWithImages'),
)

const autoGrowMin = computed(() => (props.compact ? PARAGRAPH_AUTO_GROW_MIN_COMPACT : PARAGRAPH_AUTO_GROW_MIN))

function autoGrow() {
  const el = textareaRef.value
  if (!el) return
  overflowScroll.value = applyComposerAutoGrow(el, {
    min: autoGrowMin.value,
    max: PARAGRAPH_AUTO_GROW_MAX,
    emptyHint: props.placeholder || defaultPlaceholder.value,
  })
}

function onTextInput() {
  autoGrow()
}

function onTextPaste(e: ClipboardEvent) {
  if (!props.textOnly) onPaste(e)
  nextTick(autoGrow)
}

watch(
  attachments,
  (v) => {
    if (!props.textOnly) images.value = v
  },
  { deep: true },
)
watch(
  images,
  (v) => {
    if (!props.textOnly && v !== attachments.value) attachments.value = v ? [...v] : []
  },
  { immediate: true, deep: true },
)
watch(text, () => nextTick(autoGrow), { immediate: true })
watch(attachments, () => nextTick(autoGrow), { deep: true })
onMounted(() => {
  nextTick(() => {
    autoGrow()
    const el = textareaRef.value
    if (el && typeof ResizeObserver !== 'undefined') {
      composerResizeObserver?.disconnect()
      composerResizeObserver = new ResizeObserver(() => autoGrow())
      composerResizeObserver.observe(el)
    }
  })
})
onBeforeUnmount(() => {
  composerResizeObserver?.disconnect()
  composerResizeObserver = null
})

function pickFiles() {
  fileInput.value?.click()
}

defineExpose({ pickFiles, textarea: textareaRef })
</script>

<template>
  <AttachmentDropZone data-testid="paragraph-input-root" :data-text-only="textOnly ? '1' : '0'" :disabled="disabled" :no-files="textOnly" :accept-reference="acceptReference" @files="addFiles">
    <div
      v-if="!textOnly && notice?.kind === 'error'"
      class="mb-2 rounded-lg border border-err/40 bg-err/10 px-2.5 py-1.5 text-[12px] text-err"
      data-testid="paragraph-attach-notice"
      role="alert"
    >
      {{ notice.text }}
    </div>
    <div v-if="!textOnly && attachments.length" class="mb-2 flex flex-wrap gap-1.5">
      <div v-for="(im, ii) in attachments" :key="ii" class="relative">
        <ChatImageThumb
          v-if="isImageAttachment(im) && im.readState !== 'reading'"
          mode="previewable"
          size="sm"
          thumb-class="rounded-md"
          :src="imgSrc(im)"
          :label="attachmentDisplayName(im, ii)"
          :alt="attachmentDisplayName(im, ii)"
          test-id="paragraph-draft-image-thumb"
          @preview="openChatImagePreview(imgSrc(im), attachmentDisplayName(im, ii))"
        />
        <ChatFileAttachment v-else :attachment="im" compact data-testid="paragraph-pending-file-chip" />
        <ChatAttachmentDetails v-if="isImageAttachment(im) && im.readState !== 'reading'" :attachment="im" :index="ii" />
        <button
          type="button"
          class="absolute -right-1.5 -top-1.5 flex h-4 w-4 items-center justify-center rounded-full pending-attach-remove"
          :disabled="disabled"
          @click.stop="removeAttachment(ii)"
          :aria-label="t('common.attachments.remove', { name: attachmentDisplayName(im, ii) })"
        >
          <Icon name="close" :size="9" />
        </button>
      </div>
    </div>
    <div :class="embedded ? 'min-w-0' : 'flex min-w-0 items-end gap-2'">
      <input v-if="!textOnly" ref="fileInput" type="file" multiple class="hidden" @change="onPickFiles" />
      <button
        v-if="!textOnly && !embedded"
        type="button"
        class="flex h-10 w-10 shrink-0 items-center justify-center rounded-md border border-line text-txt2 hover:border-line-strong disabled:opacity-50"
        data-testid="paragraph-input-attach"
        :disabled="disabled"
        :title="t('common.paragraphInput.addImage')"
        @click="fileInput?.click()"
      >
        <Icon name="paperclip" :size="16" />
      </button>
      <textarea
        ref="textareaRef"
        v-model="text"
        data-testid="paragraph-input"
        :rows="compact ? 2 : 3"
        class="composer-hint-wrap min-w-0 w-full resize-none disabled:opacity-60"
        :class="[
          embedded
            ? 'border-0 bg-transparent p-0 text-sm text-txt shadow-none outline-none focus:ring-0'
            : 'input flex-1',
          compact ? 'min-h-[40px]' : 'min-h-[72px]',
          overflowScroll ? 'scroll-area max-h-[320px] overflow-y-auto' : 'overflow-y-hidden',
        ]"
        :disabled="disabled"
        :placeholder="placeholder || defaultPlaceholder"
        @input="onTextInput"
        @paste="onTextPaste"
      />
    </div>
    <ChatImagePreviewModal
      :open="!!imagePreview"
      :src="imagePreview?.src || ''"
      :label="imagePreview?.label || ''"
      test-id-prefix="paragraph-image-preview"
      @close="closeChatImagePreview"
    />
  </AttachmentDropZone>
</template>

<style scoped>
.composer-hint-wrap::placeholder {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  overflow: visible;
  text-overflow: unset;
}
.composer-hint-wrap::-webkit-input-placeholder {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  overflow: visible;
  text-overflow: unset;
}
</style>

