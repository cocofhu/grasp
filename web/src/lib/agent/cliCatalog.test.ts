import { beforeEach, describe, expect, it, vi } from 'vitest'
import { cliCatalogFailed, loadCliModels, resetCliCatalog } from './cliCatalog'
import { cliCatalogKey } from './cliCatalogKey'

const mocks = vi.hoisted(() => ({ models: vi.fn() }))
vi.mock('@/lib/api/api', () => ({ api: { cliModels: mocks.models } }))

beforeEach(() => {
  mocks.models.mockReset()
  resetCliCatalog()
})

describe('official coding-tool model catalogs', () => {
  it('loads OpenCode official model IDs through the server and shares pending requests', async () => {
    const models = [{ id: 'opencode/official-model', name: 'Official model', vendor: 'opencode' }]
    mocks.models.mockResolvedValue({ models })
    const first = loadCliModels(' OpenCode ')
    const second = loadCliModels('opencode')
    expect(first).toBe(second)
    expect(await first).toEqual(models)
    expect(mocks.models).toHaveBeenCalledExactlyOnceWith('opencode')
    expect(await loadCliModels('opencode')).toEqual(models)
    expect(mocks.models).toHaveBeenCalledTimes(1)
    expect(cliCatalogFailed('OPENCODE')).toBe(false)
  })

  it('retries an unavailable official catalog and clears its failure state after recovery', async () => {
    mocks.models.mockRejectedValueOnce(new Error('Catalog unavailable'))
    expect(await loadCliModels('opencode')).toEqual([])
    expect(cliCatalogFailed('opencode')).toBe(true)
    const models = [{ id: 'opencode/restored-model', name: 'Restored model', vendor: 'opencode' }]
    mocks.models.mockResolvedValueOnce({ models })
    expect(await loadCliModels('opencode')).toEqual(models)
    expect(mocks.models).toHaveBeenCalledTimes(2)
    expect(cliCatalogFailed('opencode')).toBe(false)
  })

  it('treats an HTTP-success catalog error as unavailable and retries instead of caching an empty catalog', async () => {
    mocks.models.mockResolvedValueOnce({ models: [], error: 'Official catalog unavailable' })
    expect(await loadCliModels('opencode')).toEqual([])
    expect(cliCatalogFailed('opencode')).toBe(true)
    const models = [{ id: 'opencode/saved-model', name: 'Saved model', vendor: 'opencode' }]
    mocks.models.mockResolvedValueOnce({ models })
    expect(await loadCliModels('opencode')).toEqual(models)
    expect(mocks.models).toHaveBeenCalledTimes(2)
    expect(cliCatalogFailed('opencode')).toBe(false)
  })

  it('caches each CodeBuddy site separately from the default list', async () => {
    mocks.models.mockImplementation(async (_backend: string, site?: string) => ({ models: [{ id: site || 'default', name: site || 'default', vendor: 'x' }] }))
    expect((await loadCliModels('codebuddy', 'ioa'))[0]?.id).toBe('ioa')
    expect((await loadCliModels('CodeBuddy', ' ioa '))[0]?.id).toBe('ioa')
    expect((await loadCliModels('codebuddy', 'internal'))[0]?.id).toBe('internal')
    expect((await loadCliModels('codebuddy'))[0]?.id).toBe('default')
    expect(mocks.models.mock.calls).toEqual([['codebuddy', 'ioa'], ['codebuddy', 'internal'], ['codebuddy']])
    mocks.models.mockRejectedValueOnce(new Error('down'))
    resetCliCatalog()
    await loadCliModels('codebuddy', 'ioa')
    expect(cliCatalogFailed('codebuddy', 'ioa')).toBe(true)
    expect(cliCatalogFailed('codebuddy')).toBe(false)
  })

  it('shares one list across sites for tools without per-site lists', async () => {
    mocks.models.mockImplementation(async () => ({ models: [{ id: 'k3', name: 'K3', vendor: 'kimi' }] }))
    await loadCliModels('trae', 'cn')
    await loadCliModels('trae', 'intl')
    await loadCliModels('trae')
    expect(mocks.models.mock.calls).toEqual([['trae']])
    expect(cliCatalogKey('trae', 'cn')).toBe('trae')
  })
})
