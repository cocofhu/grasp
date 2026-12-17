import { describe, expect, it } from 'vitest'
import type { Run } from '@/lib/shared/types'
import { artifactsListFingerprint, runChromeFingerprint, runSnapshotUnchanged } from './mergeRunChrome'

function run(over: Partial<Run> = {}): Run {
  return {
    id: 'run-1',
    workflowId: 'wf',
    workflowName: 'wf',
    status: 'running',
    trigger: 'manual',
    startedAt: '2026-01-01T00:00:00Z',
    durationSec: 0,
    progress: 0.2,
    nodeRuns: { n1: { nodeId: 'n1', status: 'running', outputs: {} } },
    artifacts: [{ id: 'a1', name: 'plan.json', kind: 'json', nodeId: 'n1', sizeBytes: 10, createdAt: '', workflowName: '' }],
    ...over,
  } as unknown as Run
}

describe('runSnapshotUnchanged', () => {
  it('detects changes to the session binding, write access and current confirm node', () => {
    const workflowSession = { id: 's', canWrite: true, confirmNodeId: 'clarify' }
    const current = run({ workflowSession })
    expect(runSnapshotUnchanged(current, run({ workflowSession: { ...workflowSession } }))).toBe(true)
    for (const change of [{ id: 'other' }, { canWrite: false }, { confirmNodeId: undefined }]) {
      expect(runSnapshotUnchanged(current, run({ workflowSession: { ...workflowSession, ...change } }))).toBe(false)
    }
    expect(runSnapshotUnchanged(current, run())).toBe(false)
  })

  it('refreshes a visit summary when execution identity, iteration or elapsed time arrives', () => {
    const execution = { nodeId: 'n1', status: 'completed' as const }
    const current = run({ nodeExecutions: { n1: [execution] } })
    for (const change of [{ visitId: 7 }, { iteration: 2 }, { durationSec: 47 }]) {
      expect(runSnapshotUnchanged(current, run({ nodeExecutions: { n1: [{ ...execution, ...change }] } }))).toBe(false)
    }
  })

  it('detects progress and a new artifact version even when the name stays the same', () => {
    const current = run()
    const update = run({ artifacts: [{ ...current.artifacts[0], updatedAt: '2026-12-12' }] })
    expect(runChromeFingerprint(current)).toBe(runChromeFingerprint(run()))
    expect(artifactsListFingerprint(current.artifacts)).not.toBe(artifactsListFingerprint(update.artifacts))
    expect(runSnapshotUnchanged(current, update)).toBe(false)
    expect(runSnapshotUnchanged(current, run({ progress: 0.9 }))).toBe(false)
  })
})
