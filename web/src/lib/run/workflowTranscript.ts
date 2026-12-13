import type { TurnGroup } from '@/components/solo/turnPresentation'
import type { SoloTurn } from '@/lib/solo/acpTurn'
import { fmtTurnElapsed } from '@/lib/shared/format'
import type { Run, WorkflowTranscript } from '@/lib/shared/types'

type Translate = (key: string, values: Record<string, string | number>) => string

export function activeNodeLabel(run: Run) {
  const node = run.workflowSession?.transcript?.nodeId
  return node ? run.nodes?.find(row => row.id === node && row.type === 'agent')?.label : undefined
}

function visitLabels(run: Run, transcript: WorkflowTranscript, t: Translate) {
  const labels = new Map<number, { name: string; status?: string; time?: string }>()
  const counts = new Map<string, number>()
  const nodes = new Map(run.nodes?.map(node => [node.id, node.label]))
  for (const { visitId, nodeId } of Object.values(transcript.turns).sort((a, b) => a.visitId - b.visitId)) {
    if (labels.has(visitId)) continue
    const number = (counts.get(nodeId) ?? 0) + 1
    counts.set(nodeId, number)
    const name = nodes.get(nodeId) || nodeId
    const execution = run.nodeExecutions?.[nodeId]?.[number - 1]
    const seconds = execution?.durationSec
    labels.set(visitId, {
      name: number === 1 ? name : t('pages.runLive.visit', { name, number }),
      status: execution?.status,
      time: seconds && seconds > 0 ? t('pages.clarify.turnElapsed', { time: fmtTurnElapsed(seconds) }) : undefined,
    })
  }
  return labels
}

/** Keep one conversation and one set of Solo message components. Completed
 * visits fold together, while a pending handoff leaves the user's chat open. */
export function workflowGroups(run: Run, turns: SoloTurn[], expanded: ReadonlyMap<string, boolean>, t: Translate): TurnGroup[] {
  const transcript = run.workflowSession?.transcript
  if (!transcript) return [{ id: 'chat', rows: turns }]
  const labels = visitLabels(run, transcript, t)
  const groups: TurnGroup[] = []
  const running = run.status === 'running'
  const segments = new Map<string, number>()
  let lastKey = ''
  for (const row of turns) {
    const id = row.role === 'user' ? row.id.slice(2) : row.turnId
    const scope = id && transcript.turns[id]
    if (!scope) {
      // The chat socket can beat the run snapshot. Wait for ownership before
      // rendering a workflow delivery as a person or an automated step.
      if (id?.startsWith('workflow-') && running) continue
      lastKey = ''
      groups.push({ id: row.id, rows: [row] })
      continue
    }
    const current = scope.visitId === transcript.visitId
    const separate = current && scope.control
    const key = String(scope.visitId) + (separate ? ':step' : '')
    let group = groups.at(-1)
    if (!group || lastKey !== key) {
      lastKey = key
      const segment = segments.get(key) ?? 0
      segments.set(key, segment + 1)
      group = { id: segment ? key + ':' + segment : key, rows: [] }
      if (!current || separate) {
        const { name, status, time } = labels.get(scope.visitId) ?? { name: scope.nodeId }
        group.completed = status === 'completed'
        group.failed = status === 'failed'
        const confirming = separate && segments.has(String(scope.visitId))
        group.busy = current && running
        group.label = name
        group.detail = group.busy ? t(confirming ? 'pages.runLive.confirming' : 'pages.runLive.running', {}) : time
        group.collapsed = !(expanded.get(group.id) ?? (current && !running))
      }
      groups.push(group)
    }
    // Control text is an instruction for the Agent, even in expanded history.
    if (scope.control && row.role === 'user') continue
    if (current && (row.questions?.length || row.forms?.length || row.error || row.status === 'failed')) {
      group.collapsed = false
    }
    group.rows.push(row)
  }
  return groups
}
