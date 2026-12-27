<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import type { components } from '@/plugins/api/schemas'

defineProps<{
  review: components['schemas']['ConversationActionReview']
  deciding: boolean
}>()
defineEmits<{
  decide: [choice: components['schemas']['ConversationReviewDecision']['choice']]
}>()
const { t } = useI18n()
</script>

<template>
  <section
    class="rounded-lg border border-warn/40 bg-warn/5 p-3 text-[13px] leading-relaxed text-txt"
    data-testid="action-review"
    aria-live="polite"
  >
    <div class="flex items-center gap-2 font-semibold">
      <Icon name="clock" class="text-warn" :size="16" />
      {{ t('pages.conversation.review.title') }}
    </div>
    <ul class="my-1 max-h-24 overflow-y-auto">
      <li v-for="action in review.actions" :key="action.callId" class="flex items-baseline gap-2">
        <span class="shrink-0">{{ t(`pages.conversation.review.${action.kind}`) }}</span>
        <code class="break-all text-xs text-txt2">{{ action.callId }}</code>
      </li>
    </ul>
    <p class="text-txt2">{{ t('pages.conversation.review.reason') }}</p>
    <p class="text-txt2">{{ t('pages.conversation.review.effect', { n: review.waiting }) }}</p>
    <div class="mt-3 flex flex-wrap items-center gap-2">
      <AppButton size="sm" variant="primary" :disabled="deciding" @click="$emit('decide', 'continue')">
        {{ t('pages.conversation.review.continue') }}
      </AppButton>
      <AppButton v-if="review.waiting" size="sm" variant="outline" :disabled="deciding" @click="$emit('decide', 'cancel')">
        {{ t('pages.conversation.review.cancel') }}
      </AppButton>
    </div>
  </section>
</template>
