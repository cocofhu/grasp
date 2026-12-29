import { describe, expect, it } from 'vitest'
import { sandboxDisplayState, sandboxLifecycle, sandboxManagementAllowed, type SandboxDisplayInput } from './sandboxDisplayState'

const base: SandboxDisplayInput = { status: 'running', sandboxStatus: 'running', paused: false, waking: false, busy: false, queued: 0 }

describe('sandboxDisplayState', () => {
  it.each([
    [{ status: 'starting', sandboxStatus: 'pulling' }, { kind: 'preparing', tone: 'pending', action: null, step: 'pulling' }],
    [{ status: 'starting', sandboxStatus: 'creating' }, { kind: 'preparing', step: 'creating' }],
    [{ status: 'starting', sandboxStatus: 'running' }, { kind: 'running', connection: 'starting', action: null }],
    [{}, { kind: 'running', tone: 'ok', action: null }],
    [{ busy: true }, { kind: 'busy', tone: 'ok', action: null }],
    [{ queued: 2 }, { kind: 'busy', action: null }],
    [{ paused: true }, { kind: 'paused', tone: 'idle', action: 'wake' }],
    [{ paused: true, waking: true }, { kind: 'waking', tone: 'pending', action: null }],
    [{ sandboxStatus: 'error' }, { kind: 'error', tone: 'err', connection: 'error', action: null }],
    [{ status: 'closing' }, { kind: 'running', connection: 'closing', action: null }],
    [{ sandboxStatus: 'stopped', paused: true }, { kind: 'paused', tone: 'idle', action: 'wake' }],
    [{ status: 'closed', busy: true }, { kind: 'running', tone: 'ok', connection: 'closed', action: 'restart' }],
    [{ status: 'error' }, { kind: 'running', tone: 'ok', connection: 'chatError', action: 'restart' }],
    [{ sandboxStatus: 'stopped', status: 'closed' }, { kind: 'stopped', connection: 'closed', action: 'restart' }],
    [{ sandboxStatus: 'stopped', containerStatus: 'not_found' }, { kind: 'stopped', connection: 'stopped', action: null }],
    [{ sandboxStatus: 'saving' }, { kind: 'saving', connection: 'saving', action: null }],
    [{ sandboxStatus: 'resuming' }, { kind: 'waking', action: null }],
    [{ sandboxStatus: 'deleting' }, { kind: 'deleting', connection: 'deleting', action: null }],
    [{ sandboxStatus: undefined }, { kind: 'unknown', connection: 'unknown', action: null }],
    [{ sandboxStatus: 'future-state', busy: true }, { kind: 'unknown', connection: 'unknown', action: null }],
    [{ containerStatus: 'unknown', busy: true }, { kind: 'unknown', connection: 'unknown' }],
    [{ containerStatus: 'stopped' }, { kind: 'stopped', connection: 'stopped' }],
    [{ containerStatus: 'exited' }, { kind: 'stopped', connection: 'stopped' }],
    [{ containerStatus: 'not_found' }, { kind: 'error', connection: 'error' }],
    [{ containerStatus: 'error' }, { kind: 'error', connection: 'error' }],
    [{ containerStatus: 'pending' }, { kind: 'preparing', connection: 'preparing' }],
  ])('%o maps to %o', (patch, want) => {
    const got = sandboxDisplayState({ ...base, ...patch } as SandboxDisplayInput)
    expect(got).toMatchObject(want)
  })

  it('names a preparing step only while pulling or creating', () => {
    expect(sandboxDisplayState({ ...base, status: 'starting', sandboxStatus: 'running' })).not.toHaveProperty('step')
  })
})

describe('sandboxManagementAllowed', () => {
  it('reserves raw controls for the owner of a shared chat', () => {
    const session = { userId: 'alice', shared: true }
    expect(sandboxManagementAllowed(null, 'alice')).toBe(false)
    expect(sandboxManagementAllowed(session)).toBe(false)
    expect(sandboxManagementAllowed(session, 'bob')).toBe(false)
    expect(sandboxManagementAllowed(session, 'alice')).toBe(true)
    expect(sandboxManagementAllowed({ userId: 'alice' })).toBe(true)
  })
})

describe('sandboxLifecycle', () => {
  const destroyAt = '2026-11-25T20:00:00Z'

  it('counts down an idle E2B sandbox', () => {
    const got = sandboxLifecycle({ sandbox: { id: 1, name: 'a', status: 'running', keepAlive: false, connected: true, hasCodeServer: true, recoveryKind: 'snapshot', destroyAt, modelActiveAt: '2026-11-25T14:00:00Z' } })
    expect(got).toMatchObject({ kind: 'snapshot', reclaim: 'countdown', connections: 0 })
    expect(got.destroyAt?.toISOString()).toBe('2026-11-25T20:00:00.000Z')
    expect(got.modelActiveAt?.toISOString()).toBe('2026-11-25T14:00:00.000Z')
  })

  it('reports why there is no countdown', () => {
    const sb = { id: 1, name: 'a', status: 'running', keepAlive: false, connected: true, hasCodeServer: true }
    expect(sandboxLifecycle({ sandbox: { ...sb, recoveryKind: 'files' } }).reclaim).toBe('exempt')
    expect(sandboxLifecycle({ sandbox: sb, idleReclaimExempt: true })).toMatchObject({ kind: 'files', reclaim: 'exempt' })
    expect(sandboxLifecycle({ sandbox: { ...sb, recoveryKind: 'snapshot', keepAlive: true } }).reclaim).toBe('keepAlive')
    expect(sandboxLifecycle({ sandbox: { ...sb, recoveryKind: 'snapshot', externalSessions: 2 } })).toMatchObject({ reclaim: 'connected', connections: 2 })
    expect(sandboxLifecycle({ sandbox: { ...sb, destroyAt: 'not a date' } })).toMatchObject({ kind: 'unknown', reclaim: 'none' })
    expect(sandboxLifecycle({})).toMatchObject({ kind: 'unknown', reclaim: 'none', connections: 0 })
  })
})
