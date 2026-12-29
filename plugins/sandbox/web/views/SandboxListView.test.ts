// @vitest-environment happy-dom
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'
import { selectedPlugins } from '@/plugins/api/product'
import type { SandboxView } from '@/plugins/api/transport/apiTypes'

const hasDesktop = selectedPlugins.has('desktop-browser')

const apiMocks = vi.hoisted(() => ({
  listSandboxes: vi.fn(),
  getSandbox: vi.fn(),
  setSandboxKeepAlive: vi.fn(),
  cleanupSandboxes: vi.fn(),
}))

vi.mock('@plugins/sandbox/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/sandbox/web/contracts/client')>('@plugins/sandbox/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      listSandboxes: apiMocks.listSandboxes,
      getSandbox: apiMocks.getSandbox,
      setSandboxKeepAlive: apiMocks.setSandboxKeepAlive,
      cleanupSandboxes: apiMocks.cleanupSandboxes,
    },
  }
})

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('@/plugins/api/composables/useToast', () => ({ useToast: () => toast }))

vi.mock('@/plugins/api/shared/copyToClipboard', () => ({
  copyToClipboard: vi.fn(async () => true),
}))

import SandboxListView from './SandboxListView.vue'

const LIST_ROW: SandboxView = {
  id: 7,
  name: 'sb-7f3a',
  projectId: 'project-a',
  status: 'running',
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  containerStatus: 'running',
  busy: false,
  connected: false,
  keepAlive: false,
  hasCodeServer: true,
  hasAcp: true,
}

// The UI should ignore unexpected connection details from any data source.
const DETAIL = {
  ...LIST_ROW,
  password: 's3cret',
  endpoints: {
    session: '203.0.113.10:8765',
    ide: '203.0.113.10:8744',
    ssh: '203.0.113.10:22',
    cdp: '203.0.113.10:9222',
    novnc: '203.0.113.10:6080',
    '9222': '203.0.113.10:9222',
    '6080': '203.0.113.10:6080',
  },
}

function mountList(locale: 'zh-CN' | 'en' = 'zh-CN') {
  const i18n =
    locale === 'zh-CN'
      ? createI18n({
          legacy: false,
          locale: 'zh-CN',
          messages: { 'zh-CN': { ...common, ...pages } },
        })
      : createI18n({
          legacy: false,
          locale: 'en',
          messages: { en: { ...enCommon, ...enPages } },
        })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { template: '<div />' } },
      { path: '/sandboxes', component: SandboxListView },
      { path: '/sandboxes/:id/console', name: 'sandbox-console', component: { template: '<div data-testid="console" />' } },
    ],
  })
  router.push('/sandboxes')
  const wrapper = mount(SandboxListView, {
    global: {
      plugins: [i18n, router],
      stubs: {
        Icon: true,
        AppButton: { template: '<button type="button"><slot /></button>' },
        AppModal: {
          props: ['open', 'title', 'width'],
          template: '<div v-if="open" data-testid="sandbox-detail-modal"><slot /><slot name="footer" /></div>',
        },
      },
    },
  })
  return { wrapper, router }
}

beforeEach(() => {
  vi.clearAllMocks()
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      addEventListener() {},
      removeEventListener() {},
    }),
  })
  apiMocks.listSandboxes.mockResolvedValue([LIST_ROW])
  apiMocks.getSandbox.mockResolvedValue(DETAIL)
})

describe('SandboxListView cleanup', () => {
  async function confirmCleanup() {
    const { wrapper } = mountList()
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === '清理空闲')!.trigger('click')
    await wrapper.findAll('button').find(b => b.text() === '确认清理')!.trigger('click')
    await flushPromises()
    return wrapper
  }

  it.each([0, 1])('reports all cleanup counts when %i sandboxes fail to stop', async (failed) => {
    apiMocks.cleanupSandboxes.mockResolvedValueOnce({ stopped: 2, skipped: 3, failed })
    const wrapper = await confirmCleanup()
    expect(failed ? toast.error : toast.success).toHaveBeenCalledWith(`已停止 2 个沙箱，跳过 3 个，失败 ${failed} 个。`)
    expect(failed ? toast.success : toast.error).not.toHaveBeenCalled()
    expect(apiMocks.listSandboxes).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="sandbox-detail-modal"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows a failed cleanup request in the open dialog without reporting success', async () => {
    apiMocks.cleanupSandboxes.mockRejectedValueOnce(Object.assign(new Error('沙箱服务暂不可用。'), { code: 'sandbox_service_unavailable', status: 503 }))
    const wrapper = await confirmCleanup()
    expect(wrapper.get('[data-testid="sandbox-detail-modal"] [role="alert"]').text()).toBe('沙箱服务暂不可用。')
    expect(toast.success).not.toHaveBeenCalled()
    expect(apiMocks.listSandboxes).toHaveBeenCalledOnce()
    wrapper.unmount()
  })
})

