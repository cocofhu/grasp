<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import SoloAgentSelect from '@/components/solo/SoloAgentSelect.vue'
import SoloModelSelect from '@/components/solo/SoloModelSelect.vue'
import { api } from '@/lib/api/api'
import type { SoloSession } from '@/lib/api/apiTypes'
import type { Folder, HandoffInput, Proposal, Space } from '@/lib/api/clients/foldersClient'
import { newClientMessageId } from '@/lib/chat/clientMessageId'
import type { SoloTurn } from '@/lib/solo/acpTurn'
import { composeInto } from '@/lib/solo/sessionDrafts'
import { soloErrorText } from '@/lib/solo/soloErrors'
import { spacePath, useFolders } from '@/lib/solo/useFolders'
import { useSoloLauncher } from '@/lib/solo/useSoloLauncher'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import SpaceFields from './SpaceFields.vue'
import SpaceRetry from './SpaceRetry.vue'

const { session, proposal, folder, current, turns, canSummarize, requestSummary } = defineProps<{
  session: SoloSession
  proposal?: Proposal
  folder: Folder
  current: Space
  turns: SoloTurn[]
  canSummarize: boolean
  requestSummary: (text: string) => Promise<boolean>
}>()
const emit = defineEmits<{ close: [] }>()
const { t, te, locale } = useI18n()
const router = useRouter()
const tree = useFolders()
const sessions = useSoloSessions()
const launcher = useSoloLauncher(false)
const { agents, agentName, agent, initialModelId, modelChoices, serviceTier, reasoningEffort, loading } = launcher
const directoryOnly = proposal?.kind === 'workspace_create'
const fields = ref<InstanceType<typeof SpaceFields>>()
const selected = ref(proposal?.workspace ? '' : proposal?.spaceId || current.id)
const prompt = ref(proposal?.prompt || '')
const error = ref('')
const busy = ref(false)
const requestId = newClientMessageId()
const pending = ref(proposal)
const partialId = ref((proposal?.workspace && proposal.spaceId) || '')
const locked = computed(() => !!partialId.value || pending.value?.claimed)
const partial = computed(() => folder.spaces.find((row) => row.id === partialId.value))
const eligible = computed(() => {
  if (!directoryOnly && loading.value) return false
  if (!locked.value && !directoryOnly && !launcher.canStart.value) return false
  if (partialId.value) return !!partial.value?.ready
  if (locked.value) return true
  return selected.value ? folder.spaces.some((row) => row.ready && row.id === selected.value) : fields.value?.valid
})
const preparing = ref(false)
const summary = ref('')
const instruction = ref(t('folders.preparePrompt'))
const showInstruction = ref(false)
let active = true
onBeforeUnmount(() => {
  active = false
})
onMounted(async () => {
  if (directoryOnly) return
  await launcher.load()
  if (proposal?.agentName)
    agentName.value = agents.value.some((row) => row.name === proposal.agentName) ? proposal.agentName : ''
  else agentName.value = agents.value.find((row) => row.name !== session.agentName)?.name || session.agentName
  if (agentName.value === session.agentName) await launcher.preselect(session)
})

// The source conversation shows an ordinary, user-approved request. Only
// the immediately following, completed reply can become an editable draft.
let sent = ''
let previous = new Set<string>()
async function summarize() {
  if (preparing.value || !canSummarize || !instruction.value.trim()) return
  sent = instruction.value
  previous = new Set(turns.map((row) => row.id))
  preparing.value = true
  if (!(await requestSummary(sent))) {
    preparing.value = false
    error.value = t('folders.unknown')
  }
}
watch(
  () => {
    if (!preparing.value) return
    const index = turns
      .map((row) => row.role === 'user' && !previous.has(row.id) && row.text === sent)
      .lastIndexOf(true)
    const answer = index >= 0 && turns[index + 1]
    if (answer && answer.role === 'agent' && !answer.streaming) return answer.text
  },
  (reply) => {
    if (reply === undefined) return
    preparing.value = showInstruction.value = false
    if (prompt.value) summary.value = reply
    else prompt.value = reply
  },
)

