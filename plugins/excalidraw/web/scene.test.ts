import { afterEach, expect, it, vi } from 'vitest'
import { limit, loadScene, readScene } from './scene'

afterEach(() => vi.unstubAllGlobals())

it('keeps the diagram and embedded images without importing saved interface state', () => {
  const files = { logo: { dataURL: 'data:image/png;base64,AA==' } }
  const elements = [{ type: 'rectangle', x: 10 }]
  const appState = { viewBackgroundColor: '#fff', gridSize: 20, openDialog: 'settings' }
  const data = readScene(JSON.stringify({ type: 'excalidraw', elements, files, appState }))
  expect(data).toEqual({ files, elements, scrollToContent: true, appState: { viewBackgroundColor: '#fff', gridSize: 20 } })
})

it.each([
  null, {}, { type: 'excalidraw' }, { type: 'excalidraw', elements: [null] },
  { type: 'excalidraw', elements: [{ type: '' }] },
  { type: 'excalidraw', elements: [], files: [] },
  { type: 'excalidraw', elements: [], files: { id: {} } },
  { type: 'excalidraw', elements: [], files: { id: { dataURL: 'https://example.org/image' } } },
])('rejects malformed and externally referenced diagrams', data => {
  expect(() => readScene(JSON.stringify(data))).toThrow('Invalid diagram')
})

it('reads pinned URLs with credentials and enforces the byte limit even without a length header', async () => {
  const fetcher = vi.fn()
    .mockResolvedValueOnce(new Response('{"type":"excalidraw","elements":[]}'))
    .mockResolvedValueOnce(new Response(null, { headers: { 'Content-Length': String(limit + 1) } }))
    .mockResolvedValueOnce(new Response(new Uint8Array(limit + 1)))
  vi.stubGlobal('fetch', fetcher)
  const signal = new AbortController().signal
  const source = '/api/artifacts/id/raw?revision=3'
  expect((await loadScene(source, signal)).elements).toEqual([])
  expect(fetcher).toHaveBeenCalledWith(source, { credentials: 'include', headers: { Range: `bytes=0-${limit}` }, signal })
  await expect(loadScene(source, signal)).rejects.toThrow()
  await expect(loadScene(source, signal)).rejects.toThrow()
})
