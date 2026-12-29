<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SandboxView } from '@/plugins/api/transport/apiTypes'
import { api } from '../contracts/client'
import SandboxStageSurface from '../contracts/SandboxStageSurface.vue'

const props = defineProps<{ projectId: string; expanded: boolean; owner?: boolean }>()
defineEmits<{ close: []; expand: [] }>()
const { t } = useI18n()
const instance = ref<Pick<SandboxView, 'id' | 'projectId' | 'status'>>()
const terminal = ref<InstanceType<typeof SandboxStageSurface>>()
const state = ref<'connecting' | 'connected' | 'disconnected' | 'offline' | 'failed'>('connecting')
const loading = ref(false)

async function open(wake = false) {
  if (loading.value) return
  loading.value = true
  state.value = 'connecting'
  try {
    const row = (await api.projectShellTargets(props.projectId)).find(s => s.projectId === props.projectId)
    const next = wake && props.owner && row?.status === 'stopped' ? await api.wakeSandbox(row.id) : row
    instance.value = next?.projectId === props.projectId ? next : undefined
    if (instance.value?.status !== 'running') state.value = 'offline'
  } catch {
    instance.value = undefined
    state.value = 'failed'
  } finally {
    loading.value = false
  }
}
function connected() {
  state.value = 'connected'
  terminal.value?.focus()
}
onMounted(() => open())
</script>

<template>
  <aside class="console" :aria-label="t('pages.svc.shell')">
    <header>
      <strong>{{ t('pages.svc.shell') }}</strong>
      <small role="status">{{ t('pages.svc.' + state) }}</small>
      <button @click="$emit('expand')">{{ t(expanded ? 'pages.svc.restore' : 'pages.svc.expand') }}</button>
      <button @click="$emit('close')">{{ t('pages.svc.close') }}</button>
    </header>
    <SandboxStageSurface v-if="instance?.status === 'running'" ref="terminal" kind="terminal" :sandbox="instance" :project-id="projectId" active
      @connected="connected" @lost="state = 'disconnected'" />
    <div v-else class="m-auto p-6 text-center">
      <template v-if="!loading">
        <p v-if="instance?.status === 'stopped'">{{ t(owner ? 'pages.svc.sleep' : 'pages.svc.askOwner') }}</p>
        <button @click="open(!!owner)">{{ t(owner && instance?.status === 'stopped' ? 'pages.svc.wake' : 'pages.svc.refresh') }}</button>
      </template>
    </div>
    <footer>{{ t('pages.svc.hold') }}</footer>
  </aside>
</template>

<style scoped>
.console { display:grid; grid-template-rows:auto minmax(0,1fr) auto; overflow:hidden; min-width:0; background:#0b0e14; color:#edf2fa; border-radius:12px; }
header { display:flex; align-items:center; flex-wrap:wrap; gap:6px; padding:9px 12px; background:#171c25; }
small,footer { color:#b3bed0; font-size:12px; }
small { margin-right:auto; }
footer { padding:6px 14px; }
button { font-size:12px; border-radius:6px; padding:5px 8px; background:#292f3b; }
</style>
