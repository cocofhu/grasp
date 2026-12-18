<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppModal from '@/components/ui/AppModal.vue'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import { api } from '@/lib/api/api'
import type { SoloSession } from '@/lib/api/apiTypes'
import type { Proposal } from '@/lib/api/clients/foldersClient'
import type { SoloTurn } from '@/lib/solo/acpTurn'
import { soloErrorText } from '@/lib/solo/soloErrors'
import { composeInto } from '@/lib/solo/sessionDrafts'
import { useFolders } from '@/lib/solo/useFolders'
import { useToast } from '@/lib/composables/useToast'
import OptionsMenu from './OptionsMenu.vue'
import HandoffDialog from './HandoffDialog.vue'

const { session, turns, canSummarize, requestSummary } = defineProps<{
  session: SoloSession
  turns: SoloTurn[]
  canSummarize: boolean
  requestSummary: (text: string) => Promise<boolean>
}>()
const emit = defineEmits<{ close: []; remove: []; recover: [text: string] }>()
const { t, te, locale } = useI18n()
const router = useRouter()
const toast = useToast()
const { folders, manager } = useFolders()
const folder = computed(() => folders.value.find((row) => row.id === session.folderId))
const current = computed(() => folder.value?.spaces.find((row) => row.id === session.spaceId))
const pending = ref<Proposal[]>([])
const handoff = ref('')
watch(
  () => session?.sourceSessionId,
  async (source, _, cleanup) => {
    handoff.value = ''
    if (!source || turns.length) return
    const request = new AbortController()
    cleanup(() => request.abort())
    try {
      const rows = await api.listProposals(source, request.signal)
      if (!request.signal.aborted)
        handoff.value = rows.find((row) => row.state === 'accepted' && row.targetSessionId === session.id)?.prompt || ''
    } catch {
      // A removed source must not block the destination chat.
    }
  },
  { immediate: true },
)
const selected = ref<Proposal>()
const open = ref(false)
const returning = ref(false)
const conclusion = ref('')
const rejecting = ref(false)
const closed = computed(() => session.status === 'closed' || session.status === 'error')
let controller: AbortController | undefined
async function poll() {
  if (!session?.folderId || closed.value) return
  controller?.abort()
  const next = new AbortController()
  controller = next
  try {
    const rows = await api.listProposals(session.id, next.signal)
    if (next.signal.aborted) return
    const waiting = (rows || []).filter((row) => row.state === 'pending')
    const combined = new Set(waiting.map((row) => row.workspaceProposalId).filter(Boolean))
    pending.value = waiting.filter((row) => !combined.has(row.id))
  } catch {
    // Keep the last known proposals on transient network errors.
  }
}
watch(
  () => session?.busy,
  (busy, _, cleanup) => {
    void poll()
    if (!busy) return
    const timer = window.setInterval(poll, 5000)
    cleanup(() => window.clearInterval(timer))
  },
  { immediate: true },
)
onBeforeUnmount(() => controller?.abort())
function review(row?: Proposal) {
  selected.value = row
  open.value = true
}
function dismiss() {
  open.value = false
  void poll()
}
async function reject(row: Proposal) {
  if (rejecting.value) return
  rejecting.value = true
  try {
    await api.cancelProposal(row)
    pending.value = pending.value.filter((other) => other.id !== row.id)
  } catch (cause) {
    toast.show(soloErrorText(cause, t, te, locale.value))
  } finally {
    rejecting.value = false
    void poll()
  }
}
function workspace(kind: 'inspect' | 'child') {
  if (current.value) manager.value = { kind, folderId: current.value.folderId, spaceId: current.value.id }
}
function beginReturn() {
  conclusion.value = window.getSelection()?.toString() || ''
  returning.value = true
}
function takeBack() {
  if (!session.sourceSessionId || !conclusion.value.trim()) return
  composeInto(session.sourceSessionId, conclusion.value)
  returning.value = false
  void router.push('/solo/' + session.sourceSessionId)
}
</script>

<template>
  <template v-if="pending.length && current && !closed">
    <button
      type="button"
      class="rounded-lg bg-accent/10 px-2 py-1 text-xs font-medium text-accent-2"
      data-testid="proposal-review"
      @click="review(pending[0])"
    >
      {{ t('folders.proposal') }} · {{ pending.length }}
    </button>
  </template>
  <OptionsMenu v-slot="{ close }" test-id="conversation-options" :label="t('folders.more')">
    <template v-if="current">
      <button
        v-if="!closed"
        data-picker-opt
        data-testid="manual-handoff"
        @click="close(false); review()"
      >
        <Icon name="users" :size="16" />{{ t('folders.handoff') }}
      </button>
      <button
        v-if="handoff && !turns.length && !closed"
        data-picker-opt
        data-testid="handoff-recover"
        @click="close(false); emit('recover', handoff)"
      >
        <Icon name="edit" :size="16" />{{ t('folders.recover') }}
      </button>
      <button
        v-if="session.sourceSessionId"
        data-picker-opt
        data-testid="handoff-return"
        @click="close(false); beginReturn()"
      >
        <Icon name="arrow-left" :size="16" />{{ t('folders.return') }}
      </button>
      <button
        data-picker-opt
        @click="close(false); workspace('child')"
      >
        <Icon name="plus" :size="16" />{{ t('folders.newChild') }}
      </button>
      <button
        data-picker-opt
        @click="close(false); workspace('inspect')"
      >
        <Icon name="git" :size="16" />{{ t('folders.inspect') }}
      </button>
    </template>
    <template v-for="row in pending" :key="row.id">
      <button
        data-picker-opt
        @click="close(false); review(row)"
      >
        <Icon name="sparkles" :size="16" />{{ t('folders.accept') }} · {{ row.agentName || row.workspace?.name }}
      </button>
      <button
        data-picker-opt
        :disabled="rejecting"
        @click="close(false); reject(row)"
      >
        {{ t('folders.reject') }} · {{ row.agentName || row.workspace?.name }}
      </button>
    </template>
    <button
      v-if="closed"
      data-picker-opt
      @click="close(false); emit('remove')"
    >
      <Icon name="trash" :size="16" />{{ t('pages.solo.delete.title') }}
    </button>
    <button
      v-else
      data-picker-opt
      @click="close(false); emit('close')"
    >
      <Icon name="history" :size="16" />{{ t('pages.solo.close.title') }}
    </button>
  </OptionsMenu>
  <HandoffDialog
    v-if="open && folder && current"
    :current="current"
    :folder="folder"
    :session="session"
    :proposal="selected"
    :turns="turns"
    :can-summarize="canSummarize"
    :request-summary="requestSummary"
    @close="dismiss"
  />
  <AppModal :open="returning" :title="t('folders.return')" :width="510" close-on-esc @close="returning = false">
    <p class="mb-3 text-[13px] text-txt2">{{ t('folders.returnHint') }}</p>
    <textarea
      v-model="conclusion"
      rows="7"
      class="input w-full"
      :aria-label="t('folders.return')"
      :placeholder="t('folders.selectText')"
    />
    <template #footer>
      <AppButton variant="ghost" @click="returning = false">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="primary" :disabled="!conclusion.trim()" @click="takeBack">{{
        t('folders.returnAction')
      }}</AppButton>
    </template>
  </AppModal>
</template>
