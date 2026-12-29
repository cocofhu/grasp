<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { useChatImagePreview } from '@/plugins/api/composables/useChatImagePreview'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { newClientMessageId } from '../../contracts/clientMessageId'
import { githubRepoOf } from '../../contracts/referenceDisplay'
import { drafts, homeSubmissions, useSessionDraft, type HomeSubmission } from '../../contracts/sessionDrafts'
import { CONVERSATION_TITLE_MAX } from '../../contracts/useConversations'
import { useChatComposerDraft } from '../../lib/chat/useChatComposerDraft'
import { useConversationLauncher } from '../../lib/conversation/useConversationLauncher'
import ChatComposer from '../chat/ChatComposer.vue'
import ComposerPrimaryAction from './ComposerPrimaryAction.vue'
import ConversationAgentSelect from './ConversationAgentSelect.vue'
import ConversationLimitModal from './ConversationLimitModal.vue'
import ConversationModelSelect from './ConversationModelSelect.vue'

const props = defineProps<{ parent: Conversation }>()
const emit = defineEmits<{ created: [row: Conversation] }>()
const { t } = useI18n()
const { preview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()
const launcher = useConversationLauncher({ rememberAgent: false })
const { agents, agentName, initialModelId, modelChoices, serviceTier, reasoningEffort, error, loading, limitOpen } = launcher
const scope = computed(() => ({
  projectId: props.parent.shared ? props.parent.projectId : undefined,
  agent: agentName.value,
  repositories: props.parent.repos?.map((repo) => repo.repositoryId) ?? [],
}))
const draft = useChatComposerDraft(computed(() => githubRepoOf(props.parent.repos?.[0]?.repoUrl)))
const draftKey = computed(() => 'side:' + props.parent.id)
const { capture, restore, restored, current } = useSessionDraft(draftKey, draft)
const submission = computed(() => homeSubmissions.get(draftKey.value))
const ready = computed(() => !!props.parent.projectId && !!props.parent.spaceId && !props.parent.workspaceDeleted)
const pending = computed(() => !!submission.value?.pending)
const canSubmit = computed(() => ready.value && !pending.value && !loading.value && launcher.canStart.value &&
  !!(draft.input.value.trim() || draft.attach.attachments.value.length || draft.mention.refs.value.length))

let mounted = true
watch(submission, (next, prior) => {
  if (!next && prior && restored.value === prior.id && current()) restore()
})
onMounted(async () => {
  if (!window.matchMedia?.('(pointer: coarse)').matches) draft.textarea.value?.focus()
  const saved = submission.value
  if (saved && saved.id === restored.value) launcher.restoreAttempt(saved.attempt)
  await launcher.load()
  if (mounted && current() && !saved?.attempt) await launcher.preselect(props.parent)
})
onBeforeUnmount(() => { mounted = false })

async function submit() {
  const { projectId, spaceId } = props.parent
  if (!canSubmit.value || !projectId || !spaceId || draft.attach.blockSendIfOversized()) return
  const key = draftKey.value
  const previous = submission.value
  const request: HomeSubmission = previous && previous.id === restored.value
    ? { ...previous, pending: true, error: '' }
    : { id: newClientMessageId(), snapshot: JSON.parse(JSON.stringify(capture())), pending: true }
  restored.value = request.id
  homeSubmissions.set(key, request)
  const firstLine = request.snapshot.text.trim().split(/\r?\n/, 1)[0] || ''
  const title = Array.from(firstLine).slice(0, CONVERSATION_TITLE_MAX).join('')
  const row = await launcher.start(
    { projectId, id: spaceId, ready: true },
    { ...request.snapshot, expectedShared: !!props.parent.shared },
    title, request, 'inherit', props.parent.id,
  )
  // A tab can close or be reopened while creation or the first send is in flight.
  if (!current() || homeSubmissions.get(key) !== request) return
  if (!row) {
    homeSubmissions.set(key, { ...request, pending: false, error: error.value })
    return
  }
  if (drafts.get(key)?.restoredId === request.id) drafts.delete(key)
  homeSubmissions.delete(key)
  if (mounted && draftKey.value === key) {
    restore()
    emit('created', row)
  }
}
</script>

<template>
  <section class="side-chat-draft" data-testid="side-chat-draft">
    <div class="scroll-area flex min-h-0 flex-1 flex-col overflow-y-auto text-center">
      <div class="mx-auto my-auto flex max-w-xs flex-col items-center gap-2 px-3 py-5">
        <Icon name="chat" :size="24" class="text-txt3" />
        <h2 class="text-[15px] font-medium text-txt">{{ t('pages.conversation.sideChat.draftTitle') }}</h2>
        <p class="text-[13px] leading-relaxed text-txt2">{{ t('pages.conversation.sideChat.draftHint') }}</p>
        <RouterLink v-if="!loading && !agents.length" to="/agents" class="text-xs text-accent-2">
          {{ t('pages.conversation.agentSelect.manage') }}
        </RouterLink>
      </div>
    </div>
    <p v-if="!ready || error || submission?.error" role="alert" class="mb-2 break-words text-[13px] text-err">
      {{ !ready ? t('projects.notReady') : error || submission?.error }}
    </p>
    <ChatComposer
      :draft="draft"
      :picks="[]"
      :scope="scope"
      :placeholder="t('pages.conversation.sideChat.draftPlaceholder')"
      :disabled="!ready || pending"
      test-prefix="side-chat"
      pick-test-id="side-chat-pick"
      @send="submit"
      @preview="openChatImagePreview"
    >
      <template #model>
        <ConversationAgentSelect
          v-model="agentName"
          :agents="agents"
          :disabled="pending || loading"
          :loading="loading"
          :invalid="!!error && !agentName"
        />
        <ConversationModelSelect
          v-model="initialModelId"
          v-model:reasoning-effort="reasoningEffort"
          v-model:service-tier="serviceTier"
          flat
          :models="modelChoices"
          :disabled="pending || loading"
        />
      </template>
      <template #actions>
        <ComposerPrimaryAction
          kind="send"
          :label="t('pages.conversation.chat.send')"
          testid="side-chat-send"
          :disabled="!canSubmit"
          :busy="pending"
          @click="submit"
        />
      </template>
    </ChatComposer>
    <ConversationLimitModal :open="limitOpen" @close="limitOpen = false" @freed="limitOpen = false" />
    <ChatImagePreviewModal
      :open="!!preview"
      :src="preview?.src || ''"
      :label="preview?.label || ''"
      @close="closeChatImagePreview"
    />
  </section>
</template>

<style scoped>
.side-chat-draft {
  display: flex;
  flex-direction: column;
  container-type: inline-size;
  min-width: 0;
  min-height: 0;
  height: 100%;
  padding: 0 12px 12px;
}
</style>
