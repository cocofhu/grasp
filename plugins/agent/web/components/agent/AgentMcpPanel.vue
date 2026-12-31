<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import CodeEditor from '@/components/ui/CodeEditor.vue'
import AgentCardGrid from './AgentCardGrid.vue'
import AgentMcpDialog from './AgentMcpDialog.vue'
import McpConfigHelpModal from './McpConfigHelpModal.vue'
import type { MCPServer } from '@/plugins/api/transport/apiTypes'
import { MCP_PRESET_VISUALS, loadMcpPresets, presetDraft, type MCPPreset } from '../../lib/agent/mcpPresets'
import {
  GRASP_TOOL, DEFAULT_CONFIG_ROOT, apiMcpToDraft, draftMcpToApi, isPlatformPresetName,
  type AgentStudioDraft, type DraftMCP,
} from '../../lib/agent/agentStudioDraft'

const props = defineProps<{ draft: AgentStudioDraft }>()
const { t } = useI18n()
const mcpRaw = ref(false)
const mcpRawText = ref('')
const rawError = ref('')
const mcpHelpOpen = ref(false)
const editing = ref<number>()
const presets = ref<MCPPreset[]>([])
const presentNames = computed(() => props.draft.mcp.map(m => m.name.trim()))
const byName = computed(() => new Map(presets.value.map(p => [p.server.name, p])))
const list = ref<HTMLElement>()

// Only identify the host or executable. Paths, arguments and values can contain credentials.
function endpoint(m: DraftMCP) {
  if (m.transport === 'command') {
    if (/\s/.test(m.command.trim())) return t('pages.agentStudio.mcp.localCommand')
    const file = m.command.trim().split(/[/\\]/).pop()
    return file && /^[\w.+-]+$/.test(file) ? file : t('pages.agentStudio.mcp.localCommand')
  }
  try {
    const url = new URL(m.url)
    if (url.protocol === 'https:' || url.protocol === 'http:') return url.host
  } catch { /* URLs can use runtime variables. */ }
  return t('pages.agentStudio.mcp.httpService')
}

const cards = computed(() => props.draft.mcp.map(m => {
  const name = m.name.trim()
  const preset = byName.value.get(name)
  const platform = isPlatformPresetName(name)
  const http = m.transport === 'url'
  const id = platform ? 'grasp-tool' : preset?.id
  return {
    name, platform, http,
    title: platform ? t('pages.agentStudio.mcp.displayName.artifact') : name,
    visual: (id && MCP_PRESET_VISUALS[id]) || (http
      ? { icon: 'connector', color: 'bg-info/10 text-info' }
      : { icon: 'terminal', color: 'bg-ok/10 text-ok' }),
    location: platform ? name : endpoint(m),
    desktop: !!preset?.requiresDesktop,
    details: http
      ? [t('pages.agentStudio.mcp.headerCount', m.headers.length)]
      : [t('pages.agentStudio.mcp.argCount', m.args.split('\n').filter(a => a.trim()).length), t('pages.agentStudio.mcp.envCount', m.env.length)],
  }
}))

onMounted(async () => {
  presets.value = (await loadMcpPresets()).filter(p => MCP_PRESET_VISUALS[p.id])
})

function focusCard(index: number) {
  void nextTick(() => {
    const card = list.value?.querySelectorAll<HTMLButtonElement>('[data-mcp-name]')[index]
    card?.focus({ preventScroll: true })
    card?.scrollIntoView?.({ block: 'nearest' })
  })
}

function apply(service: DraftMCP) {
  const index = editing.value
  if (index === undefined) return
  if (index < 0) props.draft.mcp.push(service)
  else props.draft.mcp.splice(index, 1, service)
  editing.value = undefined
  if (index < 0) focusCard(props.draft.mcp.length - 1)
}

function remove() {
  if (editing.value !== undefined && editing.value >= 0) props.draft.mcp.splice(editing.value, 1)
  editing.value = undefined
}

function addPreset(p: MCPPreset) {
  if (presentNames.value.includes(p.server.name)) return
  if (p.server.name === GRASP_TOOL) props.draft.mcp.unshift(presetDraft(p))
  else props.draft.mcp.push(presetDraft(p))
  editing.value = undefined
  focusCard(p.server.name === GRASP_TOOL ? 0 : props.draft.mcp.length - 1)
}

function toggleMcpRaw() {
  mcpRaw.value = !mcpRaw.value
  rawError.value = ''
  if (mcpRaw.value) mcpRawText.value = JSON.stringify(props.draft.mcp.map(draftMcpToApi), null, 2)
}

function stringMap(value: unknown) {
  return value == null || (typeof value === 'object' && !Array.isArray(value) && Object.values(value).every(item => typeof item === 'string'))
}

function onMcpRaw(text: string) {
  mcpRawText.value = text
  try {
    const arr = JSON.parse(text)
    if (!Array.isArray(arr)) throw new Error(t('pages.agentStudio.dialogs.jsonArray'))
    const next = (arr as MCPServer[]).map(m => {
      if (typeof m?.name !== 'string' || !m.name.trim()
        || (m.url != null && typeof m.url !== 'string') || (m.command != null && typeof m.command !== 'string')
        || (m.args != null && (!Array.isArray(m.args) || !m.args.every(item => typeof item === 'string')))
        || !stringMap(m.env) || !stringMap(m.headers)) {
        throw new Error(t('pages.agentStudio.mcp.invalidService'))
      }
      return apiMcpToDraft(m)
    })
    props.draft.mcp = next
    rawError.value = ''
  } catch (error) {
    rawError.value = t('pages.agentStudio.mcp.parseError') + (error instanceof Error ? error.message : String(error))
  }
}

