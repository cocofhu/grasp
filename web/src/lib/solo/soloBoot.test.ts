import { describe, expect, it } from 'vitest'
import { soloBootPhase } from './soloBoot'

describe('soloBootPhase', () => {
  it.each([
    ['running', 1],
    ['UP', 1],
    ['not_found', 0],
  ] as const)('reports workspace preparation when the container is ready (%s)', (containerStatus, phase) => {
    expect(soloBootPhase({ status: 'starting', sandbox: { status: 'creating', containerStatus } })).toBe(phase)
  })
})
