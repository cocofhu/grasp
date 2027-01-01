<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import EnvCredentialHelpModal, {
  type EnvCredentialHelpSection,
} from './EnvCredentialHelpModal.vue'
import { isSecretEnvKey } from '../../lib/agent/secretEnvKeys'
import {
  getRegionPolicy,
  isManagedRegionKey,
  normalizeRegions,
} from '@/plugins/api/shared/regionPolicy'
import {
  envRowErrors,
  kvToRec,
  recToKV,
  type AgentStudioDraft,
} from '../../lib/agent/agentStudioDraft'
import { MODEL_RUNTIME_ENV_KEYS } from '../../contracts/modelRouting'

const props = defineProps<{
  draft: AgentStudioDraft
  invalidJson?: string
}>()
const emit = defineEmits<{ toast: [msg: string]; invalidJson: [text?: string] }>()

const { t } = useI18n()


const envRaw = ref(false)
const list = ref<HTMLElement>()
const hasRows = computed(() => props.draft.env.some(row => !isLockedKey(row.k)))
const rowErrors = computed(() => envRowErrors(props.draft.env))
const envRawText = ref('')
const rawError = ref('')
const envHelpOpen = ref(false)
const envHelpSection = ref<EnvCredentialHelpSection>('inject')

const currentRegionPolicy = computed(() => getRegionPolicy(props.draft.acpBackend))
// The runtime lets these hand-written official vars win over the model group's site.
const SITE_OVERRIDE_KEYS: Partial<Record<string, string>> = { codebuddy: 'CODEBUDDY_INTERNET_ENVIRONMENT', trae: 'TRAECLI_HOST' }
function overridesSite(key: string, value: string): boolean {
  return !!value.trim() && key.trim() === SITE_OVERRIDE_KEYS[props.draft.acpBackend]
}
function isLockedKey(key: string): boolean {
  return isManagedRegionKey(key) || MODEL_RUNTIME_ENV_KEYS.has(key.trim())
}

function openEnvHelp(section: EnvCredentialHelpSection) {
  envHelpSection.value = section
  envHelpOpen.value = true
}

/** Secrets are owned by installation credentials; env rows with these keys are rejected on save. */
const credentialsRoute = computed(() => ({ path: '/settings/credentials' }))
const rawHasSecretEnvKey = computed(() => props.draft.env.some((e) => isSecretEnvKey(e.k)))

function storedRegion(): string {
  const policy = currentRegionPolicy.value
  if (!policy) return ''
  return props.draft.env.find((e) => e.k === policy.regionEnvKey)?.v || ''
}

async function addVariable() {
  props.draft.env.push({ k: '', v: '' })
  await nextTick()
  const inputs = list.value?.querySelectorAll<HTMLInputElement>('[data-test="env-key"]')
  inputs?.[inputs.length - 1]?.focus()
}

function updateEnvKey(i: number, value: string) {
  if (isManagedRegionKey(value)) {
    props.draft.env[i].k = ''
    emit('toast', t('pages.agentStudio.region.managedConflict'))
    return
  }
  if (MODEL_RUNTIME_ENV_KEYS.has(value.trim())) {
    props.draft.env[i].k = ''
    emit('toast', t('pages.agentStudio.cliModel.managedBy'))
    return
  }
  props.draft.env[i].k = value
}

function toggleEnvRaw() {
  envRaw.value = !envRaw.value
  if (rawError.value) emit('invalidJson')
  rawError.value = ''
  if (envRaw.value) envRawText.value = JSON.stringify(kvToRec(props.draft.env), null, 2)
}

function onEnvRaw(text: string) {
  envRawText.value = text
  try {
    const obj = JSON.parse(text)
    if (!obj || typeof obj !== 'object' || Array.isArray(obj) || Object.values(obj).some(value => typeof value !== 'string')) {
      throw new Error(t('pages.agentStudio.env.stringMap'))
    }
    const incoming = obj as Record<string, string>
    if (Object.keys(incoming).some(key => MODEL_RUNTIME_ENV_KEYS.has(key))) throw new Error(t('pages.agentStudio.cliModel.managedBy'))
    const policy = currentRegionPolicy.value
    if (policy) incoming[policy.regionEnvKey] = storedRegion()
    props.draft.env = recToKV(normalizeRegions(incoming, props.draft.acpBackend, 'preserve-special').env)
    if (rawError.value) emit('invalidJson')
    rawError.value = ''
  } catch (e: any) {
    emit('invalidJson', text)
    rawError.value = t('pages.agentStudio.env.parseError') + (e?.message || e)
  }
}

