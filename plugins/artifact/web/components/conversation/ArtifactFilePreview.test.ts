// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import common from '@/locales/zh-CN/common.json'
import type { ArtifactAttachment } from '@/plugins/api/shared/types'
import ArtifactFilePreview from './ArtifactFilePreview.vue'

const file: ArtifactAttachment = { artifactId: 'file-id', revision: 2, name: 'report.pdf', kind: 'pdf', sizeBytes: 100 }
function preview(over: Partial<ArtifactAttachment> = {}, readSession?: string) {
  return mount(ArtifactFilePreview, { props: { file: { ...file, ...over }, readSession }, global: {
    plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })],
    stubs: { HtmlPreview: { props: ['html'], template: '<div data-testid="html">{{ html }}</div>' } },
  } })
}
async function previewReference(name: string, source: string, type = 'text/html; charset=utf-8') {
  vi.stubGlobal('fetch', vi.fn()
    .mockResolvedValueOnce(new Response(null, { headers: { 'Content-Type': type } }))
    .mockResolvedValueOnce(new Response(source)))
  const wrapper = preview({ name, kind: undefined, sizeBytes: undefined })
  await flushPromises()
  return wrapper
}
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks() })
describe('versioned file previews', () => {
  it('reads a reference’s type and size from the pinned revision before fetching bounded Markdown', async () => {
    const fetcher = vi.fn()
      .mockResolvedValueOnce(new Response(null, { headers: { 'Content-Type': 'text/plain; charset=utf-8', 'Content-Length': '3000000' } }))
      .mockResolvedValueOnce(new Response('# Version 2'))
    vi.stubGlobal('fetch', fetcher)
    const wrapper = preview({ name: 'design.md', kind: undefined, sizeBytes: undefined })
    await flushPromises()
    const raw = expect.stringContaining('/file-id/raw?revision=2')
    expect(fetcher).toHaveBeenNthCalledWith(1, raw, expect.objectContaining({ method: 'HEAD' }))
    expect(fetcher).toHaveBeenNthCalledWith(2, raw, expect.objectContaining({ method: 'GET', headers: { Range: 'bytes=0-2097151' } }))
    expect(wrapper.get('.md-body').text()).toBe('Version 2')
    expect(wrapper.text()).toContain('预览仅显示前 2 MB，下载可获取完整内容。')
    wrapper.unmount()
  })

  it.each(['notes.md', 'notes.MARKDOWN'])('renders %s as Markdown when a leading comment is detected as HTML', async (name) => {
    const wrapper = await previewReference(name, '<!-- notes -->\n\n# Notes\n\n- First item')
    expect(wrapper.find('[data-testid="html"]').exists()).toBe(false)
    expect(wrapper.get('.md-body li').text()).toBe('First item')
    wrapper.unmount()
  })

  it.each(['build.txt', 'job.LOG', 'README'])('preserves comments and whitespace in %s even when detected as HTML', async (name) => {
    const source = '<!-- Release notes -->\nStarting job\n  Done\n'
    const wrapper = await previewReference(name, source)
    expect(wrapper.get('pre').element.textContent).toBe(source)
    wrapper.unmount()
  })

  it.each([['page.html', 'text/html'], ['page.HTM', 'text/plain']])('keeps the HTML preview for %s served as %s', async (name, type) => {
    const source = '<h1>Release notes</h1>'
    const wrapper = await previewReference(name, source, type)
    expect(wrapper.get('[data-testid="html"]').text()).toBe(source)
    wrapper.unmount()
  })

  it('keeps an unknown binary reference download-only', async () => {
    const fetcher = vi.fn().mockResolvedValue(new Response(null, { headers: { 'Content-Type': 'application/octet-stream' } }))
    vi.stubGlobal('fetch', fetcher)
    const wrapper = preview({ name: 'archive.zip', kind: undefined, sizeBytes: undefined })
    await flushPromises()
    expect(fetcher).toHaveBeenCalledTimes(1)
    const prompt = wrapper.get('[data-testid="artifact-download-only"]')
    expect(prompt.text()).toContain('暂不支持在线预览')
    expect(prompt.text()).toContain('archive.zip')
    expect(prompt.text()).not.toContain('0 B')
    expect(prompt.get('a').attributes('download')).toBe('archive.zip')
    expect(wrapper.findAll('a')).toHaveLength(1)
    expect(wrapper.get('a').attributes('href')).toContain('/file-id/download?revision=2')
    wrapper.unmount()
  })

  it('downloads the exact chat revision shown in the prompt', async () => {
    const fetcher = vi.fn().mockResolvedValue(new Response(null, { headers: { 'Content-Length': '2048' } }))
    vi.stubGlobal('fetch', fetcher)
    const wrapper = preview({ name: 'report.zip', kind: 'file', sizeBytes: undefined }, 'project')
    await flushPromises()
    expect(fetcher).toHaveBeenCalledTimes(1)
    expect(fetcher).toHaveBeenCalledWith(expect.stringContaining('/conversations/project/artifacts/file-id/versions/2/download'), expect.objectContaining({ method: 'HEAD' }))
    const prompt = wrapper.get('[data-testid="artifact-download-only"]')
    expect(prompt.text()).toContain('2.0 KB')
    expect(prompt.text()).toContain('v2')
    expect(prompt.get('a').attributes('href')).toContain('/conversations/project/artifacts/file-id/versions/2/download')
    expect(prompt.get('a').attributes('download')).toBe('report.zip')
    wrapper.unmount()
  })

  it('frames PDFs from a same-origin blob so embedded previews are not blocked', async () => {
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:pdf-1')
    const revokeObjectURL = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
    const fetcher = vi.fn().mockResolvedValue({ ok: true, blob: async () => new Blob(['%PDF'], { type: 'application/pdf' }) })
    vi.stubGlobal('fetch', fetcher)
    const wrapper = preview()
    await flushPromises()
    expect(fetcher).toHaveBeenCalledWith(expect.stringContaining('/file-id/raw?revision=2'), expect.objectContaining({ method: 'GET', credentials: 'include' }))
    expect(wrapper.get('iframe').attributes('src')).toBe('blob:pdf-1')
    expect(wrapper.get('[data-testid="artifact-file-download"]').attributes('href')).toContain('/file-id/download?revision=2')
    wrapper.unmount()
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:pdf-1')
  })
  it.each([['image', 'img'], ['video', 'video'], ['audio', 'audio']] as const)('uses the authorized raw URL for %s without reading a body', async (kind, tag) => {
    const fetcher = vi.fn().mockResolvedValue({ ok: true })
    vi.stubGlobal('fetch', fetcher)
    const wrapper = preview({ kind })
    await flushPromises()
    expect(fetcher).toHaveBeenCalledWith(expect.stringContaining('/file-id/raw?revision=2'), expect.objectContaining({ method: 'HEAD', credentials: 'include' }))
    expect(wrapper.get(tag).attributes('src')).toContain('/file-id/raw?revision=2')
    expect(wrapper.find('video[autoplay], audio[autoplay]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="artifact-file-download"]').attributes('href')).toContain('/file-id/download?revision=2')
    wrapper.unmount()
  })
  it('limits text, escapes source and keeps the full download', async () => {
    const fetcher = vi.fn().mockResolvedValue({ ok: true, text: async () => '<script>alert(1)</script>' })
    vi.stubGlobal('fetch', fetcher)
    const wrapper = preview({ kind: 'text', sizeBytes: 3000000 })
    await flushPromises()
    expect(fetcher).toHaveBeenCalledWith(expect.any(String), expect.objectContaining({ headers: { Range: 'bytes=0-2097151' } }))
    expect(wrapper.get('pre').text()).toContain('<script>')
    expect(wrapper.find('script').exists()).toBe(false)
    expect(wrapper.text()).toContain('预览')
    wrapper.unmount()
  })
  it('displays errors, retries, and ignores a stale response after switching versions', async () => {
    let old!: (value: unknown) => void
    const fetcher = vi.fn().mockImplementationOnce(() => new Promise(resolve => { old = resolve }))
      .mockResolvedValueOnce({ ok: false }).mockResolvedValue({ ok: true, text: async () => 'new version' })
    vi.stubGlobal('fetch', fetcher)
    const wrapper = preview({ kind: 'text' })
    await wrapper.setProps({ file: { ...file, kind: 'text', revision: 3 } })
    await flushPromises()
    expect(wrapper.find('[data-testid="artifact-file-error"]').exists()).toBe(true)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    old({ ok: true, text: async () => 'old version' })
    await flushPromises()
    expect(wrapper.get('pre').text()).toBe('new version')
    wrapper.unmount()
  })
  it('offers a download for unsupported files and handles native media errors', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true }))
    const wrapper = preview({ kind: 'file' })
    await flushPromises()
    expect(wrapper.find('iframe, video, audio, img').exists()).toBe(false)
    await wrapper.setProps({ file: { ...file, kind: 'video', revision: 3 } })
    await flushPromises()
    await wrapper.get('video').trigger('error')
    expect(wrapper.find('[data-testid="artifact-file-error"]').exists()).toBe(true)
    wrapper.unmount()
  })
})
