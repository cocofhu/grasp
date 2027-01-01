// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import common from '@/locales/zh-CN/common.json'
import type { Conversation, ConversationTaskInfo } from '@/plugins/api/transport/apiTypes'
import { api } from '@plugins/conversation/web/contracts/client'
import { useAuth } from '@/plugins/api/composables/useAuth'
import * as features from '@/plugins/api/features'
import SandboxInfoButton from './SandboxInfoButton.vue'

const taskInfo = vi.hoisted(() => ({ value: undefined as ConversationTaskInfo | undefined }))
vi.mock('@plugins/conversation/web/contracts/client', () => ({
  api: {
    getConversationTaskInfo: vi.fn(async () => taskInfo.value),
  },
}))
vi.mock('@plugins/sandbox/web/contracts/client', () => ({
  api: {
    sandboxIdeUrl: (id: number, dir = '/root/workspace') => `/sandbox/${id}/?folder=${dir}`,
  },
}))
const copied = vi.hoisted(() => [] as string[])
vi.mock('@/plugins/api/shared/copyToClipboard', () => ({
  copyToClipboard: vi.fn(async (text: string) => { copied.push(text); return true }),
}))

const mounted: Array<ReturnType<typeof mount>> = []

function session(patch: Partial<Conversation> = {}): Conversation {
  return {
    id: 's1', userId: 'alice', title: 't', agentName: 'claude', status: 'running', restarts: 0,
    createdAt: '2026-11-25T10:00:00Z', updatedAt: '2026-11-25T10:00:00Z', busy: false, waiting: 0,
    projectId: 'app', spaceId: 'main', sandboxId: 12,
    repos: [{ position: 0, repositoryId: 'p', name: 'cocofhu/grasp', repoUrl: 'https://github.com/cocofhu/grasp', repoDirName: 'grasp', branch: 'main' }],
    sandbox: {
      id: 12, name: 'grasp-conversation-7f3a', status: 'running', keepAlive: false, connected: true, hasCodeServer: true,
      recoveryKind: 'snapshot', destroyAt: new Date(Date.now() + 2 * 3600_000).toISOString(),
      modelActiveAt: new Date(Date.now() - 60_000).toISOString(), createdAt: '2026-11-25T10:02:00Z',
    },
    ...patch,
  }
}

async function render(props: Record<string, unknown> = {}) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div />' } }] })
  const host = document.createElement('div')
  document.body.appendChild(host)
  const wrapper = mount(SandboxInfoButton, {
    props: { loadTask: api.getConversationTaskInfo, session: session(), busy: false, paused: false, waking: false, ...props },
    attachTo: host,
    global: {
      plugins: [router, createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...pages, ...common } } })],
      stubs: { Icon: true },
    },
  })
  mounted.push(wrapper)
  return wrapper
}

async function openPanel(wrapper: Awaited<ReturnType<typeof render>>) {
  await wrapper.get('[data-testid="sandbox-info-toggle"]').trigger('click')
  await flushPromises()
  return document.body.querySelector<HTMLElement>('[data-testid="sandbox-info-panel"]')!
}

function q(testId: string) {
  return document.body.querySelector<HTMLElement>(`[data-testid="${testId}"]`)
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ enabled: false })))
  taskInfo.value = {
    usage: { total: 0, inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, reported: false, incomplete: false },
  }
  copied.length = 0
  localStorage.clear()
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  while (mounted.length) mounted.pop()!.unmount()
  document.body.innerHTML = ''
})

