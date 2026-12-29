// @vitest-environment happy-dom
import { createApp, defineComponent, nextTick, reactive } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ArtifactPreviewProps } from './useArtifactPreview'
import type { Artifact } from '@/plugins/api/shared/types'

const mocks = vi.hoisted(() => ({
  artifactContent: vi.fn(),
  artifactVersions: vi.fn(async (): Promise<import('./reactArtifactPreview').ArtifactVersionMeta[]> => []),
  artifactVersionContent: vi.fn(),
  artifactDownloadUrl: vi.fn((id: string) => `/api/artifacts/${id}/download`),
  deleteArtifact: vi.fn(),
  copy: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
}))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key }),
}))
vi.mock('../api/api', () => ({
  api: {
    artifactContent: mocks.artifactContent,
    artifactVersions: mocks.artifactVersions,
    artifactVersionContent: mocks.artifactVersionContent,
    artifactDownloadUrl: mocks.artifactDownloadUrl,
    deleteArtifact: mocks.deleteArtifact,
  },
}))
vi.mock('@/plugins/api/shared/copyToClipboard', () => ({ copyToClipboard: mocks.copy }))
vi.mock('@/plugins/api/composables/useToast', () => ({
  useToast: () => ({
    success: mocks.toastSuccess,
    error: mocks.toastError,
  }),
}))
import { useArtifactPreview } from './useArtifactPreview'

const artifact = (over: Partial<Artifact> = {}): Artifact =>
  ({
    id: 'a1',
    name: 'notes.md',
    kind: 'markdown',
    sizeBytes: 5,
    createdAt: '2026-01-01T00:00:00Z',
    ...over,
  }) as Artifact

function mountPreview(over: Partial<ArtifactPreviewProps> = {}) {
  let preview!: ReturnType<typeof useArtifactPreview>
  const emit = vi.fn()
  const props = reactive<ArtifactPreviewProps>({
    artifact: artifact({ content: '# hello' }),
    ...over,
  })
  const Comp = defineComponent({
    setup() {
      preview = useArtifactPreview(props, emit as never)
      return () => null
    },
  })
  const app = createApp(Comp)
  app.mount(document.createElement('div'))
  return { preview, props, emit, app }
}

