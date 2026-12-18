export interface SessionEvent {
  id: string
  status: 'completed' | 'failed'
  title?: string
  startedAt?: string
  durationSec?: number
}

export function notification(row: SessionEvent) {
  const startedAt = row.startedAt || '2026-08-10T12:00:00Z'
  return {
    sessionId: row.id,
    status: row.status,
    title: row.title || row.id,
    titleNeutral: !row.title,
    startedAt,
    finishedApprox: new Date(Date.parse(startedAt) + 1000 * (row.durationSec ?? 1)).toISOString(),
  }
}
