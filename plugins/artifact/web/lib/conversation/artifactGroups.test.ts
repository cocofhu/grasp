import { describe, expect, it } from 'vitest'
import type { Artifact } from '@/plugins/api/shared/types'
import { groupBySession, sessionIdShort, sessionSectionTitle } from './artifactGroups'

function artifact(overrides: Partial<Artifact> & Pick<Artifact, 'id' | 'createdAt'>): Artifact {
  return {
    name: `${overrides.id}.json`,
    kind: 'json',
    sessionId: 'run-1',
    sizeBytes: 100,
    content: '',
    ...overrides,
  }
}

describe('groupBySession', () => {
  it('sorts session sections by latest artifact time desc', () => {
    const sections = groupBySession([
      artifact({ id: 'a1', createdAt: '2026-07-01T10:00:00Z', sessionId: 'run-old', sessionTitle: '旧 会话' }),
      artifact({ id: 'a2', createdAt: '2026-07-04T08:00:00Z', sessionId: 'run-new', sessionTitle: '新 会话' }),
      artifact({ id: 'a3', createdAt: '2026-07-03T12:00:00Z', sessionId: 'run-mid', sessionTitle: '中 会话' }),
    ])
    expect(sections.map((s) => s.sessionId)).toEqual(['run-new', 'run-mid', 'run-old'])
  })

  it('sorts items within a session by createdAt desc', () => {
    const sections = groupBySession([
      artifact({ id: 'a1', createdAt: '2026-07-01T10:00:00Z', sessionId: 'run-a' }),
      artifact({ id: 'a2', createdAt: '2026-07-04T08:00:00Z', sessionId: 'run-a' }),
    ])
    expect(sections[0].items.map((a) => a.id)).toEqual(['a2', 'a1'])
  })

  it('uses sessionIdShort when sessionTitle is empty', () => {
    expect(sessionSectionTitle('', 'abc123')).toBe('#abc123')
    expect(sessionIdShort('abc123')).toBe('#abc123')
  })

  it('trims uuid-style session ids to the first segment', () => {
    expect(sessionIdShort('conversation-388ce786-9f3d-4f6f-8d33-bd89c2820a1b')).toBe('#conversation-388ce786')
    expect(sessionIdShort('388ce786-9f3d-4f6f-8d33-bd89c2820a1b')).toBe('#388ce786')
  })

  it('returns [] for non-array without throwing', () => {
    expect(groupBySession(null as unknown as Artifact[])).toEqual([])
    expect(groupBySession({ items: [] } as unknown as Artifact[])).toEqual([])
  })
})
