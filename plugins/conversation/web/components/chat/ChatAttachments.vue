<script setup lang="ts">
import ChatFileAttachment from '@/components/ui/ChatFileAttachment.vue'
import ChatAttachmentDetails from '@/components/ui/ChatAttachmentDetails.vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ChatImageThumb from '@/components/ui/ChatImageThumb.vue'
import type { ClarifyImage } from '@/plugins/api/shared/types'
import { attachmentDisplayName, isImageAttachment } from '@/plugins/api/shared/attachments'
import { imgSrc } from '@/plugins/api/shared/imageSource'

const { t } = useI18n()

defineProps<{ images: ClarifyImage[]; sent?: boolean }>()
defineEmits<{ preview: [src: string, label: string]; remove: [index: number] }>()
</script>

<template>
  <div v-if="images.length" class="flex flex-wrap gap-1.5" :class="sent ? 'justify-end' : 'mb-2'">
    <div v-for="(image, index) in images" :key="index" :class="sent ? 'contents' : 'relative'">
      <ChatImageThumb
        v-if="isImageAttachment(image) && image.readState !== 'reading'"
        mode="previewable"
        :size="sent ? 'md' : 'sm'"
        thumb-class="rounded-md"
        :src="imgSrc(image)"
        :label="attachmentDisplayName(image, index)"
        :alt="attachmentDisplayName(image, index)"
        @preview="$emit('preview', imgSrc(image), attachmentDisplayName(image, index))"
      />
      <ChatFileAttachment v-else :attachment="image" :compact="!sent" />
      <ChatAttachmentDetails v-if="!sent && isImageAttachment(image) && image.readState !== 'reading'" :attachment="image" :index="index" />
      <button v-if="!sent" type="button" class="absolute -right-1.5 -top-1.5 flex h-4 w-4 items-center justify-center rounded-full pending-attach-remove" @click="$emit('remove', index)" :aria-label="t('common.attachments.remove', { name: attachmentDisplayName(image, index) })">
        <Icon name="close" :size="9" />
      </button>
    </div>
  </div>
</template>
