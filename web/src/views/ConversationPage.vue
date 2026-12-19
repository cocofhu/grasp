<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ConversationPane from '@/components/conversation/ConversationPane.vue'
import { useConversations } from '@/lib/conversation/useConversations'

const route = useRoute()
const router = useRouter()
const store = useConversations()
const sessionId = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))
onMounted(() => void store.refresh())
</script>

<template>
  <main class="flex h-full min-h-0 min-w-0 overflow-hidden bg-base" data-testid="conversation-view">
    <ConversationPane :key="sessionId" :session-id="sessionId" @back="router.replace('/dashboard')" />
  </main>
</template>
