<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import type { CodexDeviceLoginPoll } from '@/lib/api/api'
import { CODEX_DEVICE_URL, useCodexDeviceLogin, type CodexDeviceLoginState } from '@/lib/workspace/useCodexDeviceLogin'

const props = withDefaults(defineProps<{
  /** Alias for a new credential; ignored when credentialId is set. */
  name?: string
  /** Existing Codex login credential that receives the new login. */
  credentialId?: string
  autoStart?: boolean
  /** Runs before requesting a code; return false to stay idle. */
  validate?: () => boolean
}>(), { name: '', credentialId: '', autoStart: false, validate: undefined })
const emit = defineEmits<{ success: [result: CodexDeviceLoginPoll]; state: [state: CodexDeviceLoginState]; aliasTaken: [alias: string]; paste: [] }>()
const { t } = useI18n()
const K = 'pages.workspace.credentials.codexDevice'

const login = useCodexDeviceLogin({ onSuccess: (result) => emit('success', result) })
const card = ref<HTMLElement | null>(null)
const copyState = ref<'idle' | 'copied' | 'failed'>('idle')
let copiedTimer: ReturnType<typeof setTimeout> | undefined
let focusPending = false

watch(login.state, async (state) => {
  const active = document.activeElement
  const ownsFocus = !!card.value?.contains(active)
  if (state === 'starting') focusPending = ownsFocus
  const restoreFocus = ownsFocus || (focusPending && active === document.body) || (props.autoStart && state === 'waiting')
  emit('state', state)
  if (!restoreFocus || state === 'starting') return
  await nextTick()
  // Keep keyboard users in the card when its focused button is replaced.
  card.value?.querySelector<HTMLElement>(state === 'success' ? '[data-testid="codex-device-success"]' : 'button:not(:disabled)')?.focus({ preventScroll: true })
  focusPending = false
}, { immediate: true })
watch(login.failure, (failure) => { if (failure?.code === 'alias_taken') emit('aliasTaken', failure.alias || props.name) })
watch(login.userCode, () => {
  if (copiedTimer !== undefined) clearTimeout(copiedTimer)
  copyState.value = 'idle'
})

const codeChars = computed(() => login.userCode.value.split(''))
const verifyUrl = computed(() => /^https:\/\/auth\.openai\.com\//.test(login.verificationUri.value) ? login.verificationUri.value : CODEX_DEVICE_URL)
const remainingText = computed(() => {
  const seconds = login.remainingSeconds.value
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
})
const email = computed(() => login.result.value?.email || '')
const savedName = computed(() => login.result.value?.credential?.name || props.name)
const failureText = computed(() => {
  switch (login.state.value) {
    case 'expired': return t(`${K}.expired`)
    case 'denied': return t(`${K}.denied`)
    case 'not_enabled': return t(`${K}.notEnabled`)
  }
  const failure = login.failure.value
  if (!failure) return t(`${K}.errors.unknown`)
  const known = ['alias_taken', 'credential_unavailable', 'session_not_found', 'device_login_disabled', 'invalid_target', 'upstream_error', 'exchange_failed', 'invalid_response']
  return known.includes(failure.code) ? t(`${K}.errors.${failure.code}`, { alias: failure.alias || props.name }) : failure.message || t(`${K}.errors.unknown`)
})
const badge = computed(() => {
  switch (login.state.value) {
    case 'waiting': return { tone: 'info', label: t(`${K}.badgeWaiting`), lamp: true }
    case 'success': return { tone: 'ok', label: t(`${K}.badgeSuccess`), lamp: false }
    case 'expired': return { tone: 'err', label: t(`${K}.badgeExpired`), lamp: false }
    case 'denied': return { tone: 'err', label: t(`${K}.badgeDenied`), lamp: false }
    case 'not_enabled':
    case 'error': return { tone: 'err', label: t(`${K}.badgeError`), lamp: false }
    default: return null
  }
})

async function start() {
  if (login.busy.value) return
  if (props.validate && !props.validate()) return
  const failure = await login.start({ name: props.name, credentialId: props.credentialId })
  // An alias conflict found before contacting OpenAI belongs to the alias field.
  if (failure?.code === 'alias_taken') login.cancel()
}

async function copyCode() {
  try {
    await navigator.clipboard.writeText(login.userCode.value)
    copyState.value = 'copied'
  } catch {
    copyState.value = 'failed'
  }
  if (copiedTimer !== undefined) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => { copyState.value = 'idle' }, 2000)
}

onMounted(() => { if (props.autoStart) void start() })
onUnmounted(() => { if (copiedTimer !== undefined) clearTimeout(copiedTimer) })
defineExpose({ start, cancel: login.cancel, state: login.state })
</script>

