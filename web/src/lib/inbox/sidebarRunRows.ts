import type { Run, RunCurrentNode } from '@/lib/shared/types'

/** Run statuses listed under「正在执行」; everything else is history. */
export const RUNNING_RUN_STATUSES = 'queued,running,waiting_human'
export const HISTORY_RUN_STATUSES = 'completed,failed,cancelled'

/**
 * 「自动过程」: the run is on an automatic agent that is running, stopping,
 * or already chosen and not started yet (entering). Waiting for a
 * person, a queued run, and Solo are not this group.
 */
export function isAutoProcessNode(n: RunCurrentNode | null | undefined): boolean {
  return !!n && n.kind === 'agent' && n.mode === 'auto' && (n.state === 'running' || n.state === 'stopping' || n.state === 'entering')
}

export function isAutoProcessRun(run: Run | null | undefined): boolean {
  return isAutoProcessNode(run?.currentNode)
}

/** Current automatic node name, or '' when the run is not in「自动过程」or the name is blank. */
export function autoProcessNodeName(run: Run | null | undefined): string {
  if (!isAutoProcessRun(run)) return ''
  return run?.currentNode?.name?.trim() || ''
}

/** Automatic node this handoff already settled on, before the run list catches up. */
interface SidebarAutoClaim {
  fromNodeId: string
  confirmedAuto: boolean
  autoNodeId?: string
  autoNodeName?: string
  /**
   * Confirm window is still on screen. The row stays where it was so the
   * fly into「自动过程」cannot start before the window leaves.
   */
  held?: boolean
}

const HUMAN_CURRENT_KINDS = new Set(['clarify'])

/**
 * The list has left the node this click confirmed and landed on a person
 * (clarification or another manual node).
 * A missing node, the node just left, or an automatic agent that is not
 * running yet is not this.
 */
export function sidebarLandedOnHuman(node: RunCurrentNode | null | undefined, fromNodeId: string | undefined): boolean {
  if (!node?.id || !fromNodeId || node.id === fromNodeId) return false
  if (HUMAN_CURRENT_KINDS.has(node.kind)) return true
  return node.mode === 'manual' && node.kind !== 'agent'
}

/**
 * 「自动过程」when the snapshot already shows a running automatic agent, or
 * this handoff has settled on one and the snapshot has not clearly landed on
 * a different human node. Still being on the node just left, having no
 * current node, or not yet marking the automatic agent as running all stay.
 */
export function sidebarRunGroup(run: Run | null | undefined, claim: SidebarAutoClaim | null | undefined): 'running' | 'auto' {
  if (claim?.held) {
    // Already inside「自动过程」on the node being confirmed: stay there.
    // A snapshot that jumped to the next automatic node waits until release.
    if (isAutoProcessRun(run) && run?.currentNode?.id && run.currentNode.id === claim.fromNodeId) return 'auto'
    return 'running'
  }
  if (isAutoProcessRun(run)) return 'auto'
  if (!claim?.confirmedAuto) return 'running'
  if (sidebarLandedOnHuman(run?.currentNode, claim.fromNodeId)) return 'running'
  return 'auto'
}

/** Node name for an automatic row: the snapshot once it has caught up, otherwise the settled handoff. */
export function sidebarAutoNodeName(run: Run | null | undefined, claim: SidebarAutoClaim | null | undefined): string {
  if (isAutoProcessRun(run)) return autoProcessNodeName(run)
  if (sidebarRunGroup(run, claim) !== 'auto') return ''
  return claim?.autoNodeName?.trim() || ''
}

export interface SidebarAutoTarget {
  nodeId: string
  name: string
}

export type SidebarRunRow = ReturnType<typeof runRowFromRun>
export function runRowFromRun(run: Run) {
  const n = run.currentNode
  return {
    runId: run.id,
    nodeId: n?.id || '',
    iteration: n?.iteration ?? 1,
    workflowId: run.workflowId,
    workflowName: run.workflowName,
    runTitle: run.title,
    label: n?.name || run.currentNodeLabel || '',
  }
}

/**
 * Keep rows already on screen in their previous relative order (a run moving
 * from waiting to running must not jump); new runs take their natural slot.
 */
export function keepRowOrder<T extends { runId: string }>(rows: T[], previous: readonly string[]): T[] {
  const at = new Map(previous.map((id, i) => [id, i]))
  const known = rows.filter((r) => at.has(r.runId)).sort((a, b) => at.get(a.runId)! - at.get(b.runId)!)
  let k = 0
  return rows.map((r) => (at.has(r.runId) ? known[k++]! : r))
}

/** Pin keys were `run:node` before rows were per run; both forms pin the run. */
export function pinRunId(key: string): string {
  const i = key.indexOf(':')
  return i < 0 ? key : key.slice(0, i)
}