async function confirm() {
  if (busy.value || !eligible.value) return
  error.value = launcher.error.value = ''
  const settings = directoryOnly || locked.value ? {} : launcher.prepare()
  if (!settings) return
  const input: HandoffInput = locked.value
    ? {}
    : {
        ...(directoryOnly ? {} : { ...settings, prompt: prompt.value }),
        ...(partialId.value ? {} : selected.value ? { spaceId: selected.value } : { workspace: fields.value!.input }),
      }
  busy.value = true
  try {
    // Creating a proposal has no side effects. Keep it if confirmation
    // times out so that retries address the exact same operation.
    const row =
      pending.value ??
      (await api.proposeHandoff(session.id, {
        requestId,
        agentName: input.agentName,
        spaceId: input.spaceId,
        workspace: input.workspace,
        prompt: input.prompt,
      }))
    if (!active) return
    pending.value = row
    const result = row.state === 'accepted' ? row : await api.confirmProposal(row, input)
    if (!active) return
    if (result.spaceId) {
      await tree.refresh()
      if (!active) return
      tree.reveal(result.spaceId)
    }
    if (result.state === 'pending' && result.spaceId) {
      prompt.value = result.prompt || ''
      pending.value = result
      partialId.value = result.spaceId
      return
    }
    if (result.state !== 'accepted') throw new Error(t('folders.inactiveProposal'))
    if (result.targetSessionId) {
      composeInto(result.targetSessionId, result.prompt ?? prompt.value)
      void sessions.refresh()
      emit('close')
      void router.push('/solo/' + result.targetSessionId)
    } else if (directoryOnly && result.spaceId) {
      tree.manager.value = { kind: 'inspect', folderId: folder.id, spaceId: result.spaceId }
      emit('close')
    } else throw new Error(t('folders.requestFailed'))
  } catch (e) {
    error.value = soloErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AppModal
    open
    :width="530"
    :title="t(directoryOnly ? 'folders.newChild' : 'folders.handoff')"
    trap-focus
    close-on-esc
    @close="!busy && emit('close')"
  >
    <fieldset :disabled="busy" class="min-w-0 space-y-4 text-[13px] text-txt2" data-testid="handoff">
      <p v-if="proposal?.fromAgent" class="rounded-lg bg-accent/5 px-3 py-2 text-accent-2">
        {{ t('folders.proposal') }} · {{ session.agentName }}
      </p>
      <template v-if="!directoryOnly">
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div class="min-w-0">
            <span class="label">{{ t('folders.receiver') }}</span>
            <SoloAgentSelect
              v-model="agentName"
              class="!max-w-none"
              :disabled="!!locked"
              :agents="agents"
              :loading="loading"
              :invalid="!loading && !agent"
            />
          </div>
          <div class="min-w-0">
            <span class="label">{{ t('pages.solo.modelSelect.label') }}</span>
            <SoloModelSelect
              v-model="initialModelId"
              v-model:reasoning-effort="reasoningEffort"
              v-model:service-tier="serviceTier"
              class="!max-w-none"
              :models="modelChoices"
              :disabled="busy || !!locked"
            />
          </div>
        </div>
        <p class="break-words text-xs text-txt3">
          {{ t('folders.tools') }} · {{ agent?.capabilities?.tools?.join(', ') || t('folders.none') }}
        </p>
      </template>
      <template v-if="partialId">
        <SpaceRetry v-if="partial && !partial.ready" :space="partial" @busy="busy = $event" />
        <p v-else-if="partial">{{ t('folders.ready') }} · {{ spacePath(folder, partial) }}</p>
        <AppButton v-else size="sm" @click="tree.refresh()">{{ t('folders.recheck') }}</AppButton>
      </template>
      <template v-else>
        <label v-if="!directoryOnly" class="block">
          <span class="label">{{ t('folders.location') }}</span>
          <select v-model="selected" class="input w-full" :disabled="!!locked" data-testid="handoff-target">
            <option :value="current.id">{{ t('folders.current') }} · {{ spacePath(folder, current) }}</option>
            <option
              v-for="item in folder.spaces.filter((row) => row.id !== current.id && row.ready)"
              :key="item.id"
              :value="item.id"
            >
              {{ spacePath(folder, item) }}
            </option>
            <option value="">{{ t('folders.newChild') }}…</option>
          </select>
          <span class="mt-1 block text-xs text-txt3">{{
            t(
              selected === current.id
                ? 'folders.sharedHint'
                : selected
                  ? 'folders.existingHint'
                  : 'folders.newSpaceHint',
            )
          }}</span>
        </label>
        <p v-else>{{ t('folders.parent') }} · {{ spacePath(folder, current) }}</p>
        <SpaceFields v-if="!selected" ref="fields" :inert="!!locked" :parent="current" :initial="proposal?.workspace" />
      </template>
      <p v-if="directoryOnly" class="text-xs text-txt3">{{ t('folders.reviewOnly') }}</p>
      <div v-else class="space-y-2">
        <div class="flex items-center justify-between">
          <label for="handoff-notes" class="font-medium text-txt">{{ t('folders.notes') }}</label>
          <button
            v-if="!locked && !preparing && canSummarize"
            class="text-accent-2"
            type="button"
            @click="showInstruction = !showInstruction"
          >
            {{ t('folders.prepare', { agent: session.agentName }) }}
          </button>
          <span v-else-if="preparing">{{ t('folders.preparing') }}</span>
        </div>
        <div v-if="showInstruction && !preparing" class="space-y-2 rounded-xl border border-line p-3">
          <label for="handoff-instruction" class="text-xs">{{ t('folders.prepareInfo') }}</label>
          <textarea id="handoff-instruction" v-model="instruction" class="input w-full resize-y" rows="3" />
          <AppButton size="sm" :disabled="!canSummarize || !instruction.trim()" @click="summarize">{{
            t('folders.sendRequest')
          }}</AppButton>
        </div>
        <div v-if="summary" class="rounded-xl border border-line p-3">
          <p class="whitespace-pre-wrap break-words">{{ summary }}</p>
          <button
            class="text-accent-2"
            @click="prompt = summary; summary = ''"
          >
            {{ t('folders.draftAction') }}
          </button>
        </div>
        <textarea
          id="handoff-notes"
          :readonly="!!locked"
          v-model="prompt"
          rows="5"
          class="input w-full resize-y"
          :placeholder="t('folders.notesHint')"
        />
        <p class="text-xs text-txt3">{{ t('folders.draftHint') }}</p>
      </div>
      <p v-if="error || launcher.error.value" role="alert" class="text-err">{{ error || launcher.error.value }}</p>
    </fieldset>
    <template #footer>
      <AppButton variant="ghost" :disabled="busy" @click="emit('close')">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton
        variant="primary"
        data-testid="handoff-confirm"
        :loading="busy"
        :disabled="!eligible || preparing"
        @click="confirm"
        >{{ t(directoryOnly ? 'folders.create' : 'folders.openDraft') }}</AppButton
      >
    </template>
  </AppModal>
</template>
