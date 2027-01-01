<script setup lang="ts">
import { defineAsyncComponent, onBeforeUnmount, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useSidebarNavigation } from '@/plugins/api/composables/useSidebarNavigation'
import ConversationDeleteDialog from './ConversationDeleteDialog.vue'
import SessionAvatarEditor from '../../contracts/SessionAvatarEditor.vue'
import { useConversations } from '../../contracts/useConversations'

const ConversationSearch = defineAsyncComponent(() => import('./ConversationSearch.vue'))
const { avatarTarget, deleteTarget } = useConversations()
const { chatSearchOpen } = useSidebarNavigation()
const route = useRoute()
watch(() => route.fullPath, () => { chatSearchOpen.value = false })

function shortcut(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || event.altKey || event.shiftKey ||
      !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 'k') return
  if (document.querySelector('[aria-modal="true"]')) return
  event.preventDefault()
  chatSearchOpen.value = true
}
onMounted(() => window.addEventListener('keydown', shortcut))
onBeforeUnmount(() => window.removeEventListener('keydown', shortcut))
</script>

<template>
  <ConversationSearch v-if="chatSearchOpen" @close="chatSearchOpen = false" />
  <SessionAvatarEditor v-if="avatarTarget?.avatar" :key="avatarTarget.id" :session="avatarTarget" :avatar="avatarTarget.avatar" @close="avatarTarget = null" />
  <ConversationDeleteDialog v-if="deleteTarget" :key="deleteTarget.session.id" v-bind="deleteTarget" @close="deleteTarget = null" />
</template>
