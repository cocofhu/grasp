<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ConversationPane from '../components/conversation/ConversationPane.vue'
import { useConversations } from '../contracts/useConversations'
import { sideParent } from '../contracts/sideChatTree'

const route = useRoute()
const router = useRouter()
const store = useConversations()
const requestedId = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))
// Old bookmarks, handoff toasts and search links can all target a child directly.
const parent = computed(() => {
  const rows = store.sessions.value
  const requested = rows.find(row => row.id === requestedId.value)
  return requested && sideParent(requested, rows)
})
const sessionId = computed(() => parent.value?.id || requestedId.value)
const sideId = computed(() => parent.value ? requestedId.value : typeof route.query.side === 'string' ? route.query.side : '')
function selectSide(id: string) {
  if (!parent.value && id === sideId.value) return
  void router.replace({ path: '/conversations/' + sessionId.value, query: { ...route.query, side: id || undefined } })
}
// Resolve a cold link before opening a socket so a child never mounts twice.
const resolving = ref(!store.loaded.value && !store.sessions.value.length)
onMounted(async () => {
  try { await store.refresh() }
  finally { resolving.value = false }
})
watch(parent, (row) => {
  if (row) selectSide(requestedId.value)
}, { immediate: true })
</script>

<template>
  <main class="flex h-full min-h-0 min-w-0 overflow-hidden bg-base" data-testid="conversation-view">
    <ConversationPane v-if="!resolving" :key="sessionId" :session-id="sessionId" :side-id="sideId" @select-side="selectSide" @back="router.replace('/dashboard')" />
  </main>
</template>
