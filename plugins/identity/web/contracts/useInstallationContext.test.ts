// @vitest-environment happy-dom
import { nextTick } from 'vue'
import { beforeEach, describe, expect, it, vi } from 'vitest'
const mocks = vi.hoisted(() => ({ getInstallation: vi.fn() }))
vi.mock('@plugins/identity/web/contracts/client', () => ({ api: mocks }))

async function setup() {
  const { useAuth } = await import('@/plugins/api/composables/useAuth')
  const { useInstallationContext } = await import('./useInstallationContext')
  return { auth: useAuth(), context: useInstallationContext() }
}
const installation = (name = 'Studio') => ({ name, description: '', variables: [], createdAt: '', updatedAt: '' })
const tick = async () => { await nextTick(); await Promise.resolve(); await Promise.resolve(); await nextTick() }
beforeEach(() => { vi.resetModules(); mocks.getInstallation.mockReset() })

describe('installation context lifecycle', () => {
  it('waits for authentication and deduplicates concurrent consumers without guessing a default installation', async () => {
    let resolve!: (value: ReturnType<typeof installation>) => void
    mocks.getInstallation.mockReturnValue(new Promise((done) => { resolve = done }))
    const { auth, context } = await setup()
    await context.ensureLoaded()
    expect(mocks.getInstallation).not.toHaveBeenCalled()
    auth.setUser({ username: 'alice', expiresAt: '' })
    await nextTick()
    const first = context.ensureLoaded()
    const second = context.ensureLoaded()
    expect(first).toBe(second)
    expect(mocks.getInstallation).toHaveBeenCalledTimes(1)
    resolve(installation())
    await expect(first).resolves.toEqual(installation())
    expect(context.installation.value?.name).toBe('Studio')
    auth.setUser({ username: 'alice', expiresAt: 'renewed' })
    await nextTick()
    expect(mocks.getInstallation).toHaveBeenCalledTimes(1)
  })
  it('cancels and ignores an old identity response after logout and another login', async () => {
    let oldResult!: (value: ReturnType<typeof installation>) => void
    mocks.getInstallation.mockReturnValueOnce(new Promise((done) => { oldResult = done })).mockResolvedValueOnce(installation('Bob Studio'))
    const { auth, context } = await setup()
    auth.setUser({ username: 'alice', expiresAt: '' })
    await nextTick()
    const oldSignal = mocks.getInstallation.mock.calls[0][0].signal as AbortSignal
    auth.clearUser()
    await nextTick()
    expect(oldSignal.aborted).toBe(true)
    expect(context.installation.value).toBeNull()
    auth.setUser({ username: 'bob', expiresAt: '' })
    await tick()
    oldResult(installation('Alice Private Studio'))
    await tick()
    expect(context.installation.value?.name).toBe('Bob Studio')
    expect(context.error.value).toBe('')
  })
  it('reports failure, retries, and does not invent an installation when the response is invalid', async () => {
    mocks.getInstallation.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(null).mockResolvedValueOnce({}).mockResolvedValueOnce(installation())
    const { auth, context } = await setup()
    auth.setUser({ username: 'alice', expiresAt: '' })
    await tick()
    expect(context.error.value).toBe('offline')
    expect(context.installation.value).toBeNull()
    await context.reload()
    expect(context.error.value).not.toBe('')
    expect(context.installation.value).toBeNull()
    await context.reload()
    expect(context.error.value).not.toBe('')
    expect(context.installation.value).toBeNull()
    await context.reload()
    expect(context.installation.value?.name).toBe('Studio')
    expect(context.error.value).toBe('')
    expect(context.loading.value).toBe(false)
  })
})
