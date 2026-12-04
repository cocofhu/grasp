<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import McpConfigHelpModal from '@/components/agent/McpConfigHelpModal.vue'
import type { MCPServer } from '@/lib/api/api'
import { MCP_PRESET_LABEL_KEYS, loadMcpPresets, presetDraft, type MCPPreset } from '@/lib/agent/mcpPresets'
import {
  GRASP_TOOL,
  DEFAULT_CONFIG_ROOT,
  apiMcpToDraft,
  draftMcpToApi,
  isPlatformPresetName,
  type AgentStudioDraft,
} from '@/lib/agent/agentStudioDraft'

const props = defineProps<{ draft: AgentStudioDraft }>()
const emit = defineEmits<{ toast: [msg: string] }>()

const { t } = useI18n()

const mcpRaw = ref(false)
const mcpRawText = ref('')
const rawError = ref('')
const mcpHelpOpen = ref(false)
const fieldCls = 'h-8 w-full min-w-0 flex-1 rounded-md border border-line bg-surface px-2.5 font-mono text-xs text-txt outline-none focus:border-accent'
const keyCls = 'h-8 w-1/3 min-w-0 shrink-0 rounded-md border border-line bg-surface px-2.5 font-mono text-xs text-txt2 outline-none focus:border-accent'
const areaCls = 'block w-full resize-y rounded-md border border-line bg-surface px-2.5 py-1.5 font-mono text-xs leading-5 text-txt outline-none focus:border-accent'
const transportOptions = computed(() => [{ value: 'url', label: 'HTTP (url)' }, { value: 'command', label: t('pages.agentStudio.mcp.transportCommand') }])

const presets = ref<MCPPreset[]>([])
const presentNames = computed(() => new Set(props.draft.mcp.map((m) => m.name.trim())))
const quickAdd = computed(() => presets.value.filter((p) => !presentNames.value.has(p.server.name)))
const desktopOnlyNames = computed(() => new Set(presets.value.filter((p) => p.requiresDesktop).map((p) => p.server.name)))

onMounted(async () => {
  presets.value = await loadMcpPresets()
})

function addMcp() {
  props.draft.mcp.push({ name: '', transport: 'url', url: '', headers: [], command: '', args: '', env: [] })
}

function removeMcp(i: number) {
  props.draft.mcp.splice(i, 1)
}

function addPreset(p: MCPPreset) {
  if (presentNames.value.has(p.server.name)) return
  if (p.server.name === GRASP_TOOL) props.draft.mcp.unshift(presetDraft(p))
  else props.draft.mcp.push(presetDraft(p))
}

function toggleMcpRaw() {
  mcpRaw.value = !mcpRaw.value
  rawError.value = ''
  if (mcpRaw.value) mcpRawText.value = JSON.stringify(props.draft.mcp.map(draftMcpToApi), null, 2)
}

function onMcpRaw(text: string) {
  mcpRawText.value = text
  try {
    const arr = JSON.parse(text)
    if (!Array.isArray(arr)) throw new Error(t('pages.agentStudio.dialogs.jsonArray'))
    props.draft.mcp = (arr as MCPServer[]).map(apiMcpToDraft)
    rawError.value = ''
  } catch (e: any) {
    rawError.value = t('pages.agentStudio.mcp.parseError') + (e?.message || e)
  }
}

