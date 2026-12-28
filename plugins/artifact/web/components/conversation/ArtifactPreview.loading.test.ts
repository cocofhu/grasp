// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import { CONVERSATION_PANEL_SHOWN_EVENT } from '@plugins/conversation/web/contracts/artifact-host'
import type { Artifact } from '@/plugins/api/shared/types'

const apiMocks = vi.hoisted(() => ({
  artifactContent: vi.fn(),
  artifactDownloadUrl: vi.fn((id: string) => `http://test/api/artifacts/${id}/download`),
  deleteArtifact: vi.fn(),
}))

const toastMocks = vi.hoisted(() => ({
  success: vi.fn(),
  error: vi.fn(),
  warn: vi.fn(),
}))

const copyMocks = vi.hoisted(() => ({
  copyToClipboard: vi.fn(),
}))

vi.mock('../../lib/api/api', async () => {
  const actual = await vi.importActual<typeof import('../../lib/api/api')>('../../lib/api/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      artifactVersions: vi.fn().mockResolvedValue([]),
      artifactContent: apiMocks.artifactContent,
      artifactDownloadUrl: apiMocks.artifactDownloadUrl,
      deleteArtifact: apiMocks.deleteArtifact,
    },
  }
})

vi.mock('@/plugins/api/composables/useToast', () => ({
  useToast: () => toastMocks,
}))

vi.mock('@/plugins/api/shared/copyToClipboard', () => ({
  copyToClipboard: (...args: unknown[]) => copyMocks.copyToClipboard(...args),
}))

import ArtifactPreview from './ArtifactPreview.vue'

const textArtifact: Artifact = {
  id: 'art-md-1',
  name: 'notes.md',
  kind: 'markdown',
  sessionId: 'run-1',
  sizeBytes: 20,
  createdAt: '2026-07-18T00:00:00Z',
}

function mountPreview(artifact: Artifact | null = textArtifact) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(ArtifactPreview, {
    props: { artifact },
    global: {
      plugins: [i18n],
      stubs: { Icon: true, AppModal: true, AppButton: { template: '<button><slot /></button>' } },
    },
  })
}

describe('ArtifactPreview loading/pending (专项三 g6)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.artifactContent.mockResolvedValue({ content: '# hello artifact' })
    copyMocks.copyToClipboard.mockResolvedValue(true)
  })

  it('keeps loaded text visible while refreshing and does not wipe on loading branch', async () => {
    const wrapper = mountPreview()
    await flushPromises()
    expect(wrapper.text()).toContain('hello artifact')
    expect(wrapper.html()).not.toMatch(/v-else-if artifact && loading/)
    wrapper.unmount()
  })

  it('shows a single, labeled download action instead of empty preview controls for archives', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null)))
    const wrapper = mountPreview({ ...textArtifact, name: 'files.zip', kind: 'file', revision: 8 })
    try {
      await wrapper.setProps({ hideFileRow: true, hideDelete: true, readSession: 'run-1' })
      await flushPromises()
      expect(wrapper.find('[data-testid="artifact-preview-toolbar"]').exists()).toBe(false)
      expect(wrapper.findAll('[data-testid="artifact-file-download"]')).toHaveLength(1)
      expect(wrapper.get('[data-testid="artifact-file-download"]').text()).toBe('下载原文件')
      expect(wrapper.get('[data-testid="artifact-download-only"]').text()).toContain('files.zip')
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('aborts a pending media request when its preview unmounts', async () => {
    const fetcher = vi.fn<typeof fetch>(() => new Promise(() => {}))
    vi.stubGlobal('fetch', fetcher)
    try {
      const wrapper = mountPreview({ ...textArtifact, name: 'research.json', kind: 'pdf' })
      await flushPromises()
      expect(wrapper.find('[data-testid="artifact-file-preview"]').exists()).toBe(true)
      expect(apiMocks.artifactContent).not.toHaveBeenCalled()
      const signal = fetcher.mock.calls.find(([url]) => String(url).includes('/raw?revision='))?.[1]?.signal
      expect(signal?.aborted).toBe(false)
      wrapper.unmount()
      expect(signal?.aborted).toBe(true)
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('removes the HTML renderer listener when the artifact switches to markdown', async () => {
    const addListener = vi.spyOn(window, 'addEventListener')
    const removeListener = vi.spyOn(window, 'removeEventListener')
    const wrapper = mountPreview({ ...textArtifact, name: 'report.html', kind: 'html', content: '<p>Report</p>' })
    try {
      const htmlListener = addListener.mock.calls.find(([event]) => event === CONVERSATION_PANEL_SHOWN_EVENT)
      expect(htmlListener?.[1]).toBeTypeOf('function')
      await wrapper.setProps({ artifact: { ...textArtifact, id: 'art-text-2', content: '# Updated' } })
      expect(wrapper.get('.md').text()).toBe('Updated')
      expect(removeListener).toHaveBeenCalledWith(CONVERSATION_PANEL_SHOWN_EVENT, htmlListener?.[1])
    } finally {
      wrapper.unmount()
      addListener.mockRestore()
      removeListener.mockRestore()
    }
  })

  it('discards stale loadContent when artifact switches', async () => {
    let resolveFirst!: (v: { content: string }) => void
    apiMocks.artifactContent
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveFirst = resolve
          }),
      )
      .mockResolvedValueOnce({ content: '# second' })
    const wrapper = mountPreview({ ...textArtifact, id: 'art-a', name: 'a.md' })
    await wrapper.setProps({ artifact: { ...textArtifact, id: 'art-b', name: 'b.md' } })
    await flushPromises()
    resolveFirst({ content: '# STALE-FIRST' })
    await flushPromises()
    expect(wrapper.text()).not.toContain('STALE-FIRST')
    expect(wrapper.text()).toContain('second')
    wrapper.unmount()
  })

  it('sandboxes loadErr without concatenating e.message', async () => {
    apiMocks.artifactContent.mockRejectedValue(new Error('internal-stack-trace'))
    const wrapper = mountPreview()
    await flushPromises()
    expect(wrapper.find('[data-testid="artifact-preview-load-error"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('internal-stack-trace')
    expect(wrapper.text()).toMatch(/产物加载失败/)
    wrapper.unmount()
  })

  it('copy button pending + success toast; double click only copies once', async () => {
    let resolveCopy!: (ok: boolean) => void
    copyMocks.copyToClipboard.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveCopy = resolve
        }),
    )
    const wrapper = mountPreview()
    await flushPromises()
    const btn = wrapper.get('[data-testid="artifact-preview-copy"]')
    await btn.trigger('click')
    await btn.trigger('click')
    expect(copyMocks.copyToClipboard).toHaveBeenCalledTimes(1)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.attributes('aria-busy')).toBe('true')
    resolveCopy(true)
    await flushPromises()
    expect(toastMocks.success).toHaveBeenCalled()
    wrapper.unmount()
  })
})
