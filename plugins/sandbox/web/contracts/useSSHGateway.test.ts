// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resetSSHGatewayForTest, useSSHGateway } from './useSSHGateway'

describe('useSSHGateway', () => {
  beforeEach(() => resetSSHGatewayForTest())
  afterEach(() => vi.unstubAllGlobals())

  it('caches the status, shares in-flight loads and refreshes on demand', async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ enabled: true, port: 2222 }), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    vi.stubGlobal('fetch', fetchMock)
    const { info, load } = useSSHGateway()
    const [a, b] = await Promise.all([load(), load()])
    expect(a).toEqual({ enabled: true, port: 2222 })
    expect(b).toBe(a)
    expect(info.value).toEqual({ enabled: true, port: 2222 })
    await load()
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await load(true)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('treats a failed lookup as disabled', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 500, headers: { 'Content-Type': 'application/json' } })))
    const { info, load } = useSSHGateway()
    expect(await load()).toEqual({ enabled: false })
    expect(info.value).toEqual({ enabled: false })
  })
})