watch(
  [() => props.draft, () => props.draft.name],
  () => {
    envRaw.value = false
    rawError.value = ''
    if (props.invalidJson !== undefined) {
      envRaw.value = true
      onEnvRaw(props.invalidJson)
    }
  },
  { immediate: true },
)
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div class="toolbar-inline-row flex items-center gap-2 border-b border-line px-4">
      <span class="flex-1" />
      <AppButton
        type="button"
        size="sm"
        variant="outline"
        class="min-h-9"
        icon="help"
        data-test="env-help-inject"
        @click="openEnvHelp('inject')"
      >
        {{ t('pages.agentStudio.envHelp.link') }}
      </AppButton>
      <AppButton size="sm" class="min-h-9" :icon="envRaw ? 'layout' : 'terminal'" data-test="env-toggle-raw" @click="toggleEnvRaw">
        {{ t(rawError ? 'pages.agentStudio.discardInvalid' : envRaw ? 'pages.agentStudio.mcp.formEdit' : 'pages.agentStudio.mcp.rawJson') }}
      </AppButton>
      <AppButton v-if="!envRaw && hasRows" variant="primary" :glow="false" icon="plus" data-test="env-add" @click="addVariable">
        {{ t('pages.agentStudio.env.add') }}
      </AppButton>
    </div>

    <div v-if="envRaw" class="flex min-h-0 flex-1 flex-col">
      <p v-if="rawError" role="alert" class="break-words border-b border-err/30 bg-err/10 px-4 py-2 text-xs text-err">{{ rawError }}</p>
      <div v-if="rawHasSecretEnvKey" class="border-b border-warn/30 bg-warn/10 px-4 py-1.5 text-[11px] text-warn" data-test="env-secret-hint">
        {{ t('pages.agentStudio.env.secretCredentialsOnly') }}
        <RouterLink v-if="credentialsRoute" :to="credentialsRoute" class="ml-1 text-accent-2 underline underline-offset-[3px]" data-test="env-secret-credentials-link">{{ t('pages.agentStudio.env.goCredentials') }}</RouterLink>
      </div>
      <div class="min-h-0 flex-1"><CodeEditor :model-value="envRawText" language="json" @update:model-value="onEnvRaw" /></div>
    </div>
    <div v-else ref="list" class="scroll-area min-h-0 flex-1 space-y-2 overflow-y-auto p-4">
      <div v-if="hasRows" class="flex items-center gap-2 text-xs font-medium text-txt2">
        <span class="w-1/3">{{ t('pages.agentStudio.env.name') }}</span>
        <span>{{ t('pages.agentStudio.env.value') }}</span>
      </div>
      <button v-else type="button" data-test="env-add" class="flex min-h-28 w-full items-center justify-center gap-2 rounded-xl border border-dashed border-accent/40 bg-accent/[.03] text-sm font-medium text-accent-2 hover:bg-accent-dim focus-visible:outline-accent" @click="addVariable">
        <Icon name="plus" :size="18" />{{ t('pages.agentStudio.env.add') }}
      </button>
      <template v-for="(e, i) in draft.env" :key="i">
        <div v-if="!isLockedKey(e.k)" class="flex items-center gap-2">
          <input
            :value="e.k" placeholder="KEY" data-test="env-key" class="env-input w-1/3" autocomplete="off" spellcheck="false"
            :aria-label="t('pages.agentStudio.env.name')" :aria-invalid="rowErrors.has(i)" @input="updateEnvKey(i, ($event.target as HTMLInputElement).value)"
          />
          <input
            v-model="e.v" placeholder="value" class="env-input flex-1" autocomplete="off" spellcheck="false"
            :type="isSecretEnvKey(e.k) ? 'password' : 'text'" :aria-label="t('pages.agentStudio.env.value')"
          />
          <button
            type="button" class="grid size-9 shrink-0 place-items-center rounded-md text-txt3 hover:bg-err/10 hover:text-err focus-visible:outline-accent"
            :aria-label="t('pages.agentStudio.env.remove', { name: e.k || i + 1 })" @click="draft.env.splice(i, 1)"
          ><Icon name="trash" :size="16" /></button>
        </div>
        <p v-if="isSecretEnvKey(e.k)" class="pl-1 text-[11px] text-warn" data-test="env-secret-hint">
          {{ t('pages.agentStudio.env.secretCredentialsOnly') }}
          <RouterLink v-if="credentialsRoute" :to="credentialsRoute" class="ml-1 text-accent-2 underline underline-offset-[3px]" data-test="env-secret-credentials-link">{{ t('pages.agentStudio.env.goCredentials') }}</RouterLink>
        </p>
        <p v-else-if="rowErrors.has(i)" role="alert" class="text-xs text-err">{{ t(rowErrors.get(i)!) }}</p>
        <p v-if="overridesSite(e.k, e.v)" class="pl-1 text-[11px] text-warn" data-test="env-site-override-hint">{{ t('pages.agentStudio.region.officialOverride', { key: e.k.trim() }) }}</p>
      </template>
      <div v-if="currentRegionPolicy" class="border-t border-line/60 py-4">
        <div class="mb-2 text-[11px] text-txt3">{{ t('pages.agentStudio.region.managedByAcp') }}</div>
        <div class="flex items-center gap-1.5">
          <input :value="currentRegionPolicy.regionEnvKey" readonly :aria-label="t('pages.agentStudio.region.managedKey')" class="w-1/3 min-w-0 rounded border border-line bg-elevated px-2 py-1.5 font-mono text-[12px] text-txt3" />
          <input :value="storedRegion()" readonly :aria-label="t('pages.agentStudio.region.managedValue')" class="min-w-0 flex-1 rounded border border-line bg-elevated px-2 py-1.5 font-mono text-[12px] text-txt3" />
        </div>
      </div>
    </div>

    <EnvCredentialHelpModal
      :open="envHelpOpen"
      :section="envHelpSection"
      :backend="draft.acpBackend || 'cursor'"
      @close="envHelpOpen = false"
    />
  </div>
</template>

<style scoped>
.env-input {
  @apply min-h-9 min-w-0 rounded-lg border border-line bg-surface px-2.5 py-2 font-mono text-[13px] text-txt outline-none focus:border-accent focus:ring-2 focus:ring-accent/10;
}
.env-input[aria-invalid="true"] { @apply border-err; }
@container studio (max-width: 490px) {
  .toolbar-inline-row { flex-wrap: wrap; }
  [data-test="env-add"] { width: 100%; }
}
</style>
