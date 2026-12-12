<script setup lang="ts">
import { computed, inject, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import { api } from '@/lib/api/api'
import { codedErrorMessage } from '@/lib/api/apiErrors'
import { armSidebarHandoff, clearSidebarHandoff } from '@/lib/inbox/sidebarHandoff'
import { notifyRecentActivity } from '@/lib/run/recentRuns'
import { workflowSessionRun } from './workflowSessionContext'

const run = inject(workflowSessionRun, undefined)
const { t } = useI18n()
const confirmNode = computed(() => {
  const session = run?.value.workflowSession
  return session?.canWrite ? session.confirmNodeId : undefined
})
const busy = ref(false)
const error = ref('')

async function confirm() {
  const node = confirmNode.value
  const runId = run?.value.id
  if (!node || !runId || busy.value) return
  busy.value = true
  error.value = ''
  try {
    armSidebarHandoff(runId, node)
    await api.confirmWorkflowNode(runId, node)
    notifyRecentActivity()
  } catch (e) {
    clearSidebarHandoff(runId)
    error.value = codedErrorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="confirmNode" class="mb-2 flex flex-wrap items-center justify-end gap-2">
    <p v-if="error" class="text-[12px] text-err" role="alert">{{ error }}</p>
    <AppButton variant="primary" size="sm" icon="check" :loading="busy" data-testid="workflow-session-confirm" @click="confirm">
      {{ t('pages.clarify.confirmFlow') }}
    </AppButton>
  </div>
</template>