watch(
  () => props.draft.name,
  () => {
    mcpRaw.value = false
    rawError.value = ''
  },
)
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <div class="toolbar-inline-row flex items-center gap-2 border-b border-line px-4">
      <AppButton type="button" size="sm" variant="outline" @click="toggleMcpRaw">{{ mcpRaw ? t('pages.agentStudio.mcp.formEdit') : t('pages.agentStudio.mcp.rawJson') }}</AppButton>
      <AppButton
        v-if="!mcpRaw"
        type="button"
        size="sm"
        variant="outline"
        icon="help"
        data-test="mcp-help-link"
        @click="mcpHelpOpen = true"
      >
        {{ t('pages.agentStudio.mcpHelp.link') }}
      </AppButton>
      <span class="flex-1" />
    </div>

    <div v-if="mcpRaw" class="flex min-h-0 flex-1 flex-col">
      <div v-if="rawError" class="border-b border-err/30 bg-err/10 px-4 py-1.5 text-caption text-err">{{ rawError }}</div>
      <div class="min-h-0 flex-1"><CodeEditor :model-value="mcpRawText" language="json" @update:model-value="onMcpRaw" /></div>
    </div>

    <div v-else class="scroll-area flex-1 overflow-y-auto">
      <div class="mx-auto w-full max-w-3xl space-y-4 p-4">
        <div v-if="quickAdd.length" class="flex flex-wrap items-center gap-1.5" data-test="mcp-ops-bar">
          <span class="mr-1 text-xs text-txt3">{{ t('pages.agentStudio.mcp.quickAddLabel') }}</span>
          <button
            v-for="p in quickAdd"
            :key="p.id"
            class="inline-flex h-6 items-center rounded-md border border-accent/40 px-2.5 text-xs text-accent-2 hover:bg-accent-dim"
            type="button"
            :title="p.requiresDesktop ? t('pages.agentStudio.mcp.requiresDesktop') : undefined"
            :data-test="`mcp-add-${p.id}`"
            @click="addPreset(p)"
          >{{ t(MCP_PRESET_LABEL_KEYS[p.id]) }}</button>
        </div>

        <div
          v-for="(m, i) in draft.mcp"
          :key="i"
          class="overflow-hidden rounded-lg border bg-surface"
          :class="isPlatformPresetName(m.name) ? 'border-ok/40' : 'border-line'"
          data-test="mcp-card"
          :data-mcp-name="m.name.trim()"
        >
          <div class="flex items-center gap-2 border-b border-line bg-elevated/50 px-3 py-2">
            <div v-if="isPlatformPresetName(m.name)" class="flex h-8 min-w-0 flex-1 items-center gap-2">
              <span class="text-body-sm font-medium text-txt" data-test="mcp-display-name">{{ t('pages.agentStudio.mcp.displayName.artifact') }}</span>
              <span class="truncate font-mono text-xs text-txt3" data-test="mcp-preset-key">{{ m.name.trim() }}</span>
            </div>
            <input
              v-else
              v-model="m.name"
              :placeholder="t('pages.agentStudio.mcp.serviceName')"
              class="h-8 min-w-0 flex-1 rounded-md border border-line bg-surface px-2.5 text-body-sm font-medium text-txt outline-none focus:border-accent"
              data-test="mcp-custom-name"
            />
            <AppSelect :model-value="m.transport" :options="transportOptions" :aria-label="`MCP ${m.name || i + 1}`" class="mcp-transport w-40 max-w-[50%] shrink-0" size="sm" searchable :data-testid="`mcp-transport-${i}`" @update:model-value="value => { if (value === 'url' || value === 'command') m.transport = value }" />
            <button class="grid h-8 w-8 shrink-0 place-items-center rounded-md text-txt3 hover:bg-err/10 hover:text-err" :title="t('pages.agentStudio.mcp.remove')" data-test="mcp-remove" @click="removeMcp(i)"><Icon name="close" :size="14" /></button>
          </div>

          <div class="space-y-3 px-3 py-3">
            <template v-if="m.transport === 'url'">
              <label class="block">
                <span class="mb-1 block text-xs text-txt3">{{ t('pages.agentStudio.mcp.urlLabel') }}</span>
                <input v-model="m.url" placeholder="https://mcp.example.com/sse" :class="fieldCls" />
              </label>
              <div>
                <div class="mb-1 text-xs text-txt3">{{ t('pages.agentStudio.mcp.headers') }}</div>
                <div class="space-y-2">
                  <div v-for="(h, hi) in m.headers" :key="hi" class="flex items-center gap-2">
                    <input v-model="h.k" placeholder="Authorization" :class="keyCls" />
                    <input v-model="h.v" placeholder="Bearer …" :class="fieldCls" />
                    <button class="grid h-8 w-8 shrink-0 place-items-center rounded-md text-txt3 hover:bg-err/10 hover:text-err" @click="m.headers.splice(hi, 1)"><Icon name="close" :size="14" /></button>
                  </div>
                </div>
                <button class="mt-1.5 inline-flex h-6 items-center text-xs text-accent-2 hover:underline" @click="m.headers.push({ k: '', v: '' })">{{ t('pages.agentStudio.mcp.addHeader') }}</button>
              </div>
            </template>

            <template v-else>
              <label class="block">
                <span class="mb-1 block text-xs text-txt3">{{ t('pages.agentStudio.mcp.commandLabel') }}</span>
                <input v-model="m.command" placeholder="npx" :class="fieldCls" />
              </label>
              <label class="block">
                <span class="mb-1 block text-xs text-txt3">{{ t('pages.agentStudio.mcp.args') }}</span>
                <textarea v-model="m.args" rows="2" placeholder="-y&#10;@upstash/context7-mcp" :class="areaCls" />
              </label>
              <div>
                <div class="mb-1 text-xs text-txt3">{{ t('pages.agentStudio.mcp.env') }}</div>
                <div class="space-y-2">
                  <div v-for="(e, ei) in m.env" :key="ei" class="flex items-center gap-2">
                    <input v-model="e.k" placeholder="KEY" :class="keyCls" />
                    <input v-model="e.v" placeholder="value" :class="fieldCls" />
                    <button class="grid h-8 w-8 shrink-0 place-items-center rounded-md text-txt3 hover:bg-err/10 hover:text-err" @click="m.env.splice(ei, 1)"><Icon name="close" :size="14" /></button>
                  </div>
                </div>
                <button class="mt-1.5 inline-flex h-6 items-center text-xs text-accent-2 hover:underline" @click="m.env.push({ k: '', v: '' })">{{ t('pages.agentStudio.mcp.addEnv') }}</button>
              </div>
            </template>

            <div
              v-if="isPlatformPresetName(m.name)"
              class="rounded border-l-2 border-ok/50 bg-ok/5 px-3 py-1.5 text-xs leading-5 text-txt2"
              data-test="mcp-scope-note"
            >
              {{ t('pages.agentStudio.mcp.scopeNote.artifact') }}
            </div>
            <div
              v-else-if="desktopOnlyNames.has(m.name.trim())"
              class="rounded border-l-2 border-line-strong bg-elevated/60 px-3 py-1.5 text-xs leading-5 text-txt2"
              data-test="mcp-desktop-note"
            >
              {{ t('pages.agentStudio.mcp.scopeNote.desktopImage') }}
            </div>
          </div>
        </div>

        <AppButton size="sm" variant="outline" icon="plus" @click="addMcp">{{ t('pages.agentStudio.mcp.addService') }}</AppButton>
      </div>
    </div>

    <McpConfigHelpModal
      :open="mcpHelpOpen"
      :config-root="draft.layout?.configRoot || DEFAULT_CONFIG_ROOT"
      @close="mcpHelpOpen = false"
    />
  </div>
</template>

<style scoped>
.mcp-transport :deep(.app-select-trigger) {
  height: 2rem;
  padding-top: 0;
  padding-bottom: 0;
}
</style>
