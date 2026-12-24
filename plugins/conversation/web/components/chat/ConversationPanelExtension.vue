<script setup lang="ts">
import { onBeforeUnmount, type Component } from 'vue'
import { featureHttp } from '@/plugins/api/http'
import type { ConversationPanelProps } from '@/plugins/api/web'

const props = defineProps<{ component: Component; sessionId: string }>()
const controller = new AbortController()
const context: ConversationPanelProps = {
  sessionId: props.sessionId,
  signal: controller.signal,
  request: (path, init) => featureHttp.request(path, { ...init, signal: controller.signal }),
}
onBeforeUnmount(() => controller.abort())
</script>

<template>
  <div class="conversation-panel-content">
    <component :is="component" v-bind="context" />
  </div>
</template>
