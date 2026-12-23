<script setup lang="ts">
/**
 * Tool calls of an agent turn, one sentence per line with its glyph
 * ("已读取 SettingsView.vue", "npm test"). While the turn runs every call
 * keeps its own line. Once it ends, consecutive reads and searches fold into
 * "已探索 3 个文件 · 2 次搜索", which opens to the same lines; commands, edits and
 * every other call stay visible as the audit trail.
 * Calls may carry a server-redacted summary and input/output (authenticated
 * pages only); a call with details expands on its own, a failed one opens by
 * default. Calls that wrote an artifact or registered a preview link to the
 * stage of the same run when one is mounted.
 */
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AgentTool } from '@/plugins/api/shared/types'
import { toolMeta } from '../../lib/conversation/toolLabels'
import { stageLinksFor } from '../../lib/conversation/stageLinks'
import { useConversationArtifacts } from '../../contracts/conversationArtifacts'
import { buildToolRow, toolState, type ToolRow, type ToolState } from './agentToolRows'
import AgentToolRow from './AgentToolRow.vue'
import Icon from '@/components/ui/Icon.vue'

const props = withDefaults(
  defineProps<{
    tools: AgentTool[]
    /** Whole turn still streaming; a "running" tool only spins while busy. */
    busy?: boolean
    /** Parent-driven open state (e.g. "expand all") for explore lines; each still toggles locally. */
    expanded?: boolean
    /** Run whose artifact stage "查看" / "打开预览" target. */
    sessionId?: string
  }>(),
  { busy: false, expanded: false, sessionId: undefined },
)

const { t } = useI18n()
const artifactWorkspace = useConversationArtifacts()
const listId = `agent-tools-${useId().replace(/:/g, '')}`
const exploreOverride = ref(new Map<number, boolean>())
const rowOverride = ref(new Map<number, boolean>())
watch(
  () => props.expanded,
  () => {
    exploreOverride.value = new Map()
  },
)

// A tester without a session must never pick up another conversation's stage.
const stage = computed(() => props.sessionId ? stageLinksFor(props.sessionId) : null)

const rows = computed(() =>
  props.tools.map((tool, index) => {
    const meta = toolMeta(tool)
    const label = meta.labelKey ? t(`pages.clarify.tools.${meta.labelKey}`) : tool.title
    return buildToolRow(tool, index, toolState(tool, props.busy), label, stage.value)
  }),
)

/** Reads and searches only look; a failed one leaves the fold so its error shows. */
const explores = (r: ToolRow) => (r.kind === 'read' || r.kind === 'search') && r.state !== 'failed'

type Step = { kind: 'call'; key: number; row: ToolRow } | { kind: 'explore'; key: number; rows: ToolRow[] }

const steps = computed<Step[]>(() => {
  if (props.busy) return rows.value.map((row) => ({ kind: 'call', key: row.index, row }))
  const out: Step[] = []
  for (const row of rows.value) {
    const prev = out[out.length - 1]
    if (explores(row) && prev?.kind === 'explore') prev.rows.push(row)
    else if (explores(row)) out.push({ kind: 'explore', key: row.index, rows: [row] })
    else out.push({ kind: 'call', key: row.index, row })
  }
  // A lone read is clearer as its own line than as "已探索 1 个文件".
  return out.map((s) => (s.kind === 'explore' && s.rows.length === 1 ? { kind: 'call', key: s.key, row: s.rows[0]! } : s))
})

const exploreOpen = (key: number) => exploreOverride.value.get(key) ?? props.expanded
function toggleExplore(key: number) {
  const next = new Map(exploreOverride.value)
  next.set(key, !exploreOpen(key))
  exploreOverride.value = next
}
function exploreCount(rs: ToolRow[]) {
  const files = rs.filter((r) => r.kind === 'read').length
  const lists = rs.filter((r) => r.labelKey === 'ls').length
  const searches = rs.length - files - lists
  return [
    files ? t('pages.clarify.exploreFiles', { n: files }, files) : '',
    searches ? t('pages.clarify.exploreSearches', { n: searches }, searches) : '',
    lists ? t('pages.clarify.exploreLists', { n: lists }, lists) : '',
  ].filter(Boolean).join(' · ')
}

const rowOpen = (r: ToolRow) => r.details && (rowOverride.value.get(r.index) ?? r.state === 'failed')
function toggleRow(r: ToolRow) {
  const next = new Map(rowOverride.value)
  next.set(r.index, !rowOpen(r))
  rowOverride.value = next
}

const overall = computed<ToolState>(() => {
  if (rows.value.some((r) => r.state === 'running')) return 'running'
  if (rows.value.some((r) => r.state === 'failed')) return 'failed'
  return 'done'
})

function openArtifact(name: string) {
  if (artifactWorkspace && props.sessionId) {
    void artifactWorkspace.open({ name, sessionId: props.sessionId })
    return
  }
  stage.value?.openArtifact(name)
}
function openPreview() {
  if (artifactWorkspace && props.sessionId) {
    void artifactWorkspace.open({ sessionId: props.sessionId, preview: true })
    return
  }
  stage.value?.openPreview()
}
</script>

<template>
  <ul
    v-if="tools.length"
    class="agent-tools agent-tool-steps chat-meta w-full min-w-0"
    data-testid="agent-tool-group"
    :data-state="overall"
  >
    <template v-for="s in steps" :key="s.key">
      <li v-if="s.kind === 'explore'" class="agent-tool-explore" data-testid="agent-tool-explore">
        <button
          type="button"
          class="agent-tool-row-main"
          :aria-expanded="exploreOpen(s.key)"
          :aria-controls="exploreOpen(s.key) ? `${listId}-x${s.key}` : undefined"
          data-testid="agent-tool-explore-head"
          @click="toggleExplore(s.key)"
        >
          <Icon name="search" :size="16" class="agent-tool-icon" aria-hidden="true" />
          <span class="agent-tool-label agent-tool-label--summary">{{ t('pages.clarify.explored') }}</span>
          <span class="agent-tool-summary agent-tool-target" data-testid="agent-tool-explore-count">{{ exploreCount(s.rows) }}</span>
          <Icon :interactive="false" name="chevron-right" :size="12" class="agent-tool-chevron" :class="{ 'rotate-90': exploreOpen(s.key) }" aria-hidden="true" />
        </button>
        <ul v-if="exploreOpen(s.key)" :id="`${listId}-x${s.key}`" class="agent-tool-list" data-testid="agent-tool-list">
          <AgentToolRow
            v-for="r in s.rows"
            :key="r.index"
            :row="r"
            :open="rowOpen(r)"
            :detail-id="`${listId}-${r.index}`"
            :live="busy"
            @toggle="toggleRow(r)"
            @open-artifact="openArtifact"
            @open-preview="openPreview"
          />
        </ul>
      </li>
      <AgentToolRow
        v-else
        :row="s.row"
        :open="rowOpen(s.row)"
        :detail-id="`${listId}-${s.row.index}`"
        :live="busy"
        @toggle="toggleRow(s.row)"
        @open-artifact="openArtifact"
        @open-preview="openPreview"
      />
    </template>
  </ul>
</template>

<style scoped src="./agentToolGroup.css"></style>
