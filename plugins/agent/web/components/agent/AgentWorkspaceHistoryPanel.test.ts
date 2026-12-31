// @vitest-environment happy-dom
import { createApp, nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import AgentWorkspaceHistoryPanel from './AgentWorkspaceHistoryPanel.vue'
import { api } from '@plugins/agent/web/contracts/client'

vi.mock('@plugins/agent/web/contracts/client', () => ({
  api: {
    listAgentWorkspaceRevisions: vi.fn(),
    getAgentWorkspaceRevisionDiff: vi.fn(),
    restoreAgentWorkspaceRevision: vi.fn(),
  },
}))

const sampleRevisions = [
  {
    sha: '722d7da1111111',
    author: 'Test',
    source: 'system',
    reason: 'write AGENTS.md',
    createdAt: new Date().toISOString(),
    changes: [{ path: 'AGENTS.md', op: 'write' }],
  },
  {
    sha: 'b7227e12222222',
    author: 'Test',
    source: 'studio',
    reason: 'write rules/role.md',
    createdAt: new Date().toISOString(),
    changes: [{ path: 'rules/role.md', op: 'write' }],
  },
]

function mountPanel(props: Record<string, unknown> = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  const root = document.createElement('div')
  document.body.appendChild(root)
  const app = createApp(AgentWorkspaceHistoryPanel, {
    agentName: 'coder',
    ...props,
  })
  app.use(i18n)
  app.mount(root)
  return { app, root }
}

describe('AgentWorkspaceHistoryPanel', () => {
  beforeEach(() => {
    vi.mocked(api.listAgentWorkspaceRevisions).mockResolvedValue({ revisions: sampleRevisions })
    vi.mocked(api.getAgentWorkspaceRevisionDiff).mockResolvedValue({
      sha: '722d7da1111111',
      diff: '@@ -1 +1 @@\n-old\n+new',
    })
    vi.mocked(api.restoreAgentWorkspaceRevision).mockResolvedValue({ status: 'ok', sha: '722d7da1111111', agent: {} as never })
  })

  afterEach(() => {
    document.body.innerHTML = ''
    vi.clearAllMocks()
  })

  it('renders the translated loading message while waiting for revisions', async () => {
    vi.mocked(api.listAgentWorkspaceRevisions).mockReturnValueOnce(new Promise(() => {}))
    const { app, root } = mountPanel()
    await nextTick()
    expect(root.textContent).toContain(common.common.loading.inProgress)
    app.unmount()
  })

  it('shows all revisions and filters by deleted and renamed paths', async () => {
    vi.mocked(api.listAgentWorkspaceRevisions).mockResolvedValueOnce({ revisions: [
      ...sampleRevisions,
      { ...sampleRevisions[1]!, sha: 'renamed', changes: [{ path: 'new.md', fromPath: 'old.md', op: 'rename' }] },
    ] })
    const { app, root } = mountPanel()
    await nextTick()
    await nextTick()
    const rows = () => root.querySelectorAll('[data-test="history-revision-row"]')
    expect(rows()).toHaveLength(3)
    root.querySelector<HTMLButtonElement>('[data-test="app-select-trigger"]')!.click()
    await nextTick()
    document.querySelector<HTMLButtonElement>('[data-test="app-select-option-old.md"]')!.click()
    await nextTick()
    expect(rows()).toHaveLength(1)
    expect(rows()[0]!.getAttribute('data-sha')).toBe('renamed')
    app.unmount()
  })

  it('shows empty state when there are no revisions', async () => {
    vi.mocked(api.listAgentWorkspaceRevisions).mockResolvedValueOnce({ revisions: [] })
    const { app, root } = mountPanel()
    await nextTick()
    await nextTick()
    expect(root.querySelector('[data-test="history-empty-no-revisions"]')).toBeTruthy()
    app.unmount()
  })

  it('opens diff modal on row click and does not embed diff in sidebar', async () => {
    const { app, root } = mountPanel()
    await nextTick()
    await nextTick()
    expect(root.querySelector('[data-test="history-diff-body"]')).toBeFalsy()
    const row = root.querySelector('[data-test="history-revision-row"]') as HTMLButtonElement
    row.click()
    await nextTick()
    await nextTick()
    expect(api.getAgentWorkspaceRevisionDiff).toHaveBeenCalledWith('coder', '722d7da1111111')
    expect(document.querySelector('[data-test="history-diff-body"]')).toBeTruthy()
    app.unmount()
  })

  it('allows reading diffs but prevents restore while the draft is dirty', async () => {
    const { app, root } = mountPanel({ dirty: true })
    await nextTick()
    await nextTick()
    root.querySelector<HTMLButtonElement>('[data-test="history-revision-row"]')!.click()
    await nextTick()
    await nextTick()
    const restore = Array.from(document.querySelectorAll('button')).find(b => b.textContent?.includes('回滚到此版本'))
    expect(restore?.disabled).toBe(true)
    expect(api.restoreAgentWorkspaceRevision).not.toHaveBeenCalled()
    app.unmount()
  })

  it('opens restore confirm from diff modal footer', async () => {
    const { app, root } = mountPanel()
    await nextTick()
    await nextTick()
    const row = root.querySelector('[data-test="history-revision-row"]') as HTMLButtonElement
    row.click()
    await nextTick()
    await nextTick()
    const restoreBtn = Array.from(document.querySelectorAll('button')).find((b) => b.textContent?.includes('回滚到此版本'))
    restoreBtn?.click()
    await nextTick()
    expect(document.body.textContent).toContain('回滚到此版本？')
    app.unmount()
  })
})
