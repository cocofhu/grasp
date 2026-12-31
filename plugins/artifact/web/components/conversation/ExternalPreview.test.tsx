// @vitest-environment happy-dom
import * as React from 'react'
import { createRoot } from 'react-dom/client'
import { flushSync } from 'react-dom'
import { h, onMounted, onBeforeUnmount, ref, defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { mount, flushPromises } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import type { ArtifactPreviewRegistration } from '@/plugins/api/artifact'
import ArtifactPreview from './ArtifactPreview.vue'
import ArtifactFileAttachments from '../chat/ArtifactFileAttachments.vue'
import { embeddedPreviewReader } from '../../lib/conversation/useExternalPreview'

const previews = vi.hoisted(() => [] as ArtifactPreviewRegistration[])
vi.mock('@/plugins/api/features', async importOriginal => {
  const actual = await importOriginal<typeof import('@/plugins/api/features')>()
  return { getFeatures: () => ({ ...actual.getFeatures(), artifactPreviews: previews }) }
})
const global = { plugins: [createI18n({ legacy: false, missingWarn: false, fallbackWarn: false })] }
const artifact = { id: 'a', sessionId: 's', name: 'plan.DRAW', revision: 3, kind: 'file' as const, sizeBytes: 4, createdAt: '' }
const editor = defineComponent({
  props: { source: String, readOnly: Boolean, sessionId: String },
  setup(props) {
    const el = ref<HTMLElement>()
    let root: ReturnType<typeof createRoot>
    onMounted(() => {
      root = createRoot(el.value!)
      flushSync(() => root.render(<output>{props.readOnly ? 'pinned' : 'live'} {props.source}</output>))
    })
    onBeforeUnmount(() => root.unmount())
    return () => h('div', { ref: el })
  },
})
const load = vi.fn(async () => ({ default: editor }))
afterEach(() => { previews.length = 0; vi.clearAllMocks(); vi.unstubAllGlobals() })

it('hands file previews to a TSX island before built-in reads and pins versioned sources', async () => {
  previews.push({ id: 'demo', extensions: ['.draw'], load })
  const fetcher = vi.fn()
  vi.stubGlobal('fetch', fetcher)
  const wrapper = mount(ArtifactPreview, { props: { artifact, hideVersionChip: true }, global })
  await flushPromises()
  expect(wrapper.get('output').text()).toContain(`live ${location.origin}/api/artifacts/a/raw?revision=3`)
  expect(fetcher).not.toHaveBeenCalled()
  wrapper.unmount()
  const pinned = mount(ArtifactPreview, { props: { artifact, fixedRevision: 2, hideVersionChip: true, readSession: 's' }, global })
  await flushPromises()
  expect(pinned.get('output').text()).toContain('pinned /api/conversations/s/artifacts/a/versions/2/download')
  pinned.unmount()
})

it('reads a group file through the viewing chat and edits it in the owning chat only', async () => {
  previews.push({ id: 'demo', extensions: ['draw'], load })
  const local = { ...artifact, local: true, sessionId: 'side' }
  const wrapper = mount(ArtifactPreview, {
    props: { artifact: local, hideVersionChip: true, readSession: 'main' }, global,
  })
  await flushPromises()
  expect(wrapper.get('output').text()).toBe('live /api/conversations/main/artifacts/a/versions/3/download')
  expect(wrapper.getComponent(editor).props('sessionId')).toBe('side')
  for (const overrides of [{ sessionId: '' }, { local: false }, { shared: true }, { referenced: true }]) {
    await wrapper.setProps({ artifact: { ...local, ...overrides } })
    expect(wrapper.getComponent(editor).props('readOnly')).toBe(true)
  }
  wrapper.unmount()
})

it.each([
  { extensions: ['.draw'] },
  { mimeTypes: ['application/x-plan'] },
  { match: (file: { sizeBytes?: number }) => file.sizeBytes === 4 },
])('opens a registered binary attachment read-only and only loads on click (%j)', async selector => {
  previews.push({ id: 'demo', ...selector, load })
  const file = { ...artifact, artifactId: 'a', mimeType: 'Application/X-plan; charset=utf-8' }
  const wrapper = mount(ArtifactFileAttachments, {
    props: { files: [file] },
    global: { ...global, stubs: { AppModal: { props: ['open'], template: '<div v-if="open"><slot /></div>' } } },
  })
  const body = wrapper.get('[data-testid="artifact-file-chip-preview"]')
  expect(body.attributes('disabled')).toBeUndefined()
  expect(load).not.toHaveBeenCalled()
  await body.trigger('click')
  await flushPromises()
  expect(load).toHaveBeenCalledOnce()
  expect(wrapper.get('output').text()).toContain(`pinned ${location.origin}/api/artifacts/a/raw?revision=3`)
  wrapper.unmount()
})

it('uses built-ins on a failed lazy import and does not load unrelated editors', async () => {
  previews.push({ id: 'skip', extensions: ['pdf'], load }, {
    id: 'unavailable', extensions: ['draw'], load: async () => { throw new Error('offline') },
  })
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null)))
  const wrapper = mount(ArtifactPreview, { props: { artifact, hideVersionChip: true }, global })
  await flushPromises()
  expect(wrapper.find('[data-testid="artifact-download-only"]').exists()).toBe(true)
  expect(load).not.toHaveBeenCalled()
  wrapper.unmount()
})

it('binds a read-only object URL to the embedded revision and releases it on change', async () => {
  previews.push({ id: 'demo', extensions: ['draw'], load })
  const read = vi.fn(async () => new Blob(['sample']))
  const create = vi.spyOn(URL, 'createObjectURL').mockReturnValueOnce('blob:preview-3').mockReturnValueOnce('blob:preview-4')
  const revoke = vi.spyOn(URL, 'revokeObjectURL')
  const fetcher = vi.fn()
  vi.stubGlobal('fetch', fetcher)
  const wrapper = mount(ArtifactPreview, {
    props: { artifact, hideVersionChip: true },
    global: { ...global, provide: { [embeddedPreviewReader]: read } },
  })
  await flushPromises()
  expect(read).toHaveBeenCalledWith('a', 3, expect.any(AbortSignal))
  expect(wrapper.get('output').text()).toBe('pinned blob:preview-3')
  await wrapper.setProps({ artifact: { ...artifact } })
  expect(read).toHaveBeenCalledOnce()
  await wrapper.setProps({ artifact: { ...artifact, revision: 4 } })
  await flushPromises()
  expect(revoke).toHaveBeenCalledWith('blob:preview-3')
  expect(wrapper.get('output').text()).toBe('pinned blob:preview-4')
  expect(fetcher).not.toHaveBeenCalled()
  wrapper.unmount()
  expect(revoke).toHaveBeenCalledWith('blob:preview-4')
  create.mockRestore()
  revoke.mockRestore()
})
