// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'

const apiMocks = vi.hoisted(() => ({
  artifactContent: vi.fn(),
  artifactVersions: vi.fn(),
  artifactDownloadUrl: vi.fn((id: string) => `http://test/api/artifacts/${id}/download`),
  deleteArtifact: vi.fn(),
}))
const copyMocks = vi.hoisted(() => ({ copyToClipboard: vi.fn() }))

vi.mock('../../lib/api/api', async () => {
  const actual = await vi.importActual<typeof import('../../lib/api/api')>('../../lib/api/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      artifactContent: apiMocks.artifactContent,
      artifactVersions: apiMocks.artifactVersions,
      artifactDownloadUrl: apiMocks.artifactDownloadUrl,
      deleteArtifact: apiMocks.deleteArtifact,
    },
  }
})

vi.mock('@/plugins/api/composables/useToast', () => ({
  useToast: () => ({ success: vi.fn(), error: vi.fn(), warn: vi.fn() }),
}))
vi.mock('@/plugins/api/shared/copyToClipboard', () => ({
  copyToClipboard: copyMocks.copyToClipboard,
}))

import type { Artifact } from '@/plugins/api/shared/types'
import ArtifactPreview from './ArtifactPreview.vue'

const artA = {
  id: 'art-a',
  name: 'clarified_requirement.json',
  kind: 'json' as const,
  sessionId: 'run-1',
  sizeBytes: 100,
  createdAt: '2026-08-10T12:00:00Z',
}

function mountPreview(
  artifact: Artifact | null,
  extra: Record<string, unknown> = {},
) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(ArtifactPreview, {
    props: { artifact, ...extra },
    global: {
      plugins: [i18n],
      stubs: {
        Icon: true,
        HtmlPreview: {
          props: ['html', 'inspectable'],
          template: `<div data-testid="html-preview-stub" :data-inspectable="inspectable ? '1' : '0'">
            <div data-testid="html-preview-toolbar-stub"><slot name="toolbar-actions" /></div>
            <div v-if="$slots['canvas-overlay']" data-testid="html-preview-canvas-overlay"><slot name="canvas-overlay" /></div>
          </div>`,
        },
        AppModal: {
          props: ['open', 'title'],
          template: '<div v-if="open" data-testid="zoom-modal"><slot /><slot name="footer" /></div>',
        },
        AppButton: {
          emits: ['click'],
          template: '<button v-bind="$attrs" @click="$emit(\'click\')"><slot /></button>',
        },
      },
    },
  })
}

