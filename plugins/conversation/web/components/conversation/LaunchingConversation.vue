<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import type { HomeSubmission } from '../../contracts/sessionDrafts'
import { hasReferenceSource } from '../../contracts/referenceSources'
import { provisionalTitle } from '../../contracts/useConversations'
import { useChatTailScroll } from '../../lib/chat/chatScroll'
import { optimisticTurns } from '../../lib/conversation/acpTurn'
import ChatAttachments from '../chat/ChatAttachments.vue'
import ChatMessageRail from '../chat/ChatMessageRail.vue'
import ConversationWorkspace from '../chat/ConversationWorkspace.vue'
import ConversationTurns from './ConversationTurns.vue'

const props = defineProps<{ request: HomeSubmission; side?: boolean; defaultRepo?: string }>()
defineEmits<{ preview: [src: string, label: string] }>()
const { t } = useI18n()
const { scroller, onScroll, scrollDown } = useChatTailScroll()
const turns = computed(() => {
  const { id, snapshot } = props.request
  return optimisticTurns(id, snapshot.text, snapshot.images, snapshot.tokens.map(token => token.ref).filter(hasReferenceSource))
})
const title = computed(() => provisionalTitle(props.request.snapshot) || t('pages.conversation.untitled'))
onMounted(() => scrollDown())
</script>

<template>
  <ConversationWorkspace
    class="chat-pane conversation-pane"
    data-testid="launching-conversation"
    :scope-key="request.id"
    :session-name="title"
    :show-toolbar="!side"
    :nested="side"
    :panel-enabled="false"
  >
    <template #session-icon>
      <span class="grid w-6 shrink-0 place-items-center md:w-7"><Icon name="chat" :size="18" /></span>
    </template>
    <div class="relative flex min-h-0 flex-1 flex-col">
      <ChatMessageRail :items="[{ id: 'u:' + request.id, title }]" :scroller="scroller" :scope-key="request.id" />
      <div
        ref="scroller"
        class="chat-pane-transcript scroll-area min-h-0 flex-1 overflow-y-auto"
        data-testid="conversation-transcript"
        @scroll.passive="onScroll"
      >
        <div class="chat-pane-column space-y-6">
          <ConversationTurns
            :turns="turns"
            :default-repo="defaultRepo"
            :preparation-label="t('pages.conversation.phase.preparing')"
            online
          >
            <template #attachments="{ turn }">
              <ChatAttachments v-if="turn.images?.length" :images="turn.images" sent @preview="(src, label) => $emit('preview', src, label)" />
            </template>
          </ConversationTurns>
        </div>
      </div>
    </div>
  </ConversationWorkspace>
</template>
