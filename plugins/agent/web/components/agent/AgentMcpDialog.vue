<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import SlidingTabs from '@/components/ui/SlidingTabs.vue'
import { MCP_PRESET_LABEL_KEYS, MCP_PRESET_VISUALS, type MCPPreset } from '../../lib/agent/mcpPresets'
import Icon from '@/components/ui/Icon.vue'
import { apiMcpToDraft, isPlatformPresetName, mcpArguments, pastedMcpServer, type DraftMCP, type KV } from '../../lib/agent/agentStudioDraft'

const props = defineProps<{
  service?: DraftMCP
  taken: string[]
  desktop?: boolean
  presets: MCPPreset[]
  saving?: boolean
  saveError?: string
}>()
const emit = defineEmits<{ close: []; preset: [preset: MCPPreset]; apply: [service: DraftMCP]; remove: [] }>()
const { t } = useI18n()

// Choose the initial view once. A late preset response must not interrupt typing.
const quick = ref(!props.service && props.presets.some(p => !props.taken.includes(p.server.name)))
const choices = computed(() => props.presets.map(p => ({
  preset: p,
  title: t(MCP_PRESET_LABEL_KEYS[p.id]),
  visual: MCP_PRESET_VISUALS[p.id],
  added: props.taken.includes(p.server.name),
})))
const requirementId = useId()
const nameField = ref<HTMLInputElement>()

function selectMode(useQuickAdd: boolean) {
  if (quick.value === useQuickAdd) return
  quick.value = useQuickAdd
  visible.value.clear()
  if (!useQuickAdd) void nextTick(() => nameField.value?.focus({ preventScroll: true }))
}

// Keep the inactive transport and isolate nested edits until the user applies them.
const form = ref<DraftMCP>(props.service ? {
  ...props.service,
  headers: props.service.headers.map(row => ({ ...row })),
  env: props.service.env.map(row => ({ ...row })),
} : apiMcpToDraft({ name: '' }))
const platform = !!props.service && isPlatformPresetName(props.service.name)
const removing = ref(false)
const duplicate = computed(() => props.taken.includes(form.value.name.trim()))
const http = computed(() => form.value.transport === 'url')
const rows = computed(() => http.value ? form.value.headers : form.value.env)
const keys = computed(() => rows.value.map(row => row.k.trim()).filter(Boolean))
const duplicateKey = computed(() => new Set(keys.value).size !== keys.value.length)
const invalidArgs = computed(() => !http.value && mcpArguments(form.value) === undefined)
const canApply = computed(() => form.value.name.trim() && !duplicate.value
  && (http.value ? form.value.url : form.value.command).trim()
  && !invalidArgs.value && !duplicateKey.value && rows.value.every(row => row.k.trim()))
const visible = ref(new Set<KV>())
const rowGroup = ref<HTMLElement>()
const cancelButton = ref<InstanceType<typeof AppButton>>()
const removeButton = ref<HTMLButtonElement>()
const pasteError = ref('')

function pasteConfig(event: ClipboardEvent) {
  const text = event.clipboardData?.getData('text/plain').trim()
  if (!text?.startsWith('{')) return
  // Never paste an entire configuration (possibly with secrets) into a visible field.
  event.preventDefault()
  const { name, url, command, args, headers, env } = form.value
  if (props.service || name || url || command || args || headers.length || env.length) {
    pasteError.value = t('pages.agentStudio.mcp.pasteEmpty')
    return
  }
  const incoming = pastedMcpServer(text)
  if (!incoming) {
    pasteError.value = t('pages.agentStudio.mcp.pasteInvalid')
    return
  }
  pasteError.value = ''
  visible.value.clear()
  form.value = incoming
}

watch(http, () => visible.value.clear())

async function addRow() {
  rows.value.push({ k: '', v: '' })
  await nextTick()
  rowGroup.value?.querySelector<HTMLInputElement>('[data-test="mcp-pair"]:last-child input')?.focus()
}

function toggleValue(row: KV) {
  if (!visible.value.delete(row)) visible.value.add(row)
}

function apply() {
  if (!canApply.value) return
  emit('apply', { ...form.value, name: form.value.name.trim() })
}