describe('ArtifactPreview JSON and actions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.artifactVersions.mockResolvedValue([])
    apiMocks.artifactContent.mockResolvedValue({ ...artA, content: '{"budget":100,"currency":"CNY"}' })
    copyMocks.copyToClipboard.mockResolvedValue(true)
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it.each([
    'plan.json', 'clarified_requirement.json', 'research.json', 'root_cause.json',
    'implementation_result.json', 'test_result.json', 'review.json', 'merge_request.json',
    'preflight.json', 'notes.json', 'constructor', 'toString', '__proto__',
  ])('shows %s and its unmodified JSON inline and in the zoom modal', async (name) => {
    const wrapper = mountPreview({ ...artA, name })
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    await flushPromises()
    const body = '{"budget":100,"currency":"CNY"}'
    expect(wrapper.get('.artifact-preview-file-name').text()).toBe(name)
    expect(wrapper.get('[data-testid="artifact-preview-raw-json"]').text()).toBe(body)
    expect(wrapper.find('[data-testid="artifact-preview-mode-toggle"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-download-png"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-download-pdf"]').exists()).toBe(false)
    await wrapper.get('[data-testid="artifact-preview-zoom"]').trigger('click')
    expect(wrapper.get('[data-testid="artifact-preview-zoom-raw-json"]').text()).toBe(body)
    await wrapper.get('[data-testid="artifact-preview-zoom-copy"]').trigger('click')
    expect(copyMocks.copyToClipboard).toHaveBeenCalledWith(body)
    await wrapper.get('[data-testid="artifact-preview-zoom-download-raw"]').trigger('click')
    expect(open).toHaveBeenCalledWith('http://test/api/artifacts/art-a/download', '_blank')
    wrapper.unmount()
  })

  it('renders invalid JSON as escaped plain text, even under a former report name', async () => {
    const wrapper = mountPreview({ ...artA, content: '<b>unfinished</b>' })
    await flushPromises()
    const json = wrapper.get('[data-testid="artifact-preview-raw-json"]')
    expect(json.text()).toContain('<b>unfinished</b>')
    expect(json.find('b').exists()).toBe(false)
    expect(json.find('.fallback-tag').exists()).toBe(true)
    wrapper.unmount()
  })

  it('hides the name row but keeps the toolbar when the host tab already names the artifact', async () => {
    const wrapper = mountPreview(artA, { hideFileRow: true })
    await flushPromises()
    expect(wrapper.find('[data-testid="artifact-preview-file-row"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('clarified_requirement.json')
    expect(wrapper.find('[data-testid="artifact-preview-toolbar"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="artifact-preview-raw-json"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('hides delete, copy and zoom when requested', async () => {
    const wrapper = mountPreview(artA, {
      hideDelete: true,
      hideCopy: true,
      hideZoom: true,
    })
    await flushPromises()
    await wrapper.get('[data-testid="artifact-preview-raw-json"]').trigger('dblclick')
    expect(wrapper.find('[data-testid="zoom-modal"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-delete"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-copy"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-zoom"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-download-png"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-download-pdf"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-download-raw"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="artifact-preview-raw-json"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('keeps delete/copy visible by default for Artifacts detail', async () => {
    const wrapper = mountPreview(artA)
    await flushPromises()
    expect(wrapper.find('[data-testid="artifact-preview-delete"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="artifact-preview-copy"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="artifact-preview-zoom"]').exists()).toBe(true)
    wrapper.unmount()
  })
})

describe('ArtifactPreview HTML toolbar actions', () => {
  const htmlArtifact = {
    ...artA,
    id: 'art-html-toolbar',
    name: 'page.html',
    kind: 'html' as const,
    content: '<!doctype html><html><body>hello</body></html>',
  }

  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.artifactVersions.mockResolvedValue([])
    copyMocks.copyToClipboard.mockResolvedValue(true)
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('moves working copy, download and delete actions into the HTML toolbar without a metadata header', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const wrapper = mountPreview(htmlArtifact)
    await flushPromises()
    const toolbar = wrapper.get('[data-testid="html-preview-toolbar-stub"]')
    expect(wrapper.text()).not.toContain('page.html')
    expect(wrapper.get('[data-testid="html-preview-stub"]').attributes('data-inspectable')).toBe('0')
    expect(wrapper.text()).not.toContain('网页预览')
    expect(wrapper.text()).not.toMatch(/\bhtml\b/)
    expect(wrapper.findAll('[data-testid="artifact-preview-copy"]')).toHaveLength(1)
    expect(wrapper.findAll('[data-testid="artifact-preview-download-raw"]')).toHaveLength(1)
    expect(toolbar.find('[data-testid="artifact-preview-delete"]').exists()).toBe(true)

    await toolbar.get('[data-testid="artifact-preview-copy"]').trigger('click')
    await flushPromises()
    expect(copyMocks.copyToClipboard).toHaveBeenCalledWith(htmlArtifact.content)
    await toolbar.get('[data-testid="artifact-preview-download-raw"]').trigger('click')
    expect(open).toHaveBeenCalledWith('http://test/api/artifacts/art-html-toolbar/download', '_blank')

    await toolbar.get('[data-testid="artifact-preview-delete"]').trigger('click')
    expect(wrapper.find('[data-testid="zoom-modal"]').exists()).toBe(true)
    expect(apiMocks.deleteArtifact).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps raw download in the HTML toolbar when copy and delete are hidden', async () => {
    const wrapper = mountPreview(htmlArtifact, { hideCopy: true, hideDelete: true })
    await flushPromises()
    const toolbar = wrapper.get('[data-testid="html-preview-toolbar-stub"]')
    expect(wrapper.find('[data-testid="artifact-preview-copy"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview-delete"]').exists()).toBe(false)
    expect(toolbar.find('[data-testid="artifact-preview-download-raw"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('keeps the same HTML preview and toolbar through loading, failure, and retry', async () => {
    let rejectLoad!: (reason: Error) => void
    apiMocks.artifactContent.mockImplementationOnce(() => new Promise((_resolve, reject) => {
      rejectLoad = reject
    }))
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const { content: _content, ...unloaded } = htmlArtifact
    const wrapper = mountPreview(unloaded)
    await flushPromises()
    const preview = wrapper.get('[data-testid="html-preview-stub"]').element
    const toolbar = wrapper.get('[data-testid="html-preview-toolbar-stub"]')
    expect(wrapper.find('[data-testid="artifact-preview-identity-bar"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="html-preview-canvas-overlay"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('page.html')
    expect(wrapper.text()).not.toContain('网页预览')
    expect(toolbar.find('[data-testid="artifact-preview-copy"]').exists()).toBe(true)
    await toolbar.get('[data-testid="artifact-preview-download-raw"]').trigger('click')
    expect(open).toHaveBeenCalledWith('http://test/api/artifacts/art-html-toolbar/download', '_blank')

    rejectLoad(new Error('offline'))
    await flushPromises()
    const error = wrapper.get('[data-testid="html-preview-canvas-overlay"]').get('[data-testid="artifact-preview-load-error"]')
    expect(wrapper.get('[data-testid="html-preview-stub"]').element).toBe(preview)
    expect(toolbar.find('[data-testid="artifact-preview-copy"]').exists()).toBe(true)
    expect(toolbar.find('[data-testid="artifact-preview-download-raw"]').exists()).toBe(true)
    apiMocks.artifactContent.mockResolvedValueOnce(htmlArtifact)
    await error.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="html-preview-stub"]').element).toBe(preview)
    expect(wrapper.find('[data-testid="html-preview-canvas-overlay"]').exists()).toBe(false)
    expect(toolbar.find('[data-testid="artifact-preview-copy"]').exists()).toBe(true)
    expect(toolbar.find('[data-testid="artifact-preview-download-raw"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-testid="artifact-preview-copy"]')).toHaveLength(1)
    expect(wrapper.findAll('[data-testid="artifact-preview-download-raw"]')).toHaveLength(1)
    wrapper.unmount()
  })

  it('retains a working raw download for an empty HTML file', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const wrapper = mountPreview({ ...htmlArtifact, content: '' })
    await flushPromises()
    const toolbar = wrapper.get('[data-testid="html-preview-toolbar-stub"]')
    expect(wrapper.get('[data-testid="html-preview-canvas-overlay"]').text()).toContain('该产物内容为空')
    expect(wrapper.find('[data-testid="artifact-preview-identity-bar"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('page.html')
    await toolbar.get('[data-testid="artifact-preview-download-raw"]').trigger('click')
    expect(open).toHaveBeenCalledWith('http://test/api/artifacts/art-html-toolbar/download', '_blank')
    wrapper.unmount()
  })
})