describe('SandboxListView platform links', () => {
  it('lets the owner manage keep-alive after the last chat closes', async () => {
    const detail = { ...DETAIL, recoveryKind: 'snapshot' }
    apiMocks.getSandbox.mockResolvedValueOnce(detail)
    apiMocks.setSandboxKeepAlive.mockResolvedValueOnce({ ...detail, keepAlive: true })
    const { wrapper } = mountList()
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text().includes('详情'))!.trigger('click')
    await flushPromises()
    const control = wrapper.get('[data-testid="sandbox-detail-keep-alive"]')
    await control.trigger('click')
    await flushPromises()
    expect(apiMocks.setSandboxKeepAlive).toHaveBeenCalledWith(7, true)
    expect(control.attributes('aria-checked')).toBe('true')
    wrapper.unmount()
  })

  it('uses the correct Grasp paths and hides private connection details', async () => {
    const { wrapper } = mountList('zh-CN')
    await flushPromises()
    const detailBtns = wrapper.findAll('button').filter((b) => b.text().includes('详情'))
    expect(detailBtns.length).toBeGreaterThan(0)
    await detailBtns[0]!.trigger('click')
    await flushPromises()

    const modal = wrapper.get('[data-testid="sandbox-detail-modal"]')
    const text = modal.text()
    expect(text).toContain('project-a')
    expect(text.includes('/sandbox-vnc/7/ws')).toBe(hasDesktop)
    expect(modal.find('[data-testid="sandbox-proxy-session"]').exists()).toBe(false)
    expect(modal.get('[data-testid="sandbox-proxy-ide"]').text()).toContain('/sandbox/7/?folder=/root/workspace')
    expect(text.includes('打开预览')).toBe(hasDesktop)
    expect(text).not.toContain('203.0.113.10')
    expect(text).not.toContain(DETAIL.password)
    wrapper.unmount()
  })

  it('offers navigation to the sandbox browser only when desktop is installed', async () => {
    const { wrapper, router } = mountList('zh-CN')
    await flushPromises()
    await wrapper.findAll('button').filter((b) => b.text().includes('详情'))[0]!.trigger('click')
    await flushPromises()
    const open = wrapper.find('[data-testid="sandbox-vnc-open-preview"]')
    expect(open.exists()).toBe(hasDesktop)
    if (hasDesktop) {
      await open.trigger('click')
      await flushPromises()
      expect(router.currentRoute.value.path).toBe('/sandboxes/7/console')
      expect(router.currentRoute.value.query.tab).toBe('novnc')
    }
    wrapper.unmount()
  })

  it('shows only Grasp links in English', async () => {
    const { wrapper } = mountList('en')
    await flushPromises()
    await wrapper.findAll('button').filter((b) => b.text().includes('Details'))[0]!.trigger('click')
    await flushPromises()
    const text = wrapper.get('[data-testid="sandbox-detail-modal"]').text()
    expect(text.includes('/sandbox-vnc/7/ws')).toBe(hasDesktop)
    expect(text).not.toContain('/sandbox-bridge/')
    expect(text).toContain('/sandbox/7/')
    expect(text).not.toContain('203.0.113.10')
    expect(text).not.toContain(DETAIL.password)
    wrapper.unmount()
  })

  it('keeps server-local addresses out of the detail modal', async () => {
    apiMocks.getSandbox.mockResolvedValue({ ...DETAIL, endpoints: { session: '127.0.0.1:41000', ide: '127.0.0.1:41001', ssh: '127.0.0.1:41002' } })
    const { wrapper } = mountList('zh-CN')
    await flushPromises()
    await wrapper.findAll('button').filter((b) => b.text().includes('详情'))[0]!.trigger('click')
    await flushPromises()
    const text = wrapper.get('[data-testid="sandbox-detail-modal"]').text()
    expect(text).not.toContain('127.0.0.1')
    expect(text.includes('打开预览')).toBe(hasDesktop)
    expect(text).not.toContain('运维可直连')
    wrapper.unmount()
  })
})

describe('SandboxListView loading small-fix lock', () => {
  it('table-loading must not use pointer-events:none', () => {
    const sandboxSrc = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'SandboxListView.vue'), 'utf8')
    const blockStart = sandboxSrc.indexOf('.table-loading {')
    expect(blockStart).toBeGreaterThanOrEqual(0)
    const blockEnd = sandboxSrc.indexOf('}', blockStart)
    const block = sandboxSrc.slice(blockStart, blockEnd + 1)
    expect(block).toMatch(/opacity:\s*0\.55/)
    expect(block).not.toMatch(/pointer-events:\s*none/)
    expect(sandboxSrc).not.toMatch(/\.table-loading\s*\{[^}]*pointer-events:\s*none/)
    expect(sandboxSrc).toMatch(/admin-list-thin-bar bg-accent/)
    expect(sandboxSrc).toMatch(/data-testid="sandbox-list-retry"/)
    expect(sandboxSrc).toMatch(/data-testid="sandbox-list-denied"/)
  })
})

