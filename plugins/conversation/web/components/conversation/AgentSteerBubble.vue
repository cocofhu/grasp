<script setup lang="ts">
import { computed, inject } from 'vue'
import { useChatImagePreview } from '@/plugins/api/composables/useChatImagePreview'
import { EMBED_IMAGE_PREVIEW_KEY } from '../../lib/inbox/embedImagePreview'
import { renderChatMarkdown } from '@/plugins/api/shared/markdown'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import ChatImageThumb from '@/components/ui/ChatImageThumb.vue'
import ChatUserTurn from './ChatUserTurn.vue'

const props = withDefaults(
  defineProps<{
    text: string
    createdAt?: string
    imageUrls?: string[]
    label: string
  }>(),
  { imageUrls: () => [] },
)

const images = computed(() => {
  const seen = new Set<string>()
  return props.imageUrls
    .map((url) => url.trim())
    .filter((url) => {
      if (!url || seen.has(url) || !/^data:image\//i.test(url) && !/^https?:\/\//i.test(url)) return false
      seen.add(url)
      return true
    })
    .map((url, index) => ({
      url,
      name: `${props.label} ${index + 1}`,
    }))
})

// The attachment line steerText (and the server's SteerText) appends, in
// either language; its image count is drawn as thumbnails instead.
const ATTACHMENT_LINES = [
  { line: /(?:^|\n)\[附件\] ([^\n]*)$/u, separator: '、', images: /^图片 ×\d+$/u, label: '[附件]' },
  { line: /(?:^|\n)\[attachments\] ([^\n]*)$/u, separator: ', ', images: /^\d+ images?$/u, label: '[attachments]' },
]

const bodyText = computed(() => {
  if (!props.imageUrls.length) return props.text
  for (const format of ATTACHMENT_LINES) {
    const m = props.text.match(format.line)
    if (!m) continue
    const kept = m[1].split(format.separator).filter((part) => !format.images.test(part.trim()))
    const head = props.text.slice(0, m.index)
    return (kept.length ? `${head}\n${format.label} ${kept.join(format.separator)}` : head).trim()
  }
  return props.text
})
const hasBody = computed(() => bodyText.value.trim() !== '')
const html = computed(() => renderChatMarkdown(bodyText.value))
const hasBlockMarkdown = computed(() => /<\/p>\s*<p|<(?:ul|ol|pre|blockquote|table|hr|h[1-6])\b/i.test(html.value))

// The embed chat opens images in its page-level window instead of a modal.
const embedImagePreview = inject(EMBED_IMAGE_PREVIEW_KEY, null)
const imagePreview = useChatImagePreview()

function openPreview(image: { url: string; name: string }) {
  if (embedImagePreview) embedImagePreview.open(image.url, image.name)
  else imagePreview.openChatImagePreview(image.url, image.name)
}
</script>

<template>
  <ChatUserTurn v-slot="{ timeTitle }" class="agent-steer-group" data-testid="agent-timeline-steer" :copy-text="bodyText" :created-at="createdAt">
    <div v-if="images.length" class="agent-steer-attachments" data-testid="agent-steer-attachments">
      <div
        v-for="(image, index) in images"
        :key="image.url"
        class="agent-steer-image"
        :data-testid="`agent-steer-image-${index}`"
      >
        <span class="agent-steer-badge agent-steer-image-badge" data-testid="agent-steer-image-badge">{{ label }}</span>
        <ChatImageThumb
          mode="previewable"
          lazy
          size="md"
          thumb-class="rounded-md"
          :src="image.url"
          :label="image.name"
          :alt="image.name"
          test-id="agent-steer-image-thumb"
          @preview="openPreview(image)"
        />
      </div>
    </div>
    <div v-if="hasBody" class="agent-steer" data-testid="agent-steer-bubble" :title="timeTitle">
      <span class="agent-steer-badge agent-steer-text-badge" data-testid="agent-steer-text-badge">{{ label }}</span>
      <div class="agent-steer-body chat-prose md" :class="{ 'agent-steer-body-block': hasBlockMarkdown }">
        <span class="agent-steer-markdown" v-html="html" />
      </div>
    </div>
    <ChatImagePreviewModal
      v-if="!embedImagePreview && images.length"
      :open="!!imagePreview.preview.value"
      :src="imagePreview.preview.value?.src || ''"
      :label="imagePreview.preview.value?.label || ''"
      test-id-prefix="agent-steer-image-preview"
      @close="imagePreview.closeChatImagePreview"
    />
  </ChatUserTurn>
</template>

<style scoped>
.agent-steer-group {
  align-self: flex-end;
  max-width: 88%;
  margin: 10px 0 8px;
}
.agent-steer-attachments + .agent-steer { margin-top: 12px; }
.agent-steer {
  position: relative;
  max-width: 100%;
  border-radius: 18px 18px 7px 18px;
  padding: 11px 16px;
  background: rgb(var(--c-elevated) / .8);
  color: rgb(var(--c-txt));
  font-size: 15px;
  line-height: 1.75;
  overflow-wrap: anywhere;
}
.agent-steer-attachments {
  max-width: 100%;
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
}
.agent-steer-image {
  position: relative;
  max-width: 100%;
}
.agent-steer-badge {
  position: absolute;
  z-index: 1;
  pointer-events: none;
  border-radius: 999px;
  padding: 2px 7px;
  font-size: 10px;
  font-weight: 600;
  line-height: 1.2;
  white-space: nowrap;
}
.agent-steer-image-badge {
  top: 4px;
  left: 4px;
  background: rgb(0 0 0 / .6);
  color: #fff;
}
.agent-steer-text-badge {
  top: -8px;
  left: 12px;
  border: 1px solid rgb(var(--c-line-strong));
  background: rgb(var(--c-surface));
  color: rgb(var(--c-txt2));
}
.agent-steer-body {
  min-width: 0;
  overflow-wrap: anywhere;
}
.agent-steer-markdown {
  display: inline;
}
.agent-steer-body .agent-steer-markdown :deep(p) {
  display: inline;
  margin: 0;
}
.agent-steer-body-block .agent-steer-markdown {
  display: block;
}
.agent-steer-body-block .agent-steer-markdown :deep(p) {
  display: block;
  margin: 0 0 11px;
}
.agent-steer-body-block .agent-steer-markdown :deep(p:last-child) { margin-bottom: 0; }
.agent-steer-markdown :deep(img) {
  display: block;
  max-width: 100%;
  max-height: 12rem;
  border-radius: 8px;
}
.agent-steer-markdown :deep(pre) {
  max-width: 100%;
  margin: 10px 0;
  overflow-x: auto;
}
.agent-steer-markdown :deep(:is(ul, ol)) { margin-block: 8px; }
.agent-steer-markdown :deep(:is(h1, h2, h3, h4)) { margin-block: 12px 6px; }
</style>
