export type ContextCommand = 'new' | 'compact'
export type CompactState = 'pending' | 'active' | 'applied' | 'superseded' | 'excerpt' | 'running' | 'completed' | 'skipped' | 'failed' | 'cancelled' | 'unknown'
export type Compaction = { state: CompactState; beforeTokens?: number; afterTokens?: number; trimmed?: boolean }

/** Only explicit, recognized tool outcomes can complete a native command. */
export function readCompaction(value: unknown, id?: string): Compaction | undefined {
  if (!value || typeof value !== 'object') return
  const event = value as Record<string, unknown>
  if (id && (event.type !== 'context_compaction' || event.opId !== id)) return
  const state = event.state
  if (event.mode === 'excerpt') {
    if (state === 'applied') return { state: 'excerpt' }
    if (state === 'pending' || state === 'superseded') return { state }
    return { state: 'unknown' }
  }
  if (state !== 'completed' && state !== 'running' && state !== 'skipped' && state !== 'failed' && state !== 'cancelled' && state !== 'unknown') return { state: 'unknown' }
  const tokens = (n: unknown) => typeof n === 'number' && Number.isSafeInteger(n) && n >= 0 ? n : undefined
  return { state, beforeTokens: tokens(event.beforeTokens), afterTokens: tokens(event.afterTokens), trimmed: event.trimmed === true }
}

export const chatCommandIcons = { new: 'new-request', compact: 'layers', skill: 'skills' } as const

// Exact context commands do not consume a pending question or form.
export function contextSlashCommand(text: string): ContextCommand | undefined {
  const value = text.trim()
  if (/^\/new(?:\s+chat)?$/.test(value)) return 'new'
  if (value === '/compact') return 'compact'
}

export function isPlatformSlashCommand(text: string): boolean {
  return !!contextSlashCommand(text) || /^\/skill(?:\s|$)/.test(text.trimStart())
}

export function readSkillCommand(text: string): { name: string; task: string } | undefined {
  const match = /^\/skill\s+([^\s/\\]+)(?:\s+([\s\S]*))?$/.exec(text.trim())
  if (!match || match[1] === '.' || match[1] === '..') return
  return { name: match[1]!, task: match[2] ?? '' }
}
