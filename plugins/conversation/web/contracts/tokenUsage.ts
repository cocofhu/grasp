import { i18n } from '@/plugins/api/shared/i18n'
import type { ModelTokenUsage, TokenUsage, TokenUsageByModel } from '@/plugins/api/shared/types'

/** Persistence / API key for unbucketed usage (matches server). */
export const TOKEN_USAGE_UNKNOWN_MODEL = '__unknown__'

/** Max rune/char length for the installation-wide unknown-model display name (matches server). */
const UNKNOWN_MODEL_DISPLAY_NAME_MAX_LEN = 64

function isUnsetUnknownAlias(v: string): boolean {
  return !v || v === TOKEN_USAGE_UNKNOWN_MODEL
}

/** Resolve the reserved model key in the current UI locale, preserving custom aliases. */
export function unknownDisplayName(modelKey: string, alias?: string | null): string {
  if (modelKey !== TOKEN_USAGE_UNKNOWN_MODEL) return modelKey
  const v = (alias ?? '').trim()
  return isUnsetUnknownAlias(v) ? i18n.global.t('pages.tokenAnalytics.unknownModel') : v
}

/** Use the unknown badge only when no custom alias was configured. */
export function shouldShowUnknownVisual(
  unknown: boolean | undefined,
  displayName: string | null | undefined,
): boolean {
  return !!unknown && isUnsetUnknownAlias((displayName ?? '').trim())
}

/**
 * Client-side normalize for save: trim; empty/default → ''; over max → error message.
 * Returns { value, error } where error is a user-facing message when invalid.
 */
export function normalizeUnknownModelDisplayNameInput(
  raw: string,
): { value: string; error?: string } {
  const trimmed = raw.trim()
  if (trimmed.length > UNKNOWN_MODEL_DISPLAY_NAME_MAX_LEN) {
    return {
      value: raw,
      error: i18n.global.t('pages.tokenAnalytics.displayNameTooLong', { max: UNKNOWN_MODEL_DISPLAY_NAME_MAX_LEN }),
    }
  }
  if (isUnsetUnknownAlias(trimmed)) {
    return { value: '' }
  }
  return { value: trimmed }
}

export const TOKEN_USAGE_SOURCE_BRIDGE = 'via ACP_BRIDGE_MODEL'

/** Sum of the four usage components. */
export function tokenUsageTotal(u: TokenUsage): number {
  return (
    (u.inputTokens || 0) +
    (u.outputTokens || 0) +
    (u.cacheReadTokens || 0) +
    (u.cacheWriteTokens || 0)
  )
}

/** Format token counts for display (en-US grouping). */
export function fmtTokenCount(n: number): string {
  return n.toLocaleString('en-US')
}

/**
 * Compact K/M format (Demo-aligned).
 * null/undefined → "—"; 0 → "0"; under 1000 plain; ≥1000 K (1 decimal); ≥1e6 M (2 decimals).
 * Allowed for workspace totals, single-session stats KPI main values, and TokenUsageByModelTable
 * row figures (pair with fmtTokenCount in title for exact hover values).
 * Do not use for the full usage timeline / other out-of-scope surfaces (keep fmtTokenCount there).
 */
export function fmtCompactTokenCount(n: number | null | undefined): string {
  if (n === null || n === undefined) return '—'
  const abs = Math.abs(n)
  if (abs >= 1_000_000_000) {
    return `${Math.round((n / 1_000_000_000) * 100) / 100}B`
  }
  if (abs >= 1_000_000) {
    return `${Math.round((n / 1_000_000) * 100) / 100}M`
  }
  if (abs >= 1000) {
    return `${Math.round((n / 1000) * 10) / 10}K`
  }
  return String(n)
}

type ModelUsageRow = {
  modelKey: string
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  cacheWriteTokens: number
  total: number
  source: string
  filled: boolean
  unknown: boolean
}

/**
 * Effective by-model rows for display. When byModel is absent but usage is
 * present, maps to a single__unknown__bucket (no model guessing).
 */
export function effectiveModelUsageRows(
  usage: TokenUsage | null | undefined,
  byModel: TokenUsageByModel | null | undefined,
): ModelUsageRow[] {
  if (byModel != null) {
    return Object.entries(byModel)
      .map(([modelKey, u]) => toModelRow(modelKey, u))
      .sort((a, b) => b.total - a.total || a.modelKey.localeCompare(b.modelKey))
  }
  if (usage == null) return []
  return [toModelRow(TOKEN_USAGE_UNKNOWN_MODEL, { ...usage, source: 'unknown' })]
}

function toModelRow(modelKey: string, u: ModelTokenUsage): ModelUsageRow {
  const row: TokenUsage = {
    inputTokens: u.inputTokens || 0,
    outputTokens: u.outputTokens || 0,
    cacheReadTokens: u.cacheReadTokens || 0,
    cacheWriteTokens: u.cacheWriteTokens || 0,
  }
  return {
    modelKey,
    ...row,
    total: tokenUsageTotal(row),
    source: u.source || (u.filled ? TOKEN_USAGE_SOURCE_BRIDGE : 'upstream'),
    filled: !!u.filled,
    unknown: modelKey === TOKEN_USAGE_UNKNOWN_MODEL,
  }
}