function cancel() {
  if (!removing.value) return emit('close')
  removing.value = false
  void nextTick(() => removeButton.value?.focus())
}

function confirmRemove() {
  removing.value = true
  void nextTick(() => cancelButton.value?.$el.focus())
}
</script>

<template>
  <AppModal
    open :width="removing ? 420 : 536" trap-focus :close-on-esc="!saving" :close-on-backdrop="false" :dim-content="saving"
    :title="t(removing ? 'pages.agentStudio.mcp.removeTitle' : service ? 'pages.agentStudio.mcp.editTitle' : 'pages.agentStudio.mcp.addService')"
    :close-label="t('common.buttons.close')" @close="!saving && cancel()"
  >
    <template v-if="saving" #cover>
      <span role="status" class="text-sm text-txt2">{{ t('common.buttons.saving') }}</span>
    </template>
    <p v-if="saveError" role="alert" class="sticky top-0 z-10 mb-3 break-words rounded-lg border border-err/30 bg-surface p-3 text-sm text-err">
      {{ t('pages.agentStudio.mcp.saveFailed', { reason: saveError }) }}
    </p>
    <SlidingTabs
      v-if="!service && choices.length" :value="quick" role="group"
      :aria-label="t('pages.agentStudio.mcp.addService')"
      class="mb-4 grid grid-cols-2 gap-1 rounded-xl bg-elevated p-1"
      indicator-class="rounded-lg bg-surface shadow-sm"
    >
      <button
        v-for="presetMode in [true, false]" :key="String(presetMode)" type="button"
        :data-test="presetMode ? 'mcp-mode-quick' : 'mcp-mode-custom'"
        :aria-pressed="quick === presetMode" :autofocus="quick && presetMode"
        class="inline-flex min-h-9 items-center justify-center gap-1.5 rounded-lg text-[13px] font-medium focus-visible:outline-accent"
        :class="quick === presetMode ? 'text-accent-2' : 'text-txt2 hover:text-txt'"
        @click="selectMode(presetMode)"
      >
        <Icon :name="presetMode ? 'layers' : 'settings'" :size="15" :interactive="false" />
        {{ t(presetMode ? 'pages.agentStudio.mcp.quickAddLabel' : 'pages.agentStudio.mcp.custom') }}
      </button>
    </SlidingTabs>

    <div v-if="quick" data-test="mcp-ops-bar">
      <p class="mb-3 text-xs text-txt2">{{ t('pages.agentStudio.mcp.quickSave') }}</p>
      <ul class="m-0 grid list-none gap-2 p-0">
        <li v-for="{ preset, title, added, visual } in choices" :key="preset.id" class="min-w-0">
          <button
            type="button" :data-test="'mcp-add-' + preset.id" :disabled="added || saving"
            :aria-label="t(added ? 'pages.agentStudio.mcp.alreadyAdded' : 'pages.agentStudio.mcp.quickAdd', { name: title })"
            :aria-describedby="preset.requiresDesktop ? requirementId + preset.id : undefined"
            class="group flex w-full items-center gap-3 rounded-xl border border-line px-3 py-3 text-left max-[380px]:gap-2 max-[380px]:px-2.5 transition-colors enabled:hover:border-accent/50 enabled:hover:bg-accent/[.03] focus-visible:outline-accent"
            @click="emit('preset', preset)"
          >
            <span class="grid size-9 shrink-0 place-items-center rounded-lg max-[380px]:size-8" :class="visual.color">
              <Icon :name="visual.icon" :size="19" :interactive="false" />
            </span>
            <span class="flex min-w-0 flex-1 flex-col gap-1">
              <span class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span class="text-sm font-semibold text-txt">{{ title }}</span>
                <span
                  v-if="preset.requiresDesktop" :id="requirementId + preset.id"
                  class="inline-flex items-center gap-1 rounded-md bg-elevated px-1.5 py-0.5 text-[11px] text-txt2"
                >
                  <Icon name="monitor" :size="12" :interactive="false" />{{ t('pages.agentStudio.mcp.requiresDesktop') }}
                </span>
              </span>
              <span class="text-pretty text-xs leading-[18px] text-txt2">{{ t('pages.agentStudio.mcp.presetHint.' + preset.id) }}</span>
            </span>
            <span v-if="added" class="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-txt3">
              <Icon name="check" :size="14" :interactive="false" />{{ t('pages.agentStudio.mcp.added') }}
            </span>
            <span v-else class="grid size-8 shrink-0 place-items-center rounded-lg bg-accent-dim text-accent-2 transition-colors group-hover:bg-accent group-hover:text-white">
              <Icon name="plus" :size="16" :interactive="false" />
            </span>
          </button>
        </li>
      </ul>
    </div>
    <p v-else-if="removing" class="break-words text-sm leading-6 text-txt2">
      {{ t('pages.agentStudio.mcp.confirmRemove', { name: service?.name }) }}
    </p>
    <div v-else class="space-y-4 text-[13px] text-txt">
      <label class="block">
        <span class="mb-1.5 block font-medium">{{ t('pages.agentStudio.mcp.name') }}</span>
        <input
          ref="nameField" v-model="form.name" class="mcp-field" data-test="mcp-custom-name" :readonly="platform"
          :autofocus="!platform" autocomplete="off" autocapitalize="none" spellcheck="false"
          :placeholder="service ? 'context7' : t('pages.agentStudio.mcp.pasteHint')" @paste="pasteConfig" @input="pasteError = ''"
          :aria-invalid="duplicate" required
        />
        <span v-if="duplicate" role="alert" class="mt-1.5 block text-xs text-err">{{ t('pages.agentStudio.mcp.duplicate') }}</span>
        <span v-if="pasteError" role="alert" class="mt-1.5 block text-xs text-err">{{ pasteError }}</span>
      </label>

      <fieldset class="min-w-0">
        <legend class="mb-1.5 font-medium">{{ t('pages.agentStudio.mcp.transport') }}</legend>
        <div class="grid grid-cols-2 gap-2">
          <label
            v-for="value in ['url', 'command'] as const" :key="value"
            class="flex min-h-10 cursor-pointer items-center justify-center gap-1.5 rounded-lg border text-[13px] font-medium focus-within:ring-2 focus-within:ring-accent/25"
            :class="form.transport === value ? 'border-accent/60 bg-accent-dim text-accent-2' : 'border-line text-txt2 hover:bg-elevated'"
          >
            <input v-model="form.transport" class="sr-only" type="radio" name="transport" :value="value" :data-testid="'mcp-transport-' + value" />
            <Icon :name="value === 'url' ? 'globe' : 'terminal'" :size="16" :interactive="false" />
            {{ value === 'url' ? 'HTTP' : t('pages.agentStudio.mcp.transportCommand') }}
          </label>
        </div>
      </fieldset>

      <label v-if="http" class="block">
        <span class="mb-1.5 block font-medium">{{ t('pages.agentStudio.mcp.urlLabel') }}</span>
        <input v-model="form.url" class="mcp-field font-mono" data-test="mcp-url" autocomplete="off" autocapitalize="none" spellcheck="false" placeholder="https://mcp.example.com/mcp" required @paste="pasteConfig" @input="pasteError = ''" />
      </label>
      <template v-else>
        <label class="block">
          <span class="mb-1.5 block font-medium">{{ t('pages.agentStudio.mcp.commandLabel') }}</span>
          <input v-model="form.command" class="mcp-field font-mono" data-test="mcp-command" autocomplete="off" autocapitalize="none" spellcheck="false" placeholder="npx" required />
        </label>
        <label class="block">
          <span class="mb-1.5 block font-medium">{{ t(form.argsJson ? 'pages.agentStudio.mcp.argsJson' : 'pages.agentStudio.mcp.args') }}</span>
          <textarea v-model="form.args" :rows="form.argsJson ? 5 : 3" :aria-invalid="invalidArgs" data-test="mcp-args" class="mcp-field resize-y font-mono" spellcheck="false" :placeholder="form.argsJson ? '[]' : '-y\n@upstash/context7-mcp'" />
          <span v-if="invalidArgs" role="alert" class="mt-1.5 block text-xs text-err">{{ t('pages.agentStudio.mcp.argsInvalid') }}</span>
        </label>
      </template>

      <section class="border-t border-line pt-2">
        <div class="flex items-center justify-between gap-2">
          <h3 class="font-medium">{{ t(http ? 'pages.agentStudio.mcp.headers' : 'pages.agentStudio.mcp.env') }}</h3>
          <button type="button" class="flex min-h-9 items-center gap-1 text-xs font-medium text-accent-2 hover:underline" data-test="mcp-add-row" @click="addRow">
            <Icon name="plus" :size="14" />{{ t(http ? 'pages.agentStudio.mcp.addHeader' : 'pages.agentStudio.mcp.addEnv') }}
          </button>
        </div>
        <div ref="rowGroup" class="space-y-2">
          <div v-for="(row, index) in rows" :key="index" data-test="mcp-pair" class="mcp-pair grid items-center gap-2">
            <input
              v-model="row.k" class="mcp-field font-mono" :placeholder="http ? 'Authorization' : 'KEY'"
              :aria-label="t('pages.agentStudio.mcp.key', { n: index + 1 })" spellcheck="false" autocomplete="off" autocapitalize="none" required
            />
            <div class="relative">
              <input
                v-model="row.v" class="mcp-field font-mono !pr-9" :type="visible.has(row) ? 'text' : 'password'"
                :aria-label="t('pages.agentStudio.mcp.value', { n: index + 1 })" spellcheck="false" autocomplete="new-password"
                :placeholder="http ? 'Bearer …' : 'value'"
              />
              <button
                type="button" class="absolute inset-y-0 right-0 grid w-9 place-items-center text-txt3 hover:text-txt"
                :aria-label="t(visible.has(row) ? 'pages.agentStudio.mcp.hide' : 'pages.agentStudio.mcp.reveal', { n: index + 1 })"
                @click="toggleValue(row)"
              ><Icon :name="visible.has(row) ? 'eye-off' : 'eye'" :size="15" /></button>
            </div>
            <button
              type="button" class="mcp-remove-row grid size-9 place-items-center rounded-md text-txt3 hover:bg-err/10 hover:text-err"
              :aria-label="t('pages.agentStudio.mcp.removeRow', { n: index + 1 })" @click="rows.splice(index, 1)"
            ><Icon name="close" :size="16" /></button>
          </div>
        </div>
        <p v-if="duplicateKey" role="alert" class="mt-2 text-xs text-err">{{ t('pages.agentStudio.mcp.duplicateKey') }}</p>
      </section>
      <p v-if="platform || desktop" class="rounded-lg bg-elevated px-3 py-2 text-xs leading-5 text-txt2">
        {{ t(platform ? 'pages.agentStudio.mcp.scopeNote.artifact' : 'pages.agentStudio.mcp.scopeNote.desktopImage') }}
      </p>
    </div>
    <template v-if="!quick" #footer>
      <button v-if="service && !removing" ref="removeButton" type="button" data-test="mcp-remove" class="mr-auto inline-flex min-h-9 items-center gap-1.5 text-[13px] text-err hover:underline" @click="confirmRemove">
        <Icon name="trash" :size="15" />{{ t('pages.agentStudio.mcp.remove') }}
      </button>
      <AppButton ref="cancelButton" variant="ghost" @click="cancel">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton v-if="removing" variant="danger" :disabled="saving" data-test="mcp-confirm-remove" @click="emit('remove')">{{ t('pages.agentStudio.mcp.remove') }}</AppButton>
      <AppButton v-else variant="primary" :glow="false" :disabled="!canApply || saving" data-test="mcp-apply" @click="apply">
        {{ t(service ? 'pages.agentStudio.mcp.apply' : 'pages.agentStudio.mcp.add') }}
      </AppButton>
    </template>
  </AppModal>
</template>

<style scoped>
.mcp-field {
  @apply block min-h-10 w-full min-w-0 rounded-lg border border-line bg-surface px-3 py-2 text-[13px] leading-5 text-txt outline-none focus:border-accent focus:ring-2 focus:ring-accent/10 read-only:bg-elevated;
}
.mcp-pair {
  grid-template-columns: minmax(0, 2fr) minmax(0, 3fr) auto;
}
@media (max-width: 539px) {
  .mcp-pair { grid-template-columns: minmax(0, 1fr) auto; }
  .mcp-pair > div { grid-column: 1 / -1; }
  .mcp-remove-row { grid-area: 1 / 2; }
}
</style>