<template>
  <section ref="card" class="cx-device" :data-state="login.state.value" data-testid="codex-device-card">
    <header class="cx-device__head">
      <Icon name="terminal" :size="14" :interactive="false" />
      <span class="min-w-0 flex-1">{{ t(login.state.value === 'success' ? `${K}.accountTitle` : `${K}.cardTitle`) }}</span>
      <span v-if="badge" class="cx-device__badge" :class="`is-${badge.tone}`" data-testid="codex-device-badge" role="status">
        <span v-if="badge.lamp" class="cx-device__lamp" aria-hidden="true"><i /></span>{{ badge.label }}
      </span>
    </header>

    <div v-if="login.state.value === 'idle' || login.state.value === 'starting'" class="cx-device__body">
      <p class="cx-device__msg">{{ t(`${K}.idleHint`) }}</p>
      <AppButton type="button" variant="primary" :glow="false" :loading="login.state.value === 'starting'" data-testid="codex-device-start" @click="start">
        {{ t(`${K}.getCode`) }}
      </AppButton>
    </div>

    <div v-else-if="login.state.value === 'waiting'" class="cx-device__body">
      <ol class="cx-device__steps">
        <li>{{ t(`${K}.step1`) }}</li>
        <li>{{ t(`${K}.step2`) }}</li>
      </ol>
      <div class="cx-device__code" role="img" :aria-label="t(`${K}.codeLabel`, { code: login.userCode.value })" data-testid="codex-device-code">
        <template v-for="(char, index) in codeChars" :key="index">
          <b v-if="char === '-'" aria-hidden="true" />
          <span v-else aria-hidden="true">{{ char }}</span>
        </template>
      </div>
      <div class="cx-device__actions">
        <AppButton type="button" :icon="copyState === 'copied' ? 'check' : 'copy'" data-testid="codex-device-copy" @click="copyCode">
          {{ t(copyState === 'copied' ? `${K}.copied` : copyState === 'failed' ? `${K}.copyFailed` : `${K}.copyCode`) }}
        </AppButton>
        <a v-hover-ink class="cx-device__open ui-pressable" :href="verifyUrl" target="_blank" rel="noopener noreferrer" :title="verifyUrl" data-testid="codex-device-open">
          {{ t(`${K}.openPage`) }}
          <svg viewBox="0 0 24 24" aria-hidden="true"><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M7 17 17 7M8 7h9v9" /></svg>
        </a>
      </div>
      <span class="sr-only" role="status">{{ copyState === 'copied' ? t(`${K}.copied`) : copyState === 'failed' ? t(`${K}.copyFailed`) : '' }}</span>
      <div class="cx-device__timer">
        <div class="cx-device__bar" aria-hidden="true"><i :style="{ transform: `scaleX(${login.progress.value})` }" /></div>
        <div class="cx-device__timer-row">
          <span>{{ t(`${K}.autoSave`) }}</span>
          <span :aria-label="t(`${K}.remaining`, { time: remainingText })" data-testid="codex-device-remaining">{{ remainingText }}</span>
        </div>
      </div>
    </div>

    <div v-else-if="login.state.value === 'success'" class="cx-device__body" tabindex="-1" data-testid="codex-device-success">
      <div class="cx-device__account">
        <span class="cx-device__avatar" aria-hidden="true">{{ (email || savedName || 'C').slice(0, 1).toUpperCase() }}</span>
        <div class="min-w-0">
          <div v-if="email" class="cx-device__email" data-testid="codex-device-email">{{ email }}</div>
          <div class="cx-device__saved">{{ t(login.result.value?.updated ? `${K}.updatedAs` : `${K}.savedAs`, { name: savedName }) }}</div>
        </div>
      </div>
    </div>

    <div v-else class="cx-device__body" data-testid="codex-device-failed">
      <p class="cx-device__msg" role="alert">{{ failureText }}</p>
      <div class="cx-device__actions">
        <AppButton type="button" variant="primary" :glow="false" data-testid="codex-device-retry" @click="start">{{ t(`${K}.retry`) }}</AppButton>
        <AppButton type="button" variant="ghost" data-testid="codex-device-paste" @click="emit('paste')">{{ t(`${K}.tabPaste`) }}</AppButton>
      </div>
    </div>

    <footer v-if="login.state.value !== 'success'" class="cx-device__foot">{{ t(`${K}.footer`) }}</footer>
  </section>
</template>

