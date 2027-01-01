<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import ProjectSettingSwitch from '@plugins/projects/web/contracts/ProjectSettingSwitch.vue'
import type { SandboxView } from '@/plugins/api/transport/apiTypes'
import { api } from '../contracts/client'
import { canSetSandboxKeepAlive } from '../contracts/sandboxDisplayState'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const chats = useConversations()
const sandbox = ref<SandboxView>()
const loading = ref(true)
const saving = ref(false)
const failed = ref(false)
const controller = new AbortController()

async function load() {
  loading.value = true
  failed.value = false
  try {
    const rows = await api.listSandboxes(controller.signal)
    sandbox.value = rows.find(row => row.projectId === props.projectId && canSetSandboxKeepAlive(row))
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

async function save(enabled: boolean) {
  const current = sandbox.value
  if (!current || current.projectId !== props.projectId || saving.value) return
  saving.value = true
  try {
    const saved = await api.setSandboxKeepAlive(current.id, enabled)
    if (controller.signal.aborted) return
    if (saved.id !== current.id || saved.projectId !== props.projectId) {
      failed.value = true
      return
    }
    sandbox.value = saved
    chats.updateSandbox(saved)
  } catch {
    failed.value = true
  } finally {
    saving.value = false
  }
}

onMounted(load)
onBeforeUnmount(() => controller.abort())
</script>

<template>
  <ProjectSettingSwitch v-if="loading || failed || canSetSandboxKeepAlive(sandbox)"
    icon="server" test-id="project-sandbox-keep-alive" :label="t('pages.sandboxes.keepAlive')"
    :description="t('pages.sandboxes.keepAliveHint')" :error="failed ? t('pages.sandboxes.policyError') : undefined"
    :loading="loading" :disabled="saving" :model-value="sandbox?.keepAlive" @retry="load" @update:model-value="save" />
</template>
