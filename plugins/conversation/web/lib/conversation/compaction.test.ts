import { describe, expect, it } from 'vitest'
import { readCompaction } from '../../contracts/chatCommands'
import { compactStates, emptyAgentTurn, turnsFromMessages } from './acpTurn'
import { reconcileTranscript } from './conversationMessageSync'
import type { ConversationMessage } from '@/plugins/api/transport/apiTypes'

const marker: ConversationMessage = {
  id: 'm', role: 'system', sessionId: 's', content: '/compact', status: 'context_compact', createdAt: '', sender: 'alice',
}
const event = { type: 'context_compaction', opId: 'm', mode: 'native', state: 'running' }
const history = (...messages: ConversationMessage[]) => turnsFromMessages(messages, () => '', 'tool')

describe('compaction history', () => {
  it('does not mistake queue admission or a running marker for a terminal reply', () => {
    const saved = history({ ...marker, events: [event] })
    const live = emptyAgentTurn('live:m', true)
    live.turnSeq = 1
    const open = reconcileTranscript(saved, [live], [], 'm', 'm')
    expect(open.settled).toBe(false)
    expect(open.turns.at(-1)?.turnSeq).toBe(1)
    const done = history({ ...marker, events: [{ ...event, state: 'completed', trimmed: true, beforeTokens: 0, afterTokens: 9 }, { op: 'event' }] })
    const closed = reconcileTranscript(done, open.turns, [], 'm', 'm')
    expect(closed.settled).toBe(true)
    expect(closed.turns).toHaveLength(1)
    expect(closed.turns[0]).toMatchObject({ sender: 'alice', compaction: { trimmed: true, beforeTokens: 0, afterTokens: 9 } })
  })
  it('requires the correct owner and a known outcome, and treats missing counts as missing', () => {
    expect(readCompaction(event, 'other')).toBeUndefined()
    expect(readCompaction({ ...event, state: 'unsupported' }, 'm')?.state).toBe('unknown')
    expect(readCompaction({ ...event, state: 'completed', beforeTokens: -1 }, 'm')?.beforeTokens).toBeUndefined()
    expect(readCompaction({ ...event, mode: 'excerpt', state: 'applied' }, 'm')?.state).toBe('excerpt')
    for (const state of ['failed', 'cancelled', 'skipped', 'unknown']) {
      expect(readCompaction({ ...event, state }, 'm')?.state).toBe(state)
    }
  })
  it('keeps legacy history readable and never infers application for an explicit pending excerpt', () => {
    const reply: ConversationMessage = { id: 'reply', role: 'assistant', sessionId: 's', status: 'ok', content: 'done', createdAt: '' }
    expect(compactStates(history(marker)).get('s:m')).toBe('pending')
    expect(compactStates(history(marker, reply)).get('s:m')).toBe('applied')
    expect(compactStates(history({ ...marker, events: [{ ...event, mode: 'excerpt', state: 'pending' }] }, reply)).get('s:m')).toBe('pending')
    expect(compactStates(history(marker, { ...marker, id: 'new', status: 'context_new' })).get('s:m')).toBe('superseded')
  })
})