<style scoped>
.cx-device { min-width: 0; overflow: hidden; border: 1px solid rgb(var(--c-line)); border-radius: var(--radius-card); background: rgb(var(--c-surface)); }
.cx-device__head { display: flex; align-items: center; gap: 8px; padding: 10px 14px; border-bottom: 1px solid rgb(var(--c-line)); color: rgb(var(--c-txt2)); font-size: var(--font-size-body-sm); font-weight: 500; }
.cx-device__head > :deep(svg) { flex: none; }
.cx-device__badge {
  --ink: var(--c-txt3);
  display: inline-flex; height: 24px; align-items: center; gap: 6px; margin-left: auto; padding: 0 9px;
  border: 1px solid rgb(var(--ink) / .23); border-radius: var(--radius-pill); background: rgb(var(--ink) / .08);
  color: rgb(var(--ink)); font-size: var(--font-size-control); font-weight: 400; white-space: nowrap;
}
.cx-device__badge.is-info { --ink: var(--c-info); }
.cx-device__badge.is-ok { --ink: var(--c-ok); }
.cx-device__badge.is-err { --ink: var(--c-err); }
.cx-device__lamp { display: grid; width: 12px; height: 12px; place-items: center; }
.cx-device__lamp i { width: 5px; height: 5px; border-radius: 50%; background: currentColor; animation: cx-device-breathe 1.6s ease-in-out infinite; }
@keyframes cx-device-breathe { 50% { opacity: .45; box-shadow: 0 0 0 3px rgb(var(--ink) / .12); } }
.cx-device__body { display: grid; justify-items: center; gap: 14px; padding: 18px 14px 14px; }
.cx-device__msg { max-width: 360px; margin: 0; color: rgb(var(--c-txt3)); font-size: var(--font-size-body-sm); line-height: var(--line-height-ratio-1-6); text-align: center; }
.cx-device__steps { max-width: 360px; margin: 0; padding-left: 18px; color: rgb(var(--c-txt3)); font-size: var(--font-size-control); line-height: var(--line-height-ratio-1-6); }
.cx-device__code { display: flex; width: 100%; min-width: 0; align-items: center; justify-content: center; gap: clamp(2px, 1.4vw, 6px); }
.cx-device__code span {
  display: grid; min-width: 0; height: 42px; flex: 0 1 34px; place-items: center;
  border: 1px solid rgb(var(--c-line)); border-radius: var(--radius-control); background: rgb(var(--c-base));
  color: rgb(var(--c-txt)); font-family: "JetBrains Mono", ui-monospace, SFMono-Regular, monospace; font-size: var(--font-size-20); font-weight: 600; line-height: var(--line-height-single);
}
.cx-device__code b { width: 8px; height: 2px; flex: none; margin: 0 2px; border-radius: var(--radius-2); background: rgb(var(--c-line-strong)); }
.cx-device__actions { display: flex; width: 100%; flex-wrap: wrap; justify-content: center; gap: 8px; }
.cx-device__open {
  --hover-ink-color: rgb(var(--c-accent-hover));
  display: inline-flex; height: 36px; align-items: center; justify-content: center; gap: 6px; padding: 0 14px;
  border-radius: var(--radius-control); background: rgb(var(--c-accent)); color: rgb(var(--c-white));
  font-size: var(--font-size-14); font-weight: 500; line-height: var(--line-height-single); white-space: nowrap; text-decoration: none;
}
.cx-device__open > svg { width: 14px; height: 14px; flex: none; }
.cx-device__open:focus-visible { outline: 2px solid rgb(var(--c-accent) / .4); outline-offset: 2px; }
.cx-device__timer { display: grid; width: 100%; gap: 6px; }
.cx-device__bar { height: 3px; overflow: hidden; border-radius: var(--radius-pill); background: rgb(var(--c-elevated)); }
.cx-device__bar i { display: block; height: 100%; border-radius: var(--radius-pill); background: rgb(var(--c-accent-2)); transform-origin: left; transition: transform 1s linear; }
.cx-device__timer-row { display: flex; justify-content: space-between; gap: 12px; color: rgb(var(--c-txt3)); font-size: var(--font-size-control); font-variant-numeric: tabular-nums; }
.cx-device__account { display: flex; align-items: center; gap: 10px; }
.cx-device__avatar { display: grid; width: 36px; height: 36px; flex: none; place-items: center; border-radius: 50%; background: rgb(var(--c-accent-dim)); color: rgb(var(--c-accent-2)); font-weight: 600; }
.cx-device__email { color: rgb(var(--c-txt)); font-size: var(--font-size-14); font-weight: 600; overflow-wrap: anywhere; }
.cx-device__saved { color: rgb(var(--c-txt3)); font-size: var(--font-size-control); overflow-wrap: anywhere; }
.cx-device__foot { padding: 10px 14px; border-top: 1px solid rgb(var(--c-line)); background: rgb(var(--c-base)); color: rgb(var(--c-txt3)); font-size: var(--font-size-control); line-height: var(--line-height-normal); }
@media (prefers-reduced-motion: reduce) {
  .cx-device__lamp i { animation: none; }
  .cx-device__bar i { transition: none; }
}
</style>