describe('SandboxInfoButton', () => {
  it('keeps idle policy owner-only while a shared chat closes and its guest is stopped', async () => {
    const auth = useAuth()
    auth.setUser({ username: 'alice', expiresAt: '' })
    try {
      const row = session({ shared: true })
      const wrapper = await render({ session: row })
      await openPanel(wrapper)
      expect(q('sandbox-info-web-ide')).not.toBeNull()
      await wrapper.setProps({ session: { ...row, status: 'closing' } })
      expect(q('sandbox-info-state')?.textContent).toBe('运行中')
      expect(q('sandbox-info-ide-blocked')?.textContent).toContain('聊天正在关闭')
      expect(q('sandbox-info-web-ide')).toBeNull()
      await wrapper.setProps({ session: { ...row, status: 'closed', sandbox: { ...row.sandbox!, status: 'stopped' } } })
      expect(q('sandbox-info-state')?.textContent).toBe('已停止')
      expect(q('sandbox-info-ide-blocked')?.textContent).toContain('聊天已关闭')
      expect(q('sandbox-info-project-settings')?.getAttribute('href')).toBe('/project?project=app&tab=projects.settings')
      expect(q('sandbox-info-project-settings')?.textContent).toContain('项目设置')

      auth.setUser({ username: 'bob', expiresAt: '' })
      await flushPromises()
      expect(q('sandbox-info-project-settings')).toBeNull()
      expect(q('sandbox-info-action')?.textContent).toContain('重新开始聊天')
      await wrapper.setProps({ session: row, paused: true })
      expect(q('sandbox-info-action')).toBeNull()
      await wrapper.setProps({ paused: false })
      expect(q('sandbox-info-web-ide')).toBeNull()
      expect(q('sandbox-info-project-settings')).toBeNull()
    } finally { auth.clearUser() }
  })

  it('restricts raw sandbox controls to the project owner', async () => {
    const wrapper = await render({ session: session({ shared: true }) })
    await openPanel(wrapper)
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
    await wrapper.setProps({ session: session({ workspaceDeleted: true }) })
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
    await wrapper.setProps({ session: session(), readonly: true })
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
  })

  it('re-reads the session while the panel stays open', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
    try {
      const wrapper = await render()
      await openPanel(wrapper)
      expect(wrapper.emitted('refresh')).toHaveLength(1)
      vi.advanceTimersByTime(10_000)
      expect(wrapper.emitted('refresh')).toHaveLength(2)
      vi.advanceTimersByTime(20_000)
      expect(wrapper.emitted('refresh')).toHaveLength(4)
      await wrapper.get('[data-testid="sandbox-info-toggle"]').trigger('click')
      await flushPromises()
      vi.advanceTimersByTime(30_000)
      expect(wrapper.emitted('refresh')).toHaveLength(4)
    } finally {
      vi.useRealTimers()
    }
  })

  it('shows status in the panel and asks for a fresh view when opened', async () => {
    const wrapper = await render()
    const trigger = wrapper.get('[data-testid="sandbox-info-toggle"]')
    expect(trigger.find('[data-tone]').exists()).toBe(false)
    const panel = await openPanel(wrapper)
    expect(panel).not.toBeNull()
    expect(wrapper.emitted('refresh')).toHaveLength(1)
    expect(q('sandbox-info-dot')?.dataset.tone).toBe('ok')
    expect(q('sandbox-info-state')!.textContent).toBe('运行中')
    expect(q('sandbox-info-reclaim')!.textContent).toMatch(/^\d+ 小时 \d+ 分钟后$/)
    expect(q('sandbox-info-lifecycle')!.textContent).not.toContain('到期先保存环境')
    expect(panel.querySelector('h2')!.textContent).toBe('grasp-conversation-7f3a')
    expect(panel.textContent).toContain('#12')
    expect(q('sandbox-info-web-ide')!.getAttribute('href')).toBe('/sandbox/12/?folder=/root/workspace')
    expect(q('sandbox-info-ide')).toBeNull()
    const toggle = q('sandbox-info-details-toggle')!
    const details = q('sandbox-info-details')!
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
    expect(details.hasAttribute('inert')).toBe(true)
    toggle.click()
    await flushPromises()
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    expect(details.hasAttribute('inert')).toBe(false)
    expect(details.textContent).toContain('cocofhu/grasp · main')
    expect(details.textContent).toContain('最近模型活动')
    expect(q('sandbox-info-task-value')?.textContent?.trim()).toBe('—')
    details.querySelector('button')!.click()
    await flushPromises()
    expect(copied).toEqual(['/root/workspace'])
  })

  it('links the countdown to the current project settings without a keep-alive switch', async () => {
    const wrapper = await render({ session: session({ projectId: 'a&b' }) })
    const panel = await openPanel(wrapper)
    expect(q('sandbox-info-action')).toBeNull()
    expect(panel.querySelector('[role="switch"]')).toBeNull()
    const link = q('sandbox-info-project-settings')!
    expect(link.contains(q('sandbox-info-reclaim'))).toBe(true)
    expect(link.getAttribute('href')).toBe('/project?project=a%26b&tab=projects.settings')
    vi.mocked(fetch).mockClear()
    link.click()
    await flushPromises()
    expect(q('sandbox-info-panel')).toBeNull()
    expect(wrapper.vm.$router.currentRoute.value.query).toEqual({ project: 'a&b', tab: 'projects.settings' })
    expect(fetch).not.toHaveBeenCalled()
  })

  it('keeps the running sandbox and idle policy when the chat closes, without granting IDE access', async () => {
    const row = session()
    row.sandbox!.keepAlive = true
    const wrapper = await render({ session: row })
    await openPanel(wrapper)
    expect(q('sandbox-info-state')?.textContent).toBe('运行中')
    expect(q('sandbox-info-web-ide')).not.toBeNull()
    expect(q('sandbox-info-reclaim')?.textContent).toBe('已关闭')

    await wrapper.setProps({ session: { ...row, status: 'closed' } })
    await flushPromises()
    expect(q('sandbox-info-panel')).not.toBeNull()
    expect(q('sandbox-info-state')?.textContent).toBe('运行中')
    expect(q('sandbox-info-ide-blocked')?.textContent).toContain('聊天已关闭')
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-reclaim')?.textContent).toBe('已关闭')
    expect(q('sandbox-info-project-settings')?.getAttribute('href')).toBe('/project?project=app&tab=projects.settings')
    expect(q('sandbox-info-action')?.textContent).toContain('重新开始聊天')
    q('sandbox-info-action')!.click()
    expect(wrapper.emitted('action')).toEqual([['restart']])
  })

  it.each([
    ['stopped', 'not_found', '已停止'],
    ['running', 'exited', '已停止'],
    ['running', 'unknown', '状态未知'],
    ['error', 'running', '异常'],
    ['unknown', undefined, '状态未知'],
  ])('displays %s / %s even when a closed chat has no pause flag', async (status, containerStatus, label) => {
    const row = session({ status: 'closed' })
    row.sandbox = { ...row.sandbox!, status: status!, containerStatus }
    const wrapper = await render({ session: row })
    await openPanel(wrapper)
    expect(q('sandbox-info-state')?.textContent).toBe(label)
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-reclaim')).toBeNull()
    expect(q('sandbox-info-action')?.textContent).toContain('重新开始聊天')
    expect(q('sandbox-info-project-settings')).not.toBeNull()
  })

  it('disallows a deleted workspace and mismatched sandbox references', async () => {
    const wrapper = await render({ session: session({ workspaceDeleted: true, status: 'closed' }) })
    await openPanel(wrapper)
    expect(q('sandbox-info-ide-blocked')?.textContent).toContain('工作区已删除')
    expect(q('sandbox-info-action')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
    expect(q('sandbox-info-web-ide')).toBeNull()
    await wrapper.setProps({ session: session({ sandboxId: 777 }) })
    expect(q('sandbox-info-project-settings')).toBeNull()
    expect(q('sandbox-info-web-ide')).toBeNull()
    await wrapper.setProps({ session: session({ spaceId: '' }) })
    expect(q('sandbox-info-project-settings')).toBeNull()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('loads task usage only in expanded details and shows Token breakdowns', async () => {
    taskInfo.value = {
      projectUsage: {
        total: 2_000_000, inputTokens: 2_000_000, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0,
        reported: true, incomplete: true, currency: 'CNY',
      },
      usage: {
        total: 1_637_345, inputTokens: 1_012_345, outputTokens: 250_000, cacheReadTokens: 125_000, cacheWriteTokens: 250_000,
        reported: true, incomplete: true, cost: 7, currency: 'CNY', unpricedTotal: 12_345,
        byModel: {
          'first-model': { inputTokens: 500_000, outputTokens: 250_000, cacheReadTokens: 125_000, cacheWriteTokens: 250_000 },
          'second-model': { inputTokens: 500_000, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, filled: true },
          '__unknown__': { inputTokens: 12_345, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0 },
        },
      },
    }
    const wrapper = await render()
    await openPanel(wrapper)
    expect(api.getConversationTaskInfo).not.toHaveBeenCalled()
    q('sandbox-info-details-toggle')!.click()
    await flushPromises()
    expect(api.getConversationTaskInfo).toHaveBeenCalledWith('s1', expect.any(AbortSignal))
    expect(q('sandbox-info-project-tokens')!.textContent).toContain('2,000,000')
    expect(q('sandbox-info-project-tokens')!.textContent).toContain('用量可能不完整')
    expect(q('sandbox-info-task-tokens')!.textContent).toContain('1,637,345')
    expect(q('sandbox-info-task-tokens')!.textContent).toContain('用量可能不完整')
    const value = q('sandbox-info-task-value')!
    expect(value.previousElementSibling?.textContent).toBe('任务价值')
    expect(value.textContent?.trim()).toBe('¥7.00')
    expect(q('sandbox-info-task-value-breakdown')).toBeNull()
    const valueTrigger = value.querySelector('[role="button"]')!
    valueTrigger.dispatchEvent(new MouseEvent('mouseenter'))
    await flushPromises()
    const valueBreakdown = q('sandbox-info-task-value-breakdown')!
    expect(valueBreakdown.textContent).toContain('已计价 Token')
    expect(valueBreakdown.textContent).toContain('未计价 Token')
    expect(Array.from(valueBreakdown.querySelectorAll('dd'), dd => dd.textContent)).toEqual(['1,625,000', '12,345'])
    valueTrigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(q('sandbox-info-task-references')).toBeNull()
    expect(q('sandbox-info-token-breakdown')).toBeNull()
    q('sandbox-info-token-trigger')!.dispatchEvent(new MouseEvent('mouseenter'))
    await flushPromises()
    expect(Array.from(q('sandbox-info-token-sum')!.querySelectorAll('dd'), dd => dd.textContent)).toEqual([
      '1,012,345', '250,000', '125,000', '250,000',
    ])
    const modelRows = q('sandbox-info-token-breakdown')!.querySelectorAll('[data-testid="sandbox-info-token-model"]')
    expect(modelRows).toHaveLength(3)
    expect(modelRows[0]!.textContent).toContain('first-model')
    expect(modelRows[0]!.textContent).toContain('1,125,000')
    expect(modelRows[1]!.textContent).toContain('含配置补全')
    expect(modelRows[2]!.textContent).toContain('未知模型')
    expect(modelRows[2]!.textContent).toContain('12,345')
    const signal = vi.mocked(api.getConversationTaskInfo).mock.calls[0]![1]!
    q('sandbox-info-details-toggle')!.click()
    await flushPromises()
    expect(signal.aborted).toBe(true)
  })

  it('shows busy activity and hides actions when read-only', async () => {
    const wrapper = await render({ busy: true })
    await openPanel(wrapper)
    expect(q('sandbox-info-state')!.textContent).toBe('运行中 · Agent 执行中')
    expect(q('sandbox-info-reclaim')!.textContent).toBe('任务结束后计时')
    expect(q('sandbox-info-action')).toBeNull()
    await wrapper.setProps({ readonly: true })
    expect(q('sandbox-info-action')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
  })

  it('keeps the browser IDE and shared controls independent of connection widgets', async () => {
    vi.spyOn(features, 'getFeatures').mockReturnValue({ ...features.getFeatures(), widgets: () => [] })
    const active = session({ workDir: '/root/workspace/task' })
    active.sandbox = { ...active.sandbox!, externalSessions: 2 }
    const wrapper = await render({ session: active })
    await openPanel(wrapper)
    expect(q('sandbox-info-web-ide')!.getAttribute('href')).toBe('/sandbox/12/?folder=/root/workspace/task')
    expect(q('sandbox-info-project-settings')).not.toBeNull()
    expect(q('sandbox-info-ide')).toBeNull()
    expect(q('sandbox-info-connections')).toBeNull()
    expect(q('sandbox-ide-picker-trigger')).toBeNull()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('wakes a paused sandbox without a local IDE or a gateway request', async () => {
    vi.spyOn(features, 'getFeatures').mockReturnValue({ ...features.getFeatures(), widgets: () => [] })
    const wrapper = await render({ paused: true })
    await openPanel(wrapper)
    expect(q('sandbox-info-dot')?.dataset.tone).toBe('idle')
    expect(q('sandbox-info-state')!.textContent).toBe('已暂停')
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-ide-picker-trigger')).toBeNull()
    q('sandbox-info-action')!.click()
    expect(wrapper.emitted('action')).toEqual([['wake']])
    await wrapper.setProps({ paused: false })
    expect(q('sandbox-info-web-ide')!.getAttribute('href')).toBe('/sandbox/12/?folder=/root/workspace')
    expect(q('sandbox-info-ide')).toBeNull()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('does not request a signed-in connection from a read-only panel', async () => {
    const wrapper = await render({ readonly: true })
    await openPanel(wrapper)
    expect(q('sandbox-info-ide')).toBeNull()
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
    expect(q('sandbox-info-ide-blocked')?.textContent).toContain('只读')
    await wrapper.setProps({ session: session({ status: 'closed' }) })
    expect(q('sandbox-info-action')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('explains Docker environments, errors and preparing steps', async () => {
    const s = session({ idleReclaimExempt: true })
    s.sandbox = { ...s.sandbox!, recoveryKind: 'files', destroyAt: undefined }
    let wrapper = await render({ session: s })
    await openPanel(wrapper)
    expect(q('sandbox-info-reclaim')!.textContent).toBe('持续运行')
    expect(q('sandbox-info-project-settings')).toBeNull()
    wrapper.unmount()
    mounted.pop()

    wrapper = await render({ session: session({ status: 'error', error: 'clone failed' }) })
    await openPanel(wrapper)
    expect(q('sandbox-info-state')?.textContent).toBe('运行中')
    expect(q('sandbox-info-error')!.textContent).toContain('clone failed')
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-action')?.textContent).toContain('重新开始聊天')
    const broken = session()
    broken.sandbox = { ...broken.sandbox!, status: 'error', error: 'sandbox failed' }
    await wrapper.setProps({ session: broken })
    expect(q('sandbox-info-dot')?.dataset.tone).toBe('err')
    expect(q('sandbox-info-error')!.textContent).toContain('sandbox failed')
    expect(q('sandbox-info-action')).toBeNull()
    wrapper.unmount()
    mounted.pop()

    const preparing = session({ status: 'starting' })
    preparing.sandbox = { ...preparing.sandbox!, status: 'pulling' }
    wrapper = await render({ session: preparing })
    const panel = await openPanel(wrapper)
    expect(panel.textContent).toContain('正在拉取镜像')
    expect(q('sandbox-info-action')).toBeNull()
  })

  it('closes on Escape and on outside clicks', async () => {
    const wrapper = await render()
    const panel = await openPanel(wrapper)
    panel.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    expect(q('sandbox-info-panel')).toBeNull()
    expect(document.activeElement).toBe(wrapper.get('[data-testid="sandbox-info-toggle"]').element)

    await openPanel(wrapper)
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    await flushPromises()
    expect(q('sandbox-info-panel')).toBeNull()

    await openPanel(wrapper)
    await wrapper.get('[data-testid="sandbox-info-toggle"]').trigger('click')
    await flushPromises()
    expect(q('sandbox-info-panel')).toBeNull()
  })

  it('becomes a bottom sheet on narrow screens', async () => {
    const width = window.innerWidth
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 400 })
    try {
      const wrapper = await render()
      const panel = await openPanel(wrapper)
      expect(panel.classList.contains('is-sheet')).toBe(true)
    } finally {
      Object.defineProperty(window, 'innerWidth', { configurable: true, value: width })
    }
  })
})
