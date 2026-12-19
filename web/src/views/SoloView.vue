<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import SoloSessionPane from '@/components/solo/SoloSessionPane.vue'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'

const route = useRoute()
const router = useRouter()
const store = useSoloSessions()
const sessionId = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))
onMounted(() => void store.refresh())
</script>

<template>
  <main class="flex h-full min-h-0 min-w-0 overflow-hidden bg-base" data-testid="solo-view">
    <SoloSessionPane :key="sessionId" :session-id="sessionId" @back="router.replace('/dashboard')" />
  </main>
</template>
