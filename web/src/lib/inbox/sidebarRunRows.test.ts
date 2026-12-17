import { describe, expect, it } from 'vitest'
import type { Run } from '@/lib/shared/types'
import { autoProcessNodeName, isAutoProcessNode, isAutoProcessRun, keepRowOrder, pinRunId, runRowFromRun, sidebarAutoNodeName, sidebarRunGroup } from './sidebarRunRows'

const run = (id: string, over: Partial<Run> = {}): Run =>
  ({
    id,
    workflowId: 'wf-1',
    workflowName: 'wf',
    title: `运行 ${id}`,
    status: 'running',
    trigger: 'manual',
    startedAt: 'T0',
    durationSec: 0,
    progress: 0,
    ...over,
  }) as Run
describe('runRowFromRun', () => {
  it('keeps the run title and falls back to the current node label', () => {
    expect(runRowFromRun(run('r', { currentNodeLabel: '排队' }))).toMatchObject({ runId: 'r', runTitle: '运行 r', label: '排队', nodeId: '' })
  })
})

describe('keepRowOrder', () => {
  it('keeps shown runs in place and slots new runs where they arrive', () => {
    const rows = (ids: string[]) => ids.map((runId) => ({ runId }))
    expect(keepRowOrder(rows(['y', 'x']), ['x', 'y']).map((r) => r.runId)).toEqual(['x', 'y'])
    expect(keepRowOrder(rows(['n', 'y', 'x']), ['x', 'y']).map((r) => r.runId)).toEqual(['n', 'x', 'y'])
    expect(keepRowOrder(rows(['a', 'b']), []).map((r) => r.runId)).toEqual(['a', 'b'])
  })
})

describe('isAutoProcessNode', () => {
  const node = (over: Record<string, unknown>) =>
    ({ id: 'n', name: '实现', iteration: 1, kind: 'agent', mode: 'auto', state: 'running', ...over }) as never

  it('is an automatic agent that is running, stopping, or entering', () => {
    expect(isAutoProcessNode(node({}))).toBe(true)
    expect(isAutoProcessNode(node({ state: 'stopping' }))).toBe(true)
    expect(isAutoProcessNode(node({ state: 'entering' }))).toBe(true)
    expect(isAutoProcessNode(node({ state: 'entering', mode: 'manual' }))).toBe(false)
    expect(isAutoProcessNode(node({ state: 'waiting_human' }))).toBe(false)
    expect(isAutoProcessNode(node({ mode: 'manual' }))).toBe(false)
    expect(isAutoProcessNode(node({ kind: 'takeover', mode: 'manual', state: 'stopping' }))).toBe(false)
    expect(isAutoProcessNode(node({ kind: 'clarify', mode: 'manual', state: 'running' }))).toBe(false)
    expect(isAutoProcessNode(node({ kind: 'gate', mode: 'manual', state: 'waiting_human' }))).toBe(false)
    expect(isAutoProcessNode(null)).toBe(false)
  })

  it('reads the node name only for an automatic row, and skips a blank name', () => {
    const asRun = (currentNode?: Record<string, unknown>) => ({ id: 'r', currentNode }) as never
    expect(isAutoProcessRun(asRun(node({})))).toBe(true)
    expect(autoProcessNodeName(asRun(node({ name: '实现' })))).toBe('实现')
    expect(autoProcessNodeName(asRun(node({ name: '  ' })))).toBe('')
    expect(autoProcessNodeName(asRun(node({ kind: 'takeover', mode: 'manual', state: 'stopping', name: '接管' })))).toBe('')
    expect(autoProcessNodeName(asRun())).toBe('')
  })
})

