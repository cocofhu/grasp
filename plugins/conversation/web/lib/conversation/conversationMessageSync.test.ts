import { describe, expect, it } from 'vitest'
import { emptyAgentTurn, type ConversationTurn } from './acpTurn'
import {
  bindTurnIdentity, matchSend, mergeQueue, reconcileTranscript, subscriptionHistory,
  type LocalSend, type ConversationQueueItem,
} from './conversationMessageSync'

const item = (id: string): ConversationQueueItem => ({ id, text: 'continue', images: [] })
const send = (localId: string): LocalSend => ({ localId, images: [], started: false })
const user = (id: string): ConversationTurn => ({ ...emptyAgentTurn('u:' + id, false), role: 'user', text: 'continue' })

describe('Conversation message sync', () => {
  it('joins an outstanding read on reconnect and requires a later verification', () => {
    const pending = Promise.resolve()
    const sync = subscriptionHistory(false, pending, null)
    expect(sync.pending).toBe(pending)
    expect(sync.fetchNow).toBe(false)
    expect(sync.needsRefresh()).toBe(true)
    expect(subscriptionHistory(false, undefined, null).fetchNow).toBe(true)
  })

  it('keeps independently identified identical sends separate in reverse acknowledgement order', () => {
    const sends = [send('one'), send('two')]
    const second = { ...item('second'), clientMessageId: 'two' }
    expect(matchSend(sends, second)).toBe(sends[1])
    sends[1]!.serverId = second.id
    const merged = mergeQueue(sends.map(s => ({ ...item(s.localId), local: true })), sends, { items: [second], active: '', busy: true })
    expect(merged.items.map(q => q.id)).toEqual(['second', 'one'])
    expect(matchSend(sends, { ...item('first'), clientMessageId: 'one' })).toBe(sends[0])
  })

  it('merges an early partial reply with the saved row without renaming any input object', () => {
    const live = { ...emptyAgentTurn('live:local', true), text: 'early output' }
    const saved = user('server')
    const bound = bindTurnIdentity([saved, user('local'), live], 'local', { ...send('local'), serverId: 'server' })
    expect(bound.activeId).toBe('server')
    expect(bound.turns.map(row => row.id)).toEqual(['u:server', 'live:server'])
    expect(bound.turns[1]).toMatchObject({ text: 'early output', turnId: 'server' })
    expect(live.id).toBe('live:local')
  })

  it('fills a missing delivery before a later live copy of the same revision without retiring the stream early', () => {
    const a = { deliveryId: 'a', artifactId: 'file', revision: 1, kind: 'text' as const, name: 'same.txt', sizeBytes: 4, caption: 'same' }
    const b = { ...a, deliveryId: 'b' }
    const live = { ...emptyAgentTurn('live:id', true), turnId: 'id', files: [b] }
    const saved = { ...emptyAgentTurn('a:reply:id', false), turnId: 'id', files: [a, b] }
    const filled = reconcileTranscript([user('id'), saved], [live], [], 'id', 'id')
    expect(filled.turns[1]?.files).toEqual([a, b])
    const partial = { ...saved, finalized: true, files: [a] }
    const retry = reconcileTranscript([user('id'), partial], [{ ...live, turnSeq: 7, files: [a, b] }], [], 'id', 'id')
    expect(retry.settled).toBe(false)
    expect(retry.turns[1]?.files).toEqual([a, b])
    const done = reconcileTranscript([user('id'), { ...saved, finalized: true }], retry.turns, [], 'id', 'id')
    expect(done.settled).toBe(true)
    expect(done.turns[1]?.files).toEqual([a, b])
  })

  it('pairs a reply across a system notice by turn ID even next to an identical prompt', () => {
    const live = { ...emptyAgentTurn('live:second', true), turnSeq: 1, text: 'Hello' }
    const notice = { ...emptyAgentTurn('s:notice', false), role: 'system' as const }
    const first = { ...emptyAgentTurn('a:first', false), turnId: 'first', text: 'earlier', finalized: true }
    const partial = { ...emptyAgentTurn('a:second', false), turnId: 'second' }
    const rows = [user('first'), user('second'), first, notice]
    const during = reconcileTranscript([...rows, partial], [user('second'), live], [], 'second', 'second')
    expect(during.turns.map(t => t.id)).toEqual(['u:first', 'u:second', 'a:first', 's:notice', 'live:second'])
    expect(during.turns.at(-1)?.text).toBe('Hello')
    expect(during.settled).toBe(false)
    const saved = [...rows, { ...partial, finalized: true, text: 'Hello, world' }]
    const final = reconcileTranscript(saved, during.turns, [], 'second', 'second')
    expect(final.settled).toBe(true)
    expect(final.turns).toEqual(saved)
  })

  it.each(['stopped', 'failed'])('retains %s output without carrying a settled send into the next recovery', status => {
    const live = { ...emptyAgentTurn('live:id', false), text: 'partial output' }
    const saved = [user('id'), { ...emptyAgentTurn('a:reply:id', false), turnId: 'id', status, error: 'interrupted', finalized: true }]
    const sends = [{ ...send('local'), serverId: 'id', started: true }]
    const done = reconcileTranscript(saved, [user('id'), live], sends, '', '')
    expect(done.pending).toEqual([])
    expect(done.turns[1]).toMatchObject({ text: live.text, status, error: 'interrupted' })
    expect(reconcileTranscript(saved, done.turns, [], '', '').turns).toEqual(done.turns)
  })

  it('lets a completed reply displace an empty placeholder but never a confirmed or partial stream', () => {
    const saved = [user('id'), { ...emptyAgentTurn('a:reply:id', false), text: 'saved' }]
    const visible = [user('id'), emptyAgentTurn('live:id', true)]
    const sends = [{ ...send('local'), serverId: 'id' }]
    const done = reconcileTranscript(saved, visible, sends, 'id', '')
    expect(done.turns).toEqual(saved)
    expect(done.pending).toEqual([])
    expect(done.settled).toBe(true)
    expect(reconcileTranscript(saved, visible, sends, 'id', 'id').settled).toBe(false)
    visible[1]!.text = 'live stream'
    const active = reconcileTranscript(saved, visible, sends, 'id', '')
    expect(active.settled).toBe(false)
    expect(active.turns[1]?.text).toBe('live stream')
  })
})
