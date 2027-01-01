// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/plugins/api/shared/i18n'
import * as http from '@/plugins/api/transport/httpCore'
import ProjectPreviews from './ProjectPreviews.vue'
import ProjectPreviewSettings from './ProjectPreviewSettings.vue'

beforeAll(() => loadAppMessages())
afterEach(() => vi.restoreAllMocks())

const global = { plugins: [i18n], stubs: { RouterLink: true, AppSelect: true } }
const props = { projectId: 'shop', owner: false }
const page = {
  total: 2, auto: true,
  items: ['a', 'b'].map((version, index) => ({
    registration: index + 1, sessionId: 'conversation-team-' + version,
    title: version, label: version, spaceId: 'root', port: 5173, running: true, healthy: index === 0 ? false : undefined, thumbnail: { version },
  })),
}

describe('automatic screenshots in project settings', () => {
  it('reloads the saved setting instead of replaying an unconfirmed change', async () => {
    const req = vi.spyOn(http, 'req')
      .mockResolvedValueOnce(page)
      .mockRejectedValueOnce(new Error())
      .mockResolvedValueOnce({ ...page, auto: false })
      .mockResolvedValueOnce({ ok: true })
    const view = mount(ProjectPreviewSettings, { props: { projectId: 'shop' }, global })
    await flushPromises()
    expect(view.get('[role=switch]').attributes('aria-checked')).toBe('true')
    await view.get('[role=switch]').trigger('click')
    await flushPromises()
    expect(req.mock.calls[1]).toMatchObject(['/projects/shop/preview-policy', { method: 'PATCH', body: '{"enabled":false}' }])
    expect(view.get('[role=alert]').text()).toBe(i18n.global.t('projects.shots.autoError'))
    await view.get('button').trigger('click')
    await flushPromises()
    expect(req.mock.calls[2][0]).toContain('/projects/shop/previews?')
    expect(view.get('[role=switch]').attributes('aria-checked')).toBe('false')
    await view.get('[role=switch]').trigger('click')
    await flushPromises()
    expect(view.get('[role=switch]').attributes('aria-checked')).toBe('true')
    view.unmount()
  })

  it('cancels a pending write when switching projects and ignores its late response', async () => {
    let complete!: (response: unknown) => void
    const req = vi.spyOn(http, 'req')
      .mockResolvedValueOnce(page)
      .mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
      .mockResolvedValueOnce(page)
    const view = mount(ProjectPreviewSettings, { props: { projectId: 'shop' }, global })
    await flushPromises()
    await view.get('[role=switch]').trigger('click')
    expect(view.get('[role=switch]').attributes('disabled')).toBeDefined()
    await view.setProps({ projectId: 'new' })
    await flushPromises()
    expect(req.mock.calls[1][1]?.signal?.aborted).toBe(true)
    expect(req.mock.calls[2][0]).toContain('/projects/new/previews?')
    complete({ ok: true })
    await flushPromises()
    expect(view.get('[role=switch]').attributes('aria-checked')).toBe('true')
    expect(view.get('[role=switch]').attributes('disabled')).toBeUndefined()
    view.unmount()
  })
})

describe('shared project previews', () => {
  it('retries only the failed image without triggering another capture', async () => {
    const req = vi.spyOn(http, 'req').mockResolvedValue(page)
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    expect(view.find('[role=switch]').exists()).toBe(false)
    expect(view.text()).toContain(i18n.global.t('projects.shots.unreachable'))
    expect(view.text()).toContain(i18n.global.t('projects.shots.unknown'))
    const srcset = view.findAll('img').map(img => img.attributes('srcset'))
    await view.get('img').trigger('error')
    expect(view.findAll('img')).toHaveLength(1)
    await view.get('.actions button').trigger('click')
    const retried = view.findAll('img').map(img => img.attributes('srcset'))
    expect(retried[0]).not.toBe(srcset[0])
    expect(retried[1]).toBe(srcset[1])
    expect(req).toHaveBeenCalledTimes(1)
    view.unmount()
  })
  it('removes old thumbnails when a refresh loses project access', async () => {
    vi.spyOn(http, 'req').mockResolvedValueOnce(page).mockRejectedValueOnce({ status: 404 })
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    expect(view.findAll('img')).toHaveLength(2)
    await view.get('.actions button').trigger('click')
    await flushPromises()
    expect(view.find('[role=alert]').exists()).toBe(true)
    expect(view.find('.gallery').exists()).toBe(false)
    view.unmount()
  })
  it('ignores a late response after changing the selected project', async () => {
    let resolveFirst!: (value: unknown) => void
    const req = vi.spyOn(http, 'req')
      .mockReturnValueOnce(new Promise(resolve => { resolveFirst = resolve }))
      .mockResolvedValueOnce({ total: 0, auto: false, items: [] })
    const view = mount(ProjectPreviews, { props, global })
    await view.setProps({ projectId: 'new', owner: true })
    await flushPromises()
    resolveFirst(page)
    await flushPromises()
    expect(req.mock.calls[0][1]?.signal?.aborted).toBe(true)
    expect(req.mock.calls[1][0]).toContain('/projects/new/previews?')
    expect(view.find('[role=switch]').exists()).toBe(false)
    expect(view.text()).toContain(i18n.global.t('projects.shots.empty'))
    expect(view.find('.gallery').exists()).toBe(false)
    view.unmount()
  })
})