describe('sidebar handoff group', () => {
  const human = { id: 'r', currentNode: { id: 'clarify', name: '澄清', iteration: 1, kind: 'clarify', mode: 'manual', state: 'waiting_human' } } as never
  const claim = { fromNodeId: 'clarify', confirmedAuto: true, autoNodeId: 'impl', autoNodeName: '实现' }

  it('groups a not-yet-started automatic successor from the list alone', () => {
    const entering = {
      id: 'r',
      status: 'waiting_human',
      currentNode: { id: 'impl', name: '实现', iteration: 0, kind: 'agent', mode: 'auto', state: 'entering' },
    } as never
    expect(sidebarRunGroup(entering, null)).toBe('auto')
    expect(sidebarAutoNodeName(entering, null)).toBe('实现')
    expect(sidebarRunGroup(human, null)).toBe('running')
    expect(sidebarAutoNodeName(human, null)).toBe('')
    const ended = { id: 'r', status: 'completed' } as never
    expect(sidebarRunGroup(ended, null)).toBe('running')
    expect(isAutoProcessRun(ended)).toBe(false)
  })

  it('counts a settled automatic handoff before the snapshot is running', () => {
    expect(sidebarRunGroup(human, claim)).toBe('auto')
    expect(sidebarAutoNodeName(human, claim)).toBe('实现')
    expect(sidebarRunGroup(human, { ...claim, confirmedAuto: false })).toBe('running')
    expect(sidebarAutoNodeName(human, null)).toBe('')
  })

  it('keeps the snapshot name once the automatic node is running, and leaves when the snapshot moved on', () => {
    const running = { id: 'r', currentNode: { id: 'impl', name: '实现', iteration: 1, kind: 'agent', mode: 'auto', state: 'running' } } as never
    expect(sidebarRunGroup(running, null)).toBe('auto')
    expect(sidebarAutoNodeName(running, claim)).toBe('实现')
    const review = { id: 'r', currentNode: { id: 'impl', name: '实现', iteration: 1, kind: 'review', mode: 'manual', state: 'waiting_human' } } as never
    expect(sidebarRunGroup(review, claim)).toBe('running')
    const laterAuto = { id: 'r', currentNode: { id: 'impl', name: '实现', iteration: 1, kind: 'agent', mode: 'auto', state: 'busy' } } as never
    expect(sidebarRunGroup(laterAuto, claim)).toBe('auto')
  })

  it('keeps a confirmed automatic handoff on every snapshot that has not landed on a person', () => {
    const snapshots = [
      human,
      { id: 'r' },
      { id: 'r', currentNode: null },
      { id: 'r', currentNode: { id: 'impl', name: '实现', iteration: 1, kind: 'agent', mode: 'auto', state: 'starting' } },
      { id: 'r', currentNode: { id: 'impl', name: '实现' } },
      { id: 'r', currentNode: { id: 'impl', name: '实现', iteration: 1, kind: 'agent', mode: 'manual', state: 'running' } },
      { id: 'r', currentNode: { id: 'impl', name: '实现', iteration: 1, kind: 'agent', mode: 'auto', state: 'running' } },
    ]
    for (const snap of snapshots) {
      expect(sidebarRunGroup(snap as never, claim)).toBe('auto')
      expect(sidebarAutoNodeName(snap as never, claim)).toBe('实现')
    }
    const review = { id: 'r', currentNode: { id: 'review', name: '评审', iteration: 1, kind: 'review', mode: 'manual', state: 'waiting_human' } }
    const gate = { id: 'r', currentNode: { id: 'gate', name: '审批', iteration: 1, kind: 'gate', mode: 'manual', state: 'waiting_human' } }
    const clarifyNext = { id: 'r', currentNode: { id: 'ask', name: '澄清', iteration: 1, kind: 'clarify', mode: 'manual', state: 'waiting_human' } }
    const takeover = { id: 'r', currentNode: { id: 'impl', name: '实现', iteration: 1, kind: 'takeover', mode: 'manual', state: 'waiting_human' } }
    for (const snap of [review, gate, clarifyNext, takeover]) {
      expect(sidebarRunGroup(snap as never, claim)).toBe('running')
      expect(sidebarAutoNodeName(snap as never, claim)).toBe('')
    }
  })
})

describe('pinRunId', () => {
  it('reads old run:node pins as the run', () => {
    expect(pinRunId('run-1:clarify')).toBe('run-1')
    expect(pinRunId('run-1')).toBe('run-1')
  })
})
