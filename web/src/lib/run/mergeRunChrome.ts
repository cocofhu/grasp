import type { Artifact, Run } from '@/lib/shared/types'
import { artifactFingerprint } from '@/lib/run/reactArtifactPreview'

export function artifactsListFingerprint(arts: Artifact[] | undefined): string {
  if (!arts?.length) return ''
  return arts.map((a) => `${a.name}:${artifactFingerprint(a)}`).join('|')
}

/** Poll the canvas, actions and authorization independently of the Solo conversation. */
export function runChromeFingerprint(run: Run): string {
  const nodeRuns = Object.entries(run.nodeRuns || {})
    .map(([k, v]) => `${k}:${v.status}:${v.durationSec ?? ''}:${v.startedAt || ''}`)
    .sort()
    .join(',')
  const exec = Object.entries(run.nodeExecutions || {})
    .map(([k, list]) => `${k}:${list.length}:${list.map(n => [n.visitId, n.iteration, n.status, n.durationSec].join(':')).join('/')}`)
    .sort()
    .join(',')
  return [
    run.status,
    String(run.progress ?? ''),
    run.startedAt,
    String(run.durationSec ?? ''),
    run.currentNodeLabel || '',
    nodeRuns,
    exec,
    artifactsListFingerprint(run.artifacts),
    run.workflowSession?.id,
    run.workflowSession?.canWrite,
    run.workflowSession?.confirmNodeId,
    JSON.stringify(run.workflowSession?.transcript),
    run.error || '',
    run.failedNode || '',
  ].join('#')
}

export function runSnapshotUnchanged(current: Run, snapshot: Run): boolean {
  return current.id === snapshot.id && runChromeFingerprint(current) === runChromeFingerprint(snapshot)
}
