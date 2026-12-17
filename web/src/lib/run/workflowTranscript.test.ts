import { describe, expect, it } from 'vitest'
import { emptyAgentTurn, type SoloTurn } from '@/lib/solo/acpTurn'
import type { Run } from '@/lib/shared/types'
import { activeNodeLabel, workflowGroups } from './workflowTranscript'

const translate = (key: string, { name }: Record<string, string | number>) => key + ':' + name
const visit = { nodeId: 'ask', visitId: 7 }
function example() {
  return {
    id: 'run', status: 'running', nodes: [{ id: 'ask', label: 'Ask', type: 'agent' }],
    workflowSession: { id: 'session', canWrite: false, transcript: {
      ...visit, turns: { question: visit, confirm: { ...visit, control: true }, retry: visit, again: { ...visit, control: true } },
    } },
  } as unknown as Run
}
function user(id: string): SoloTurn {
  return { ...emptyAgentTurn('u:' + id, false), role: 'user', text: 'Confirm & continue' }
}
const agent = (id: string) => emptyAgentTurn('live:' + id, true)
const groups = (run: Run, turns: SoloTurn[]) => workflowGroups(run, turns, new Map(), translate)

describe('workflow transcript', () => {
  it('leaves an unscoped conversation intact and uses the active node label for scoped conversations', () => {
    const run = example()
    expect(activeNodeLabel(run)).toBe('Ask')
    delete run.workflowSession
    expect(activeNodeLabel(run)).toBeUndefined()
    const raw = [user('confirm'), agent('confirm')]
    expect(groups(run, raw)).toEqual([{ id: 'chat', rows: raw }])
  })

  it('does not borrow status from an unrelated visit when its execution has not arrived', () => {
    const run = example()
    run.nodeExecutions = { ask: [{ ...visit, visitId: 6, iteration: 1, status: 'failed', durationSec: 93 }] }
    run.workflowSession!.transcript!.visitId++
    const [pending] = groups(run, [user('question')])
    expect(pending).toMatchObject({ label: 'Ask', failed: false, completed: false })
    expect(pending?.detail).toBeUndefined()
  })

  it('keeps a retry and failed Agent response accessible without rendering either control bubble', () => {
    const failed = { ...agent('confirm'), streaming: false, status: 'failed', error: 'Failed to save' }
    const rows = [user('question'), user('confirm'), failed, user('retry'), user('again'), agent('again')]
    const parts = groups(example(), rows)
    expect(new Set(parts.map(p => p.id)).size).toBe(4)
    expect(parts.flatMap(p => p.rows.map(row => row.id))).toEqual(['u:question', 'live:confirm', 'u:retry', 'live:again'])
    expect(parts[1]?.collapsed).toBe(false)
    expect(parts[3]?.collapsed).toBe(true)
  })

  it('allows answering an active question and preserves notices and a pending local send', () => {
    const ask = { ...agent('confirm'), streaming: false, questions: [{ id: 'q', prompt: 'Pick one', options: [] }] }
    const notice: SoloTurn = { ...user('notice'), role: 'system' }
    const parts = groups(example(), [user('confirm'), ask, notice, user('local')])
    expect(parts[0]?.collapsed).toBe(false)
    expect(parts.flatMap(p => p.rows)).toEqual([ask, notice, user('local')])
  })

  it('uses visit status and keeps real user text even if it matches a control label', () => {
    const run = example()
    run.nodeExecutions = { ask: [{ ...visit, iteration: 1, status: 'failed' }] } as Run['nodeExecutions']
    run.workflowSession!.transcript!.visitId++
    const turns = [user('question'), agent('question'), user('confirm'), agent('confirm')]
    const folded = groups(run, turns)
    expect(folded).toHaveLength(1)
    expect(folded[0]).toMatchObject({ collapsed: true, failed: true })
    const [opened] = workflowGroups(run, turns, new Map([['7', true]]), translate)
    expect(opened?.collapsed).toBe(false)
    expect(opened?.rows.map(r => r.id)).toEqual(['u:question', 'live:question', 'live:confirm'])
  })
})
