<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { api } from '../../contracts/client'
import { conversationErrorText } from '../../contracts/conversationErrors'
import { discardChatDrafts } from '../../contracts/sessionDrafts'
import { useSidebarPins } from '../../contracts/sidebarPins'
import { isConversationActive, useConversations } from '../../contracts/useConversations'

const { session, side } = defineProps<{ session: Conversation; side: boolean }>()
const emit = defineEmits<{ close: [] }>()
const { t, te, locale } = useI18n()
const router = useRouter()
const store = useConversations()
const { isPinned, unpin } = useSidebarPins()
const pending = ref(false)
const error = ref('')
const active = computed(() => isConversationActive(store.sessions.value.find(row => row.id === session.id) ?? session))
let disposed = false
onBeforeUnmount(() => { disposed = true })

// Closing the last live chat can remove the row that opened this dialog.
// Keep the confirmation in the shell until the server acknowledges deletion.
async function remove() {
  if (pending.value) return
  pending.value = true
  error.value = ''
  const id = session.id
  try {
    if (active.value) {
      const closed = await api.closeConversation(id)
      if (disposed) return
      store.upsert(closed)
    }
    const { deletedSessionIds } = await api.deleteConversation(id)
    if (disposed) return
    const route = router.currentRoute.value
    if (route.name === 'conversation-session' && deletedSessionIds.includes(String(route.params.id))) {
      await router.replace('/dashboard')
    }
    store.remove(deletedSessionIds)
    for (const removed of deletedSessionIds) {
      const key = 'conversation:' + removed
      if (isPinned(key)) unpin(key)
    }
    await nextTick()
    discardChatDrafts(deletedSessionIds)
    emit('close')
  } catch (e) {
    if (disposed) return
    error.value = conversationErrorText(e, t, te, locale.value)
    void store.refresh()
  } finally {
    pending.value = false
  }
}
</script>

<template>
  <AppModal open :title="t('pages.conversation.delete.title')" :width="420" trap-focus
    :close-on-esc="!pending" :close-on-backdrop="!pending" @close="!pending && emit('close')">
    <p class="mb-3 break-words text-sm font-semibold" data-testid="conversation-delete-name">{{ session.title || t('pages.conversation.untitled') }}</p>
    <div v-if="!side" class="text-[13px]" data-testid="conversation-delete-sides">
      <p class="text-err">{{ t('pages.conversation.delete.sideWarning') }}</p>
      <p class="mt-2 text-txt2">{{ t('pages.conversation.delete.sideEffects') }}</p>
    </div>
    <p v-else class="text-[13px] text-txt2" data-testid="conversation-delete-side-only">
      {{ active ? t('pages.conversation.delete.bodyActive') : t('pages.conversation.delete.body') }}
    </p>
    <p v-if="error" role="alert" class="mt-3 break-words text-[13px] text-err">{{ error }}</p>
    <template #footer>
      <AppButton variant="ghost" data-testid="conversation-delete-cancel" :disabled="pending" @click="emit('close')">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="danger" icon="trash" :loading="pending" data-testid="conversation-delete-confirm" @click="remove">{{ t('pages.conversation.delete.confirm') }}</AppButton>
    </template>
  </AppModal>
</template>
