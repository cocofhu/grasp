// Run-graph node interactivity, decided by the agent node's capability
// snapshot (`caps`, set at run start) — never by type strings.
import type { WFNode } from './types'
import { canPreview, isClarify } from '../workflow/agentCapabilities'

export type CapsNode = Pick<WFNode, 'type' | 'caps'> | null | undefined

function agentCaps(node: CapsNode) {
  return node?.type === 'agent' ? node.caps : undefined
}

/** The clarification session accepts successive replies. */
export function isClarifyNode(node: CapsNode): boolean {
  return isClarify(agentCaps(node))
}

/** May register a running app preview (set_preview). */
export function isPreviewNode(node: CapsNode): boolean {
  return canPreview(agentCaps(node))
}

/** Looks a node up in a run graph. */
export function findGraphNode(
  nodes: WFNode[] | null | undefined,
  nodeId: string | null | undefined,
): WFNode | undefined {
  if (!nodeId) return undefined
  return (nodes || []).find((n) => n.id === nodeId)
}