describe('useArtifactPreview coverage', () => {
  beforeEach(() => {
    for (const fn of Object.values(mocks)) (fn as ReturnType<typeof vi.fn>).mockReset()
    mocks.artifactContent.mockResolvedValue({ content: 'loaded' })
    mocks.artifactVersions.mockResolvedValue([])
    mocks.artifactVersionContent.mockResolvedValue({
      artifactId: 'page',
      revision: 1,
      sizeBytes: 8,
      createdAt: 't1',
      content: '<h1>old</h1>',
    })
    mocks.artifactDownloadUrl.mockImplementation((id: string) => `/api/artifacts/${id}/download`)
    mocks.deleteArtifact.mockResolvedValue({ status: 'ok' })
    mocks.copy.mockResolvedValue(true)
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(async () => new Response(new Blob(['image']), { status: 200 })),
    )
    vi.stubGlobal('atob', (value: string) => Buffer.from(value, 'base64').toString('binary'))
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:preview')
    vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('loads inline and remote content, caches it, and reports genuine failures', async () => {
    const { preview, props, app } = mountPreview()
    await nextTick()
    expect(preview.activeContent.value).toBe('# hello')
    expect(preview.previewBranch.value.kind).toBe('markdown')
    await preview.loadContent(props.artifact!)
    expect(mocks.artifactContent).not.toHaveBeenCalled()

    props.artifact = artifact({ id: 'remote', content: undefined, updatedAt: 'later' })
    await flushPromises()
    expect(mocks.artifactContent).toHaveBeenCalledWith('remote', expect.objectContaining({ signal: expect.anything() }))
    expect(preview.activeContent.value).toBe('loaded')

    mocks.artifactContent.mockRejectedValueOnce(new Error('offline'))
    props.artifact = artifact({ id: 'failed', content: undefined })
    await flushPromises()
    expect(preview.loadErr.value).toContain('loadFailed')
    expect(preview.activeContent.value).toBe('')
    expect(preview.loading.value).toBe(false)

    props.artifact = null
    await nextTick()
    expect(preview.previewBranch.value.kind).toBe('empty')
    expect(preview.zoom.value).toBe(false)
    expect(preview.loadErr.value).toBe('')
    app.unmount()
  })

  it('copies content with success/failure feedback and a re-entry guard', async () => {
    const { preview, app } = mountPreview()
    await preview.copyContent()
    expect(mocks.copy).toHaveBeenCalledWith('# hello')
    expect(mocks.toastSuccess).toHaveBeenCalled()
    mocks.copy.mockResolvedValueOnce(false)
    await preview.copyContent()
    expect(mocks.toastError).toHaveBeenCalled()
    preview.copying.value = true
    mocks.copy.mockClear()
    await preview.copyContent()
    expect(mocks.copy).not.toHaveBeenCalled()
    app.unmount()
  })

  it('drives version choice and historical labels from the versions API', async () => {
    mocks.artifactVersions.mockResolvedValueOnce([
      { artifactId: 'page', revision: 1, sizeBytes: 8, createdAt: 't1' },
    ])
    mocks.artifactVersionContent.mockResolvedValueOnce({
      artifactId: 'page',
      revision: 1,
      sizeBytes: 8,
      createdAt: 't1',
      content: '<h1>old</h1>',
    })
    const { preview, app } = mountPreview({
      artifact: artifact({
        id: 'page',
        name: 'page.html',
        kind: 'html',
        content: '<h1>new</h1>',
        revision: 2,
      }),
    })
    await flushPromises()
    expect(preview.showVersionChip.value).toBe(true)
    expect(preview.selectedChoice.value?.latest).toBe(true)
    expect(preview.currentChipLabel.value).toContain('versionChipLatest')
    const old = preview.versionChoices.value[0]!
    await preview.selectVersion({ ...old, available: false })
    expect(preview.selectedChoice.value?.latest).toBe(true)
    await preview.selectVersion(old)
    await flushPromises()
    expect(preview.viewingHistorical.value).toBe(true)
    expect(preview.versionChipLabel(old)).toContain('versionChip')
    expect(preview.showDelete.value).toBe(false)
    const open = vi.spyOn(window, 'open').mockImplementation(() => null)
    preview.download()
    expect(mocks.artifactDownloadUrl).toHaveBeenCalledWith('page', 1)
    expect(open).toHaveBeenCalledOnce()
    app.unmount()
  })

  it('downloads the current artifact', async () => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null)
    const { preview, props, app } = mountPreview()
    preview.download()
    expect(open).toHaveBeenCalledWith('/api/artifacts/a1/download', '_blank')
    props.artifact = null
    await nextTick()
    preview.download()
    expect(open).toHaveBeenCalledTimes(1)
    app.unmount()
  })

  it('does not reload content when the artifact fingerprint is unchanged', async () => {
    mocks.artifactContent.mockResolvedValueOnce({ content: '{"title":"A"}' })
    const { preview, props, app } = mountPreview({
      artifact: artifact({ id: 'plan', name: 'plan.json', kind: 'json', updatedAt: 't1', revision: 1 }),
    })
    await flushPromises()
    expect(mocks.artifactContent).toHaveBeenCalledOnce()
    mocks.artifactContent.mockClear()
    props.artifact = artifact({
      id: 'plan',
      name: 'plan.json',
      kind: 'json',
      updatedAt: 't1',
      revision: 1,
    })
    await flushPromises()
    expect(mocks.artifactContent).not.toHaveBeenCalled()
    expect(preview.previewBranch.value.kind).toBe('json')
    app.unmount()
  })

  it('keeps the cached body on screen while a same-id refresh loads', async () => {
    mocks.artifactContent.mockResolvedValueOnce({ content: '{"title":"A"}' })
    const { preview, props, app } = mountPreview({
      artifact: artifact({ id: 'plan', name: 'plan.json', kind: 'json', updatedAt: 't1', revision: 1 }),
    })
    await flushPromises()
    expect(preview.previewBranch.value.kind).toBe('json')

    let resolve!: (v: { content: string }) => void
    mocks.artifactContent.mockReturnValueOnce(new Promise((r) => (resolve = r)))
    props.artifact = artifact({ id: 'plan', name: 'plan.json', kind: 'json', updatedAt: 't2', revision: 2 })
    await nextTick()
    expect(preview.activeContent.value).toBe('{"title":"A"}')
    expect(preview.loading.value).toBe(false)
    expect(preview.previewBranch.value.kind).toBe('json')

    resolve({ content: '{"title":"B"}' })
    await flushPromises()
    expect(preview.activeContent.value).toBe('{"title":"B"}')
    app.unmount()
  })

  it('opens, closes, maps, and confirms deletion with guarded and error paths', async () => {
    const { preview, emit, props, app } = mountPreview()
    preview.openDeleteConfirm()
    expect(preview.showDeleteConfirm.value).toBe(true)
    preview.closeDeleteConfirm()
    expect(preview.showDeleteConfirm.value).toBe(false)
    preview.openDeleteConfirm()
    await preview.confirmDelete()
    expect(mocks.deleteArtifact).toHaveBeenCalledWith('a1')
    expect(emit).toHaveBeenCalledWith('deleted', 'a1')
    expect(preview.showDeleteConfirm.value).toBe(false)

    for (const [failure, message] of [
      [{ status: 409 }, 'SessionActive'],
      [{ status: 404 }, 'NotFound'],
      [new Error('denied'), 'denied'],
      [null, 'Generic'],
    ] as const) {
      mocks.deleteArtifact.mockRejectedValueOnce(failure)
      await preview.confirmDelete()
      expect(preview.deleteError.value).toContain(message)
    }
    preview.deleting.value = true
    preview.closeDeleteConfirm()
    mocks.deleteArtifact.mockClear()
    await preview.confirmDelete()
    expect(mocks.deleteArtifact).not.toHaveBeenCalled()
    preview.deleting.value = false
    props.artifact = null
    await nextTick()
    await preview.confirmDelete()
    expect(mocks.deleteArtifact).not.toHaveBeenCalled()
    app.unmount()
  })
})
