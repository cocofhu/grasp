import { describe, expect, it } from 'vitest'
import { conversationBootPhase } from './conversationBoot'

describe('conversationBootPhase', () => {
  it.each([
    ['running', 1],
    ['UP', 1],
    ['not_found', 0],
  ] as const)('reports workspace preparation when the container is ready (%s)', (containerStatus, phase) => {
    expect(conversationBootPhase({ status: 'starting', sandbox: { id: 1, name: 'Sandbox', keepAlive: false, hasCodeServer: false, connected: false, status: 'creating', containerStatus } })).toBe(phase)
  })
})