describe('SandboxListView page header copy removal (g1/g2)', () => {
  const subtitleZh = ['会话运行时', '所有沙箱容器']
  const subtitleEn = ['Run node sandboxes']
  const demoReview = ['副标题已移除', '改前', '改后', 'ghost-sub', 'subtitle removed']

  function pageHead(wrapper: ReturnType<typeof mountList>['wrapper']) {
    return wrapper.find('.mb-5.flex.flex-col')
  }

  function mountBilingual(initial: 'zh-CN' | 'en' = 'zh-CN') {
    const i18n = createI18n({
      legacy: false,
      locale: initial,
      messages: {
        'zh-CN': { ...common, ...pages },
        en: { ...enCommon, ...enPages },
      },
    })
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', component: { template: '<div />' } },
        { path: '/sandboxes', component: SandboxListView },
        { path: '/sandboxes/:id/console', name: 'sandbox-console', component: { template: '<div data-testid="console" />' } },
      ],
    })
    router.push('/sandboxes')
    const wrapper = mount(SandboxListView, {
      global: {
        plugins: [i18n, router],
        stubs: {
          Icon: true,
          AppButton: { template: '<button type="button"><slot /></button>' },
          AppModal: {
            props: ['open', 'title', 'width'],
            template: '<div v-if="open" data-testid="sandbox-detail-modal"><slot /><slot name="footer" /></div>',
          },
        },
      },
    })
    return { wrapper, i18n }
  }

  it('removes pages.sandboxes.subtitle i18n keys (g1.2)', () => {
    for (const catalog of [pages, enPages]) {
      expect(catalog).toHaveProperty('pages.sandboxes')
      expect(catalog).not.toHaveProperty('pages.sandboxes.subtitle')
    }
  })

  it('hides zh subtitle, keeps title + cleanup, and Demo-aligned header (g1.1/g1.3/g2.1)', async () => {
    const { wrapper } = mountList('zh-CN')
    await flushPromises()

    const text = wrapper.text()
    for (const s of subtitleZh) expect(text).not.toContain(s)
    for (const s of demoReview) expect(text).not.toContain(s)
    expect(text).toContain('沙箱')
    expect(text).toContain('清理空闲')

    const head = pageHead(wrapper)
    expect(head.exists()).toBe(true)
    expect(head.classes()).toEqual(
      expect.arrayContaining([
        'mb-5',
        'flex',
        'flex-col',
        'items-start',
        'gap-2.5',
        'md:flex-row',
        'md:items-end',
        'md:justify-between',
      ]),
    )
    expect(head.classes()).not.toContain('justify-end')
    expect(head.find('p').exists()).toBe(false)
    expect(head.find('h2').text()).toBe('沙箱')
    wrapper.unmount()
  })

  it('hides en subtitle and keeps Sandboxes + Clean up idle (g2.2)', async () => {
    const { wrapper } = mountList('en')
    await flushPromises()

    const text = wrapper.text()
    for (const s of subtitleEn) expect(text).not.toContain(s)
    for (const s of demoReview) expect(text).not.toContain(s)
    expect(text).toContain('Sandboxes')
    expect(text).toContain('Clean up idle')
    expect(pageHead(wrapper).find('h2').text()).toBe('Sandboxes')
    wrapper.unmount()
  })

  it('language switch does not revive subtitle (g2.2)', async () => {
    const { wrapper, i18n } = mountBilingual('zh-CN')
    await flushPromises()

    let text = wrapper.text()
    for (const s of subtitleZh) expect(text).not.toContain(s)
    expect(text).toContain('沙箱')
    expect(text).toContain('清理空闲')

    i18n.global.locale.value = 'en'
    await flushPromises()
    text = wrapper.text()
    for (const s of subtitleZh) expect(text).not.toContain(s)
    for (const s of subtitleEn) expect(text).not.toContain(s)
    expect(text).toContain('Sandboxes')
    expect(text).toContain('Clean up idle')
    wrapper.unmount()
  })

  it('empty list still shows header without subtitle (g2.3)', async () => {
    apiMocks.listSandboxes.mockResolvedValue([])
    const { wrapper } = mountList('zh-CN')
    await flushPromises()

    const text = wrapper.text()
    for (const s of subtitleZh) expect(text).not.toContain(s)
    for (const s of demoReview) expect(text).not.toContain(s)
    expect(text).toContain('沙箱')
    expect(text).toContain('清理空闲')
    expect(text).toContain('暂无沙箱')
    expect(pageHead(wrapper).find('p').exists()).toBe(false)
    wrapper.unmount()
  })
})
