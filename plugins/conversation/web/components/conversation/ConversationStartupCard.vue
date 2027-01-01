<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BootChecklist from './BootChecklist.vue'
import { fmtBootSec } from '../../lib/conversation/bootRecord'
import { isConversationSandboxPulling, conversationBootPhase, conversationBootStepStates } from '../../lib/conversation/conversationBoot'
import { serverNow } from '@/plugins/api/transport/httpCore'
import type { Conversation } from '@/plugins/api/transport/apiTypes'

/** Boot progress of a session's sandbox, in the sandbox boot checklist's look. */
const props = defineProps<{ session: Conversation; hasMessage?: boolean }>()
const { t } = useI18n()

// Polls can briefly lose the live container status; never step backwards
// within one sandbox.
const phase = ref(0)
watch(
  () => [props.session.sandbox?.id ?? props.session.sandboxId ?? 0, conversationBootPhase(props.session)] as const,
  ([id, derived], prev) => {
    phase.value = prev && prev[0] === id ? Math.max(phase.value, derived) : derived
  },
  { immediate: true },
)

const pulling = computed(() => phase.value === 0 && isConversationSandboxPulling(props.session))
const steps = computed(() =>
  conversationBootStepStates(phase.value).map((s) => ({ ...s, label: t(`pages.clarifyBootLoader.checklist.${s.id}`) })),
)
const context = computed(() => {
  if (phase.value >= 2) return t('pages.clarifyBootLoader.stepAcp.title')
  return pulling.value ? t('pages.clarifyBootLoader.stepPulling.title') : t('pages.clarifyBootLoader.stepSandbox.title')
})
const hint = computed(() => {
  if (props.hasMessage) return pulling.value ? t('pages.conversation.startup.pullDuration') : ''
  return t(pulling.value ? 'pages.conversation.startup.hintPulling' : 'pages.conversation.startup.hint')
})

// Elapsed since the sandbox row was created, on the server clock (serverNow).
const nowMs = ref(serverNow())
let tick: ReturnType<typeof setInterval> | undefined
const elapsed = computed(() => {
  const start = Date.parse(props.session.sandbox?.createdAt || '')
  if (!Number.isFinite(start) || start <= 0) return ''
  const sec = Math.floor((nowMs.value - start) / 1000)
  return sec >= 0 ? fmtBootSec(sec) : ''
})
onMounted(() => {
  tick = setInterval(() => { nowMs.value = serverNow() }, 1000)
})
onBeforeUnmount(() => tick && clearInterval(tick))
</script>

<template>
  <BootChecklist
    data-testid="conversation-startup-card"
    :data-phase="phase"
    testid-prefix="conversation-startup"
    :title="t('pages.clarifyBootLoader.checklist.title')"
    :steps="steps"
    :initially-collapsed="hasMessage"
    :context="context"
    :elapsed="elapsed"
    :hint="hint"
  />
</template>
