import { describe, expect, it } from 'vitest'
import { timelineBlocks, timelineFolds } from './acpTools'

describe('timelineBlocks', () => {
  it('folds consecutive tools and keeps text runs in order', () => {
    const blocks = timelineBlocks([
      { kind: 'thought', text: 'look' },
      { kind: 'tool', title: 'Shell', status: 'completed', summary: 'ls', input: 'i', output: 'o' },
      { kind: 'tool' },
      { kind: 'message', text: 'found' },
      { kind: 'message', text: '   ' },
      { kind: 'tool', title: 'Read' },
    ])
    expect(blocks.map((b) => b.kind)).toEqual(['thought', 'tools', 'message', 'tools'])
    expect(blocks[1]).toMatchObject({
      tools: [{ title: 'Shell', status: 'completed', summary: 'ls', input: 'i', output: 'o' }, { title: 'tool' }],
      last: false,
    })
    expect(blocks[2]).toMatchObject({ text: 'found', index: 3 })
    expect(blocks.map((b) => b.last)).toEqual([false, false, false, true])
    expect(new Set(blocks.map((b) => b.key)).size).toBe(4)
    expect(timelineBlocks(undefined)).toEqual([])
  })
})

describe('timelineFolds', () => {
  it('folds thoughts, tools, and extra messages, and leaves a single message bare', () => {
    expect(timelineFolds([{ kind: 'message', text: 'only' }])).toBe(false)
    expect(timelineFolds([{ kind: 'thought', text: 'hmm' }])).toBe(true)
    expect(timelineFolds([{ kind: 'tool', title: 'Read' }])).toBe(true)
    expect(timelineFolds([{ kind: 'message', text: 'a' }, { kind: 'message', text: 'b' }])).toBe(true)
    expect(timelineFolds(undefined)).toBe(false)
  })
})

describe('timelineBlocks tool duration', () => {
  it('carries durationMs onto the tool', () => {
    const [b] = timelineBlocks([{ kind: 'tool', title: 'Shell', durationMs: 4200 }, { kind: 'tool', title: 'Read' }])
    expect(b).toMatchObject({ kind: 'tools', tools: [{ title: 'Shell', durationMs: 4200 }, { title: 'Read' }] })
  })
})

describe('steer parts', () => {
  it('are their own blocks and make a settled reply fold', () => {
    const parts = [{ kind: 'message' as const, text: 'a' }, { kind: 'steer' as const, text: 'b' }, { kind: 'steer' as const, text: ' ' }]
    expect(timelineBlocks(parts).map((b) => b.kind)).toEqual(['message', 'steer'])
    expect(timelineFolds(parts)).toBe(true)
    expect(timelineFolds([{ kind: 'message', text: 'a' }])).toBe(false)
  })

  it('keeps each steer timestamp with its own message, including older steers without a time', () => {
    const createdAt = '2026-10-28T08:01:09.123456789Z'
    const blocks = timelineBlocks([{ kind: 'steer', text: 'one', createdAt }, { kind: 'steer', text: 'two' }])
    expect(blocks).toMatchObject([{ text: 'one', createdAt }, { text: 'two' }])
    expect(blocks.map((block) => block.kind === 'steer' && block.createdAt)).toEqual([createdAt, undefined])
  })

  it('keeps an image-only steer block', () => {
    expect(timelineBlocks([{ kind: 'steer', text: '', imageURLs: ['data:image/png;base64,A'] }])).toMatchObject([
      { kind: 'steer', text: '', imageURLs: ['data:image/png;base64,A'] },
    ])
  })
})
