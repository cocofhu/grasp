import { describe, expect, it } from 'vitest'
import { MAX_AGENT_TOOLS, hasFailedTool, partsFromAcp, sameParts, sameTools, timelineBlocks, timelineFolds, toolsFromAcp } from './acpTools'

describe('toolsFromAcp', () => {
  it('keeps tool_call rows in order with name and status only', () => {
    expect(
      toolsFromAcp([
        { kind: 'thought', title: 'x' },
        { kind: 'tool_call', title: 'read_file', status: 'completed' },
        { kind: 'tool_call', title: '' },
        { kind: 'plan', title: 'p' },
        { kind: 'tool_call', title: 'Shell' },
      ]),
    ).toEqual([{ title: 'read_file', status: 'completed' }, { title: 'Shell' }])
  })

  it('handles missing input and caps the list', () => {
    expect(toolsFromAcp(undefined)).toEqual([])
    const many = Array.from({ length: MAX_AGENT_TOOLS + 3 }, () => ({ kind: 'tool_call' as const, title: 't' }))
    expect(toolsFromAcp(many)).toHaveLength(MAX_AGENT_TOOLS)
  })
})

describe('sameTools', () => {
  it('compares title and status', () => {
    expect(sameTools(undefined, [])).toBe(true)
    expect(sameTools([{ title: 'a' }], [{ title: 'a', status: '' }])).toBe(true)
    expect(sameTools([{ title: 'a', status: 'running' }], [{ title: 'a', status: 'completed' }])).toBe(false)
    expect(sameTools([{ title: 'a' }], [{ title: 'b' }])).toBe(false)
    expect(sameTools([{ title: 'a' }], [])).toBe(false)
  })
})

describe('partsFromAcp', () => {
  it('takes the last timeline of the open row', () => {
    const parts = partsFromAcp([
      { kind: 'timeline', parts: [{ kind: 'message', text: 'old' }] },
      { kind: 'message' },
      { kind: 'timeline', parts: [{ kind: 'thought', text: 't' }, { kind: 'tool', title: 'Read' }] },
    ])
    expect(parts).toEqual([{ kind: 'thought', text: 't' }, { kind: 'tool', title: 'Read' }])
  })

  it('ignores timelines sealed before a segment and empty ones', () => {
    expect(partsFromAcp([{ kind: 'timeline', parts: [{ kind: 'message', text: 'a' }] }, { kind: 'segment' }, { kind: 'message' }])).toBeUndefined()
    expect(partsFromAcp([{ kind: 'timeline', parts: [] }])).toBeUndefined()
    expect(partsFromAcp([{ kind: 'timeline' }])).toBeUndefined()
    expect(partsFromAcp(undefined)).toBeUndefined()
  })

  it('copies parts so the row never aliases the snapshot', () => {
    const src = [{ kind: 'message' as const, text: 'a' }]
    const out = partsFromAcp([{ kind: 'timeline', parts: src }])!
    out[0]!.text = 'b'
    expect(src[0]!.text).toBe('a')
  })
})

describe('sameParts', () => {
  it('compares every rendered field', () => {
    expect(sameParts(undefined, [])).toBe(true)
    expect(sameParts([{ kind: 'tool', title: 'a', status: 'running' }], [{ kind: 'tool', title: 'a', status: 'running' }])).toBe(true)
    expect(sameParts([{ kind: 'tool', title: 'a', status: 'running' }], [{ kind: 'tool', title: 'a', status: 'completed' }])).toBe(false)
    expect(sameParts([{ kind: 'tool', title: 'a' }], [{ kind: 'tool', title: 'a', output: 'x' }])).toBe(false)
    expect(sameParts([{ kind: 'message', text: 'a' }], [])).toBe(false)
    expect(sameParts([{ kind: 'tool', title: 'a' }], [{ kind: 'tool', title: 'a', durationMs: 1200 }])).toBe(false)
    expect(sameParts([{ kind: 'steer', text: 'a', imageURLs: ['data:image/png;base64,A'] }], [{ kind: 'steer', text: 'a', imageURLs: ['data:image/png;base64,B'] }])).toBe(false)
    expect(sameParts([{ kind: 'steer', text: 'a' }], [{ kind: 'steer', text: 'a', createdAt: '2026-10-28T08:01:00Z' }])).toBe(false)
  })
})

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

describe('hasFailedTool', () => {
  it('is true only when a tool step failed', () => {
    expect(hasFailedTool(undefined)).toBe(false)
    expect(hasFailedTool([{ kind: 'message', text: 'failed' }])).toBe(false)
    expect(hasFailedTool([{ kind: 'tool', title: 'Read', status: 'completed' }])).toBe(false)
    expect(hasFailedTool([{ kind: 'tool', title: 'Shell', status: 'FAILED' }])).toBe(true)
  })
})

describe('steer parts', () => {
  it('are their own blocks and make a settled reply fold', () => {
    const parts = [{ kind: 'message' as const, text: 'a' }, { kind: 'steer' as const, text: 'b' }, { kind: 'steer' as const, text: ' ' }]
    expect(timelineBlocks(parts).map((b) => b.kind)).toEqual(['message', 'steer'])
    expect(timelineFolds(parts)).toBe(true)
    expect(timelineFolds([{ kind: 'message', text: 'a' }])).toBe(false)
  })

  it('keeps an image-only steer block', () => {
    expect(timelineBlocks([{ kind: 'steer', text: '', imageURLs: ['data:image/png;base64,A'] }])).toMatchObject([
      { kind: 'steer', text: '', imageURLs: ['data:image/png;base64,A'] },
    ])
  })
})
