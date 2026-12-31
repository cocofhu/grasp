// @vitest-environment happy-dom
import { afterEach, expect, it, vi } from 'vitest'
import { artifactEmbedClient } from './embed'

afterEach(() => vi.unstubAllGlobals())

it('reads the exact file with drawer credentials only and expires on 401', async () => {
  const fetcher = vi.fn().mockResolvedValueOnce(new Response('diagram'))
    .mockResolvedValueOnce(new Response('{}', { status: 401 }))
  vi.stubGlobal('fetch', fetcher)
  const expire = vi.fn()
  const api = artifactEmbedClient('drawer', 'fixture', expire)
  const { signal } = new AbortController()
  expect(await (await api.readFile('a+b', 3, signal)).text()).toBe('diagram')
  expect(fetcher).toHaveBeenCalledWith('/embed-api/conversations/drawer/artifacts?artifactId=a%2Bb&revision=3',
    expect.objectContaining({ signal, credentials: 'omit', headers: expect.objectContaining({ Authorization: 'Bearer fixture' }) }))
  await expect(api.readFile('a+b', 4, signal)).rejects.toBeDefined()
  expect(expire).toHaveBeenCalledOnce()
})
