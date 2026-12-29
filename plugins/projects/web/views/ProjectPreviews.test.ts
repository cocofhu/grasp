// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/plugins/api/shared/i18n'
import * as http from '@/plugins/api/transport/httpCore'
import ProjectPreviews from './ProjectPreviews.vue'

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

describe('shared project previews', () => {
  it('retries only the failed image without triggering another capture', async () => {
    const req = vi.spyOn(http, 'req').mockResolvedValue(page)
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    expect(view.find('input[type=checkbox]').exists()).toBe(false)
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
    expect(view.find('input[type=checkbox]').exists()).toBe(true)
    expect(view.find('.gallery').exists()).toBe(false)
    view.unmount()
  })
})
