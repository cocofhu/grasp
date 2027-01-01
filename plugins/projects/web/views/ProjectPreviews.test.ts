// @vitest-environment happy-dom
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/plugins/api/shared/i18n'
import * as http from '@/plugins/api/transport/httpCore'
import { embedEnabled } from '@/plugins/api/product'
import ProjectPreviews from './ProjectPreviews.vue'
import ProjectPreviewSettings from './ProjectPreviewSettings.vue'

beforeAll(() => loadAppMessages())
afterEach(() => vi.restoreAllMocks())

const global = { plugins: [i18n], stubs: { RouterLink: RouterLinkStub, AppSelect: true, teleport: true } }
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
  it('opens a direct preview with its own chat drawer only when supported', async () => {
    const { sessionId, port } = page.items[0]
    const directUrl = 'https://app.example.org/checkout?tab=cart'
    const req = vi.spyOn(http, 'req').mockResolvedValueOnce(page)
      .mockResolvedValueOnce({ preview: { sessionId, port, kind: 'port', mode: 'direct', directUrl } })
      .mockResolvedValueOnce({ sessionId, ticket: 'single use' })
    const replace = vi.fn()
    vi.spyOn(window, 'open').mockReturnValue({ location: { replace } } as unknown as Window)
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    await view.get('.shot').trigger('click')
    await flushPromises()
    if (embedEnabled) {
      expect(req.mock.calls[2][0]).toBe('/conversations/' + sessionId + '/embed-ticket')
      expect(req.mock.calls[2][1]?.method).toBe('POST')
      expect(replace.mock.calls[0][0]).toContain(directUrl + '#__grasp_embed&sessionId=' + sessionId + '&ticket=single+use&')
    } else {
      expect(req).toHaveBeenCalledTimes(2)
      expect(replace).toHaveBeenCalledWith(directUrl)
    }
    view.unmount()
  })
  it('never passes a drawer ticket to external or path previews', async () => {
    const { sessionId, port } = page.items[0]
    const proxyUrl = '/preview/' + sessionId + '/5173/'
    const url = 'https://example.org/app#keep'
    const external = { ...page.items[1], port: 0, kind: 'url', url, directUrl: url, mode: 'direct' }
    const req = vi.spyOn(http, 'req').mockResolvedValueOnce({ ...page, items: [page.items[0], external] })
      .mockResolvedValueOnce({ preview: { sessionId, port, kind: 'port', proxyUrl } })
      .mockResolvedValueOnce({ preview: external })
    const replace = vi.fn()
    vi.spyOn(window, 'open').mockReturnValue({ location: { replace } } as unknown as Window)
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    for (const button of view.findAll('.shot')) {
      await button.trigger('click')
      await flushPromises()
    }
    expect(req).toHaveBeenCalledTimes(3)
    expect(replace.mock.calls).toEqual([[location.origin + proxyUrl], [url]])
    view.unmount()
  })
  it('opens the app without a drawer if the ticket belongs to another chat', async () => {
    const { sessionId, port } = page.items[0]
    const directUrl = 'https://app.example.org/cart'
    vi.spyOn(http, 'req').mockResolvedValueOnce(page)
      .mockResolvedValueOnce({ preview: { sessionId, port, kind: 'port', mode: 'direct', directUrl } })
      .mockResolvedValueOnce({ sessionId: page.items[1].sessionId, ticket: 'wrong' })
    const replace = vi.fn()
    vi.spyOn(window, 'open').mockReturnValue({ location: { replace } } as unknown as Window)
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    await view.get('.shot').trigger('click')
    await flushPromises()
    expect(replace).toHaveBeenCalledWith(directUrl)
    view.unmount()
  })
  it('links directly to the registering chat even without a title or thumbnail', async () => {
    const row = { ...page.items[0], sessionId: 'a/b', title: '', thumbnail: undefined }
    vi.spyOn(http, 'req').mockResolvedValue({ ...page, auto: false, items: [row] })
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    const link = view.getComponent(RouterLinkStub)
    expect(link.props('to')).toBe('/conversations/a%2Fb')
    expect(link.text()).toContain(i18n.global.t('pages.conversation.untitled'))
    expect(link.text()).toContain(i18n.global.t('projects.shots.session'))
    expect(view.get('.remove').text()).toContain(i18n.global.t('projects.shots.stop'))
    view.unmount()
  })
  it('cancels locally and only stops the confirmed registration, once', async () => {
    let resolve!: (value: unknown) => void
    const req = vi.spyOn(http, 'req').mockResolvedValueOnce(page)
      .mockReturnValueOnce(new Promise(done => { resolve = done }))
      .mockResolvedValueOnce({ ...page, total: 1, items: [page.items[1]] })
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    await view.get('.remove').trigger('click')
    expect(view.get('[role=dialog]').text()).toContain('5173')
    await view.get('[role=dialog] .app-modal-footer button').trigger('click')
    expect(view.find('[role=dialog]').exists()).toBe(false)
    expect(req).toHaveBeenCalledTimes(1)
    await view.get('.remove').trigger('click')
    const confirm = view.get('[data-testid=confirm-remove-preview]')
    await confirm.trigger('click')
    await confirm.trigger('click')
    expect(req).toHaveBeenCalledTimes(2)
    expect(req.mock.calls[1][0]).toBe('/conversations/conversation-team-a/preview?registration=1&stop=true')
    expect(req.mock.calls[1][1]?.method).toBe('DELETE')
    resolve({ result: 'shared' })
    await flushPromises()
    expect(view.find('[role=dialog]').exists()).toBe(false)
    expect(view.findAll('.preview')).toHaveLength(1)
    expect(view.getComponent(RouterLinkStub).props('to')).toBe('/conversations/conversation-team-b')
    view.unmount()
  })
  it('keeps a failed stop available for retry or removal without stopping', async () => {
    const req = vi.spyOn(http, 'req').mockResolvedValueOnce(page)
      .mockRejectedValueOnce({ status: 409 }).mockResolvedValueOnce({ result: 'removed' })
      .mockResolvedValueOnce({ ...page, items: [], total: 0 })
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    await view.get('.remove').trigger('click')
    await view.get('[data-testid=confirm-remove-preview]').trigger('click')
    await flushPromises()
    expect(view.get('[role=dialog] [role=alert]').text()).toBe(i18n.global.t('projects.shots.stopFailed'))
    expect(view.findAll('.preview')).toHaveLength(2)
    await view.get('[role=dialog] [role=switch]').trigger('click')
    expect(view.find('[role=dialog] [role=alert]').exists()).toBe(false)
    await view.get('[data-testid=confirm-remove-preview]').trigger('click')
    await flushPromises()
    expect(req.mock.calls[2][0]).toBe('/conversations/conversation-team-a/preview?registration=1&stop=false')
    expect(view.find('.gallery').exists()).toBe(false)
    view.unmount()
  })
  it.each([{ port: 0, domain: 'example.org' }, { port: 5173, running: false }])('only removes inactive or external links %o', async data => {
    const item = { ...page.items[0], thumbnail: undefined, ...data }
    const req = vi.spyOn(http, 'req').mockResolvedValueOnce({ ...page, items: [item] })
      .mockResolvedValueOnce({ result: 'removed' }).mockResolvedValueOnce({ ...page, items: [], total: 0 })
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    expect(view.get('.remove').text()).toContain(i18n.global.t('projects.shots.remove'))
    await view.get('.remove').trigger('click')
    expect(view.find('[role=dialog] [role=switch]').exists()).toBe(false)
    await view.get('[data-testid=confirm-remove-preview]').trigger('click')
    await flushPromises()
    expect(req.mock.calls[1][0]).toContain('registration=1&stop=false')
    view.unmount()
  })
  it('rechecks the catalog when a confirmed registration was replaced', async () => {
    const req = vi.spyOn(http, 'req').mockResolvedValueOnce(page)
      .mockRejectedValueOnce({ status: 404 })
      .mockResolvedValueOnce({ ...page, items: [{ ...page.items[0], registration: 3, label: 'new preview' }] })
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    await view.get('.remove').trigger('click')
    await view.get('[data-testid=confirm-remove-preview]').trigger('click')
    await flushPromises()
    expect(req).toHaveBeenCalledTimes(3)
    expect(view.find('[role=dialog]').exists()).toBe(false)
    expect(view.text()).toContain('new preview')
    view.unmount()
  })
  it('returns to the previous page after removing the only remaining card on the last page', async () => {
    const req = vi.spyOn(http, 'req').mockResolvedValueOnce({ ...page, total: 25 })
      .mockResolvedValueOnce({ ...page, total: 25, items: [page.items[1]] })
      .mockResolvedValueOnce({ result: 'stopped' })
      .mockResolvedValueOnce({ ...page, total: 24, items: [] })
      .mockResolvedValueOnce({ ...page, total: 24, items: [page.items[0]] })
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    const next = view.findAll('button').find(button => button.text() === i18n.global.t('projects.shots.next'))
    await next!.trigger('click')
    await flushPromises()
    await view.get('.remove').trigger('click')
    await view.get('[data-testid=confirm-remove-preview]').trigger('click')
    await flushPromises()
    expect(req.mock.calls[3][0]).toContain('cursor=24')
    expect(req.mock.calls[4][0]).toContain('cursor=0')
    expect(view.getComponent(RouterLinkStub).props('to')).toBe('/conversations/conversation-team-a')
    view.unmount()
  })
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
    await view.get('.retry').trigger('click')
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
    await view.get('[data-testid=preview-actions-1-trigger]').trigger('click')
    await view.get('[data-icon=refresh]').trigger('click')
    await flushPromises()
    expect(view.find('[role=alert]').exists()).toBe(true)
    expect(view.find('.gallery').exists()).toBe(false)
    view.unmount()
  })
  it('keeps screenshot cleanup in the menu and stops only via the separate confirmation', async () => {
    const req = vi.spyOn(http, 'req').mockResolvedValue(page)
    const view = mount(ProjectPreviews, { props, global })
    await flushPromises()
    expect(view.find('[data-icon=trash]').exists()).toBe(false)
    await view.get('[data-testid=preview-actions-2-trigger]').trigger('click')
    await view.get('[data-icon=trash]').trigger('click')
    await flushPromises()
    expect(req.mock.calls[1][1]?.method).toBe('DELETE')
    expect(req.mock.calls[1][0]).toBe('/conversations/conversation-team-b/preview/thumbnail?registration=2')
    expect(view.find('[role=dialog]').exists()).toBe(false)
    expect(view.find('[data-icon=trash]').exists()).toBe(false)
    expect(view.findAll('.preview')).toHaveLength(2)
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
