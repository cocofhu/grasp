import type { AgentPart, AgentTool } from '@/plugins/api/shared/types'

type TimelineBlock =
  | { kind: 'tools'; tools: AgentTool[]; key: string; last: boolean }
  | { kind: 'thought' | 'message' | 'steer'; text: string; imageURLs?: string[]; createdAt?: string; key: string; last: boolean; index: number }

/**
 * A settled reply folds when it has process: a thought, a tool group, a steer,
 * or more than one message. A single message stays bare. Thought hiding does not
 * remove the fold; the caller omits thought text while rendering.
 */
export function timelineFolds(parts: readonly AgentPart[] | undefined): boolean {
  const blocks = timelineBlocks(parts)
  let messages = 0
  for (const b of blocks) {
    if (b.kind === 'thought' || b.kind === 'tools' || b.kind === 'steer') return true
    if (b.kind === 'message') messages++
  }
  return messages > 1
}

/** Groups consecutive tool steps into one block, keeping everything else in order. */
export function timelineBlocks(parts: readonly AgentPart[] | undefined): TimelineBlock[] {
  const out: TimelineBlock[] = []
  ;(parts || []).forEach((p, index) => {
    const prev = out[out.length - 1]
    if (p.kind === 'tool') {
      const tool: AgentTool = { title: p.title || 'tool' }
      if (p.status) tool.status = p.status
      if (p.summary) tool.summary = p.summary
      if (p.input) tool.input = p.input
      if (p.output) tool.output = p.output
      if (p.durationMs) tool.durationMs = p.durationMs
      if (prev?.kind === 'tools') prev.tools.push(tool)
      else out.push({ kind: 'tools', tools: [tool], key: `g${index}`, last: false })
    } else if (p.kind === 'thought' || p.kind === 'message' || p.kind === 'steer') {
      const text = p.text || ''
      if (!text.trim() && !p.imageURLs?.length) return
      out.push({ kind: p.kind, text, imageURLs: p.imageURLs, createdAt: p.createdAt, key: `${p.kind[0]}${index}`, last: false, index })
    }
  })
  if (out.length) out[out.length - 1]!.last = true
  return out
}
