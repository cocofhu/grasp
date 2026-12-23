import type { AgentTool } from '@/plugins/api/shared/types'
import { TOOL_ICONS, formatToolDuration, toolMeta } from '../../lib/conversation/toolLabels'

export type ToolState = 'running' | 'failed' | 'done'

export interface ToolRow {
  index: number
  title: string
  /** i18n key under pages.clarify.tools, or '' for a raw title. */
  labelKey: string
  label: string
  kind: ReturnType<typeof toolMeta>['kind']
  icon: string
  state: ToolState
  summary: string
  /** What the sentence names: a file's basename, a quoted query, or the command. */
  target: string
  input: string
  output: string
  duration: string
  details: boolean
  artifact: string
  preview: boolean
}

const FILE_KEYS = new Set(['read', 'edit', 'write', 'delete'])

function basename(path: string): string {
  const trimmed = path.trim().replace(/[\\/]+$/, '')
  const i = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'))
  return i >= 0 ? trimmed.slice(i + 1) : trimmed
}

/** The object a built-in call's sentence names; the full summary stays in the tooltip. */
export function toolTarget(labelKey: string, summary: string): string {
  const s = summary.trim()
  if (!s) return ''
  if (FILE_KEYS.has(labelKey)) return basename(s) || s
  if (labelKey === 'ls') return s === '.' || s === './' ? '' : basename(s) || s
  return s
}

export function toolState(tool: AgentTool, busy: boolean): ToolState {
  const s = (tool.status || '').toLowerCase()
  if (s === 'failed') return 'failed'
  if (busy && (s === 'running' || s === 'pending' || s === 'in_progress')) return 'running'
  return 'done'
}

export function buildToolRow(
  tool: AgentTool,
  index: number,
  state: ToolState,
  label: string,
  links: { hasArtifact(name: string): boolean; canOpenPreview(): boolean } | null,
): ToolRow {
  const meta = toolMeta(tool)
  const summary = tool.summary || ''
  return {
    index,
    title: tool.title,
    labelKey: meta.labelKey,
    label,
    kind: meta.kind,
    icon: meta.labelKey === 'ls' ? 'folder' : TOOL_ICONS[meta.kind],
    state,
    summary,
    target: meta.labelKey && !meta.labelKey.startsWith('grasp.') ? toolTarget(meta.labelKey, summary) : '',
    input: tool.input || '',
    output: tool.output || '',
    duration: formatToolDuration(tool.durationMs),
    details: !!(tool.input || tool.output),
    artifact: meta.artifact && state === 'done' && links?.hasArtifact(meta.artifact) ? meta.artifact : '',
    preview: !!(meta.preview && state === 'done' && links?.canOpenPreview()),
  }
}
