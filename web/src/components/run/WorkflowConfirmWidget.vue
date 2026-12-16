<script setup lang="ts">
import { computed, inject, onBeforeUnmount, ref, watch, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { api } from '@/lib/api/api'
import { codedErrorMessage } from '@/lib/api/apiErrors'
import { emptyComposerAction } from '@/lib/chat/emptyComposerAction'
import { bindConfirmFlowWindow } from '@/lib/inbox/confirmFlowWindow'
import { armSidebarHandoff, clearSidebarHandoff } from '@/lib/inbox/sidebarHandoff'
import { notifyRecentActivity } from '@/lib/run/recentRuns'
import { workflowSessionRun } from './workflowSessionContext'

const run = inject(workflowSessionRun, undefined)
const composer = inject(emptyComposerAction, undefined)
const { t } = useI18n()
// An accepted POST is not a transition. Require another server snapshot
// before offering the action again, even if the same node is waiting.
const awaitingSnapshot = ref(false)
watch(() => run?.value.workflowSession, () => { awaitingSnapshot.value = false })
const runId = computed(() => run?.value.id)
const visitId = computed(() => {
  const session = run?.value.workflowSession
  const transcript = session?.transcript
  if (transcript && transcript.nodeId === session?.confirmNodeId && Number.isSafeInteger(transcript.visitId) && transcript.visitId > 0) {
    return transcript.visitId
  }
  return undefined
})
const confirmNode = computed(() => {
  const current = run?.value
  if (awaitingSnapshot.value || !composer?.ready.value || current?.status !== 'waiting_human' || !current.workflowSession?.canWrite) return
  return visitId.value ? current.workflowSession.confirmNodeId : undefined
})
const open = ref(false)
const visible = ref(false)
const busy = ref(false)
const accepted = ref(false)
const error = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
bindConfirmFlowWindow(visible)

// A retry in the same dialog must replay exactly the same authorization.
let intent: { runId: string; node: string; visitId: number; clientMessageId: string } | undefined

function confirmationId() {
  if (crypto.randomUUID) return crypto.randomUUID()
  // randomUUID requires a secure context. getRandomValues also works over HTTP.
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}

function show() {
  if (!runId.value || !confirmNode.value || !visitId.value || open.value || busy.value || accepted.value) return
  intent = { runId: runId.value, node: confirmNode.value, visitId: visitId.value, clientMessageId: confirmationId() }
  error.value = ''
  open.value = visible.value = true
}

function dismiss() {
  if (!busy.value) open.value = false
}

if (composer && run) {
  const { action } = composer
  watchEffect(() => {
    action.value = confirmNode.value && !accepted.value ? {
      label: t('pages.clarify.confirmFlow'),
      title: t('pages.clarify.confirmFlowTitle'),
      testid: 'workflow-session-confirm',
      disabled: busy.value,
      invoke: show,
    } : undefined
  })
  onBeforeUnmount(() => { action.value = undefined })
}

watch([runId, confirmNode, visitId], () => {
  if (!busy.value && !accepted.value) open.value = false
})

function afterLeave() {
  clearTimeout(timer)
  visible.value = accepted.value = false
}

onBeforeUnmount(() => clearTimeout(timer))

async function confirm() {
  if (!intent || !open.value || busy.value || accepted.value) return
  if (intent.runId !== runId.value || intent.node !== confirmNode.value || intent.visitId !== visitId.value) {
    dismiss()
    return
  }
  const { runId: id, node, visitId: visit, clientMessageId } = intent
  busy.value = true
  error.value = ''
  try {
    armSidebarHandoff(id, node)
    await api.confirmWorkflowNode(id, node, visit, clientMessageId)
    notifyRecentActivity()
    accepted.value = true
    awaitingSnapshot.value = true
    timer = setTimeout(dismiss, 880)
  } catch (e) {
    clearSidebarHandoff(id)
    if (id !== runId.value || visit !== visitId.value) open.value = false
    error.value = codedErrorMessage(e) || t('pages.clarify.confirmFlowDialogRetry')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AppModal
    v-if="run"
    :open="open"
    :title="t('pages.clarify.confirmFlowDialogTitle')"
    :width="440"
    trap-focus
    close-on-esc
    :dim-content="accepted"
    @close="dismiss"
    @after-leave="afterLeave"
  >
    <p data-testid="confirm-flow-dialog-body">{{ t('pages.clarify.confirmFlowDialogBody') }}</p>
    <p v-if="error" class="mt-3 text-err" role="alert">{{ error }}</p>
    <template #footer>
      <AppButton variant="ghost" icon="close" :disabled="busy" data-testid="confirm-flow-dialog-cancel" @click="dismiss">
        {{ t('common.buttons.cancel') }}
      </AppButton>
      <AppButton variant="primary" icon="check" :loading="busy" :disabled="!confirmNode" data-testid="confirm-flow-dialog-accept" @click="confirm">
        {{ t('pages.clarify.confirmFlowDialogConfirm') }}
      </AppButton>
    </template>
    <template #cover>
      <div v-if="accepted" class="confirm-flow-done" data-testid="confirm-flow-dialog-done" role="status">
        <div class="confirm-flow-ring" aria-hidden="true">
          <div class="confirm-flow-disk" />
          <svg class="confirm-flow-check" viewBox="0 0 24 24"><path pathLength="28" d="M4.2 12.2 L9.3 17.3 L19.8 6.4" /></svg>
        </div>
        <div class="confirm-flow-label">{{ t('pages.clarify.confirmFlowDialogDone') }}</div>
      </div>
    </template>
  </AppModal>
</template>

<style scoped>
.confirm-flow-done {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  text-align: center;
}
.confirm-flow-ring {
  position: relative;
  display: flex;
  width: 52px;
  height: 52px;
  align-items: center;
  justify-content: center;
  color: rgb(var(--c-ok));
}
.confirm-flow-disk {
  position: absolute;
  inset: 0;
  border-radius: 50%;
  background: rgb(var(--c-ok) / 0.15);
  transform: scale(0.9);
  opacity: 0;
  animation: confirm-flow-disk-in 240ms cubic-bezier(0.22, 1, 0.36, 1) both;
}
.confirm-flow-check {
  position: relative;
  z-index: 1;
  width: 28px;
  height: 28px;
  fill: none;
  stroke: currentColor;
  stroke-width: 2.6;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.confirm-flow-check path {
  stroke-dasharray: 28;
  stroke-dashoffset: 28;
  animation: confirm-flow-draw 420ms cubic-bezier(0.33, 0, 0.2, 1) 70ms forwards;
}
.confirm-flow-label {
  font-size: 15px;
  font-weight: 600;
  color: rgb(var(--c-txt));
  opacity: 0;
  animation: confirm-flow-rise 220ms var(--ease-out-expo) 240ms both;
}
@keyframes confirm-flow-disk-in {
  from {
    opacity: 0;
    transform: scale(0.9);
  }
  to {
    opacity: 1;
    transform: scale(1);
  }
}
@keyframes confirm-flow-draw {
  to {
    stroke-dashoffset: 0;
  }
}
@keyframes confirm-flow-rise {
  from {
    opacity: 0;
    transform: translateY(6px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
@media (prefers-reduced-motion: reduce) {
  .confirm-flow-disk,
  .confirm-flow-check path,
  .confirm-flow-label {
    animation: none;
    opacity: 1;
    transform: none;
    stroke-dashoffset: 0;
  }
}
</style>
