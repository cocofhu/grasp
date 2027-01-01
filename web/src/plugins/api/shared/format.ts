import { i18n } from './i18n'
import type { ChatMessageMetadata } from './types'

export function fmtTime(iso: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

export function fmtDuration(sec: number): string {
  if (sec == null) return '—'
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = Math.floor(sec % 60)
  const p = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${p(h)}:${p(m)}:${p(s)}` : `${p(m)}:${p(s)}`
}

/**
 * Wall-clock for one agent reply, same compact grammar as tool durations:
 * 42s, 3m 34s, 4m, 1h 3m. Under a second is 1s. Empty when the value is unusable.
 * The UI prefixes「用时」; this function does not.
 */
export function fmtTurnElapsed(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return ''
  const whole = Math.round(sec)
  const s = whole < 1 ? 1 : whole
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return s % 60 ? `${m}m ${s % 60}s` : `${m}m`
  const h = Math.floor(m / 60)
  const rem = m % 60
  return rem ? `${h}h ${rem}m` : `${h}h`
}

/** Seconds between two ISO timestamps. Null when either is missing or end is before start. */
export function wallClockSec(start?: string | null, end?: string | null): number | null {
  if (!start || !end) return null
  const a = Date.parse(start)
  const b = Date.parse(end)
  if (!Number.isFinite(a) || !Number.isFinite(b) || b < a) return null
  return (b - a) / 1000
}

/** A child tool or progress message can arrive long before the child ends.
 * Only a parent message can use its creation timestamp as the completion. */
export function replyTiming(metadata?: ChatMessageMetadata) {
  const valid = (stamp?: string) => stamp && Number.isFinite(Date.parse(stamp)) ? stamp : ''
  const start = valid(metadata?.execution?.startedAt) || valid(metadata?.startedAt)
  const end = valid(metadata?.endedAt) || (metadata?.isSubagent ? '' : valid(metadata?.createdAt) || valid(metadata?.at))
  const ms = metadata?.durationMs
  const sec = ms != null && Number.isFinite(ms) && ms > 0 ? ms / 1000 : wallClockSec(start, end)
  const duration = ms === 0 ? '0s' : sec == null ? '' : fmtTurnElapsed(sec)
  return { start, end, duration }
}

/**
 * Compact duration for usage KPI main values (Demo-aligned).
 * 0 → "0s"; ≥1h → two decimals + "h" (3703→1.03h); else one decimal + "m" (3458→57.6m).
 */
export function fmtCompactDuration(sec: number): string {
  if (sec == null || !Number.isFinite(sec)) return '—'
  const n = Math.max(0, sec)
  if (n === 0) return '0s'
  if (n >= 3600) return `${(n / 3600).toFixed(2)}h`
  return `${(n / 60).toFixed(1)}m`
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GiB`
}

export function relTime(iso: string): string {
  if (!iso) return ''
  const diff = (Date.now() - new Date(iso).getTime()) / 1000
  if (diff < 60) return i18n.global.t('common.relTime.justNow')
  if (diff < 3600) {
    return i18n.global.t('common.relTime.minutesAgo', { n: Math.floor(diff / 60) })
  }
  if (diff < 86400) {
    return i18n.global.t('common.relTime.hoursAgo', { n: Math.floor(diff / 3600) })
  }
  return i18n.global.t('common.relTime.daysAgo', { n: Math.floor(diff / 86400) })
}

export function formatUnreadBadge(n: number): string {
  if (n <= 0) return ''
  if (n >= 99) return '99+'
  return String(n)
}