watch([() => props.draft, () => props.draft.name], () => {
  editing.value = undefined
  mcpRaw.value = false
  mcpRawText.value = rawError.value = ''
  mcpHelpOpen.value = false
})
</script>

<template>
  <section class="flex min-h-0 min-w-0 flex-1 flex-col" data-testid="agent-mcp">
    <header class="toolbar-inline-row flex flex-wrap items-center gap-2 justify-end sm:my-1.5">
      <AppButton v-if="!mcpRaw" size="sm" icon="help" class="min-h-9" data-test="mcp-help-link" @click="mcpHelpOpen = true">
        {{ t('pages.agentStudio.mcpHelp.link') }}
      </AppButton>
      <AppButton size="sm" class="min-h-9" :icon="mcpRaw ? 'layout' : 'terminal'" data-test="mcp-toggle-raw" @click="toggleMcpRaw">
        {{ t(mcpRaw ? 'pages.agentStudio.mcp.cards' : 'pages.agentStudio.mcp.rawJson') }}
      </AppButton>
      <AppButton v-if="!mcpRaw && cards.length" class="mcp-add" variant="primary" :glow="false" icon="plus" data-test="mcp-add" aria-haspopup="dialog" @click="editing = -1">
        {{ t('pages.agentStudio.mcp.addService') }}
      </AppButton>
    </header>

    <div v-if="mcpRaw" class="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border border-line">
      <p v-if="rawError" role="alert" class="break-words border-b border-err/30 bg-err/10 px-4 py-2 text-xs text-err">{{ rawError }}</p>
      <div class="min-h-0 flex-1"><CodeEditor :model-value="mcpRawText" language="json" @update:model-value="onMcpRaw" /></div>
    </div>

    <div v-else ref="list" class="scroll-area min-h-0 flex-1 overflow-y-auto pb-14 sm:pb-8">
      <AgentCardGrid v-if="cards.length">
        <li v-for="(card, index) in cards" :key="index" class="min-w-0">
          <button
            type="button" data-test="mcp-card" :data-mcp-name="card.name" :aria-label="t('pages.agentStudio.mcp.edit', { name: card.title })"
            class="mcp-card group gap-3.5 p-4" @click="editing = index"
          >
            <span class="flex w-full min-w-0 items-center gap-2.5">
              <span class="grid size-9 shrink-0 place-items-center rounded-lg" :class="card.visual.color">
                <Icon :name="card.visual.icon" :size="19" :interactive="false" />
              </span>
              <span class="min-w-0 flex-1">
                <span data-test="mcp-display-name" class="block truncate text-sm font-semibold text-txt" :title="card.title">{{ card.title }}</span>
                <code class="mt-0.5 block truncate text-xs text-txt3" :data-test="card.platform ? 'mcp-preset-key' : 'mcp-endpoint'">{{ card.location }}</code>
              </span>
              <Icon name="edit" :size="16" class="shrink-0 text-txt3 group-hover:text-accent-2" />
            </span>
            <span class="mt-auto flex w-full flex-wrap items-center gap-x-2 gap-y-1.5 text-xs text-txt3">
              <span class="rounded-md bg-elevated px-2 py-1 font-mono text-[11px] font-medium text-txt2">{{ card.http ? 'HTTP' : 'stdio' }}</span>
              <span v-if="card.platform" data-test="mcp-scope-note">{{ t('pages.agentStudio.mcp.scopeNote.artifact') }}</span>
              <template v-else>
                <span>{{ card.details.join(' · ') }}</span>
                <span v-if="card.desktop" data-test="mcp-desktop-note" class="ml-auto inline-flex items-center gap-1 text-txt3">
                  <Icon name="monitor" :size="13" />{{ t('pages.agentStudio.mcp.requiresDesktop') }}
                </span>
              </template>
            </span>
          </button>
        </li>
      </AgentCardGrid>
      <button
        v-else type="button" class="flex min-h-28 w-full flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-accent/40 bg-accent/[.03] p-4 text-sm font-medium text-accent-2 hover:border-accent hover:bg-accent-dim focus-visible:outline-accent"
        data-test="mcp-add" aria-haspopup="dialog" @click="editing = -1"
      >
        <span class="grid size-8 place-items-center rounded-lg bg-accent-dim"><Icon name="plus" :size="19" /></span>
        {{ t('pages.agentStudio.mcp.addService') }}
      </button>
    </div>
    <AgentMcpDialog
      v-if="editing !== undefined" :service="draft.mcp[editing]" :desktop="cards[editing]?.desktop"
      :presets="presets" :taken="presentNames.filter((_, index) => index !== editing)"
      @preset="addPreset" @apply="apply" @remove="remove" @close="editing = undefined"
    />
    <McpConfigHelpModal :open="mcpHelpOpen" :config-root="draft.layout?.configRoot || DEFAULT_CONFIG_ROOT" @close="mcpHelpOpen = false" />
  </section>
</template>

<style scoped>
.mcp-card {
  @apply flex h-full w-full min-w-0 flex-col rounded-xl border border-line bg-surface text-left transition-[border-color,box-shadow] hover:border-accent/40 hover:shadow-sm focus-visible:outline-accent;
}
@container studio (max-width: 490px) {
  .mcp-add { width: 100%; }
}
</style>
