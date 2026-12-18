<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import SoloSessionPane from '@/components/solo/SoloSessionPane.vue'
import SoloCreateModal from '@/components/solo/SoloCreateModal.vue'
import SoloSessionList from '@/components/solo/SoloSessionList.vue'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'

const route = useRoute()
const router = useRouter()
const store = useSoloSessions()
const sessionId = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))
onMounted(() => void store.refresh())
</script>

<template>
  <main class="flex h-full min-h-0 min-w-0 overflow-hidden bg-base" data-testid="solo-view">
    <SoloSessionPane v-if="sessionId" :key="sessionId" :session-id="sessionId" @back="router.replace('/dashboard')" />
    <div v-else class="min-h-0 flex-1 overflow-y-auto">
      <SoloSessionList @create="router.push({ path: '/solo', query: { new: '1' } })" />
    </div>
    <SoloCreateModal
      v-if="route.query.new === '1'"
      :key="route.fullPath"
      :preset-agent="typeof route.query.agent === 'string' ? route.query.agent : undefined"
      :space-id="typeof route.query.space === 'string' ? route.query.space : undefined"
      @close="router.replace({ path: route.path })"
    />
  </main>
</template>
