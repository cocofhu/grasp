// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import enPages from '@/locales/en/pages.json'
import enCommon from '@/locales/en/common.json'
import type { AgentTool } from '@/plugins/api/shared/types'
import { registerStageLinks } from '../../lib/conversation/stageLinks'
import { provideConversationArtifacts } from '../../contracts/conversationArtifacts'
import AgentToolGroup from './AgentToolGroup.vue'

function mountGroup(tools: AgentTool[], busy = false, locale: 'zh-CN' | 'en' = 'zh-CN') {
  const i18n = createI18n({
    legacy: false,
    locale,
    messages: { 'zh-CN': { ...common, ...pages }, en: { ...enCommon, ...enPages } },
  })
  return mount(AgentToolGroup, {
    props: { tools, busy },
    global: { plugins: [i18n], stubs: { Icon: true } },
  })
}

describe('AgentToolGroup', () => {
  it('renders nothing without tools', () => {
    expect(mountGroup([]).find('[data-testid="agent-tool-group"]').exists()).toBe(false)
  })

  it('gives commands and edits their own line and folds consecutive reads and searches', () => {
    const w = mountGroup([
      { title: 'read_file', status: 'completed', summary: 'a.ts' },
      { title: 'read_file', status: 'completed', summary: 'b.ts' },
      { title: 'grep', status: 'completed', summary: 'foo' },
      { title: 'Shell', status: 'completed', summary: 'npm test' },
      { title: 'write', status: 'completed', summary: 'c.ts' },
      { title: 'read_file', status: 'completed', summary: 'd.ts' },
    ])
    const g = w.get('[data-testid="agent-tool-group"]')
    expect(g.attributes('data-state')).toBe('done')
    expect(g.text()).not.toMatch(/使用了|个工具/)
    const explore = w.findAll('[data-testid="agent-tool-explore"]')
    expect(explore).toHaveLength(1)
    expect(explore[0]!.get('[data-testid="agent-tool-explore-head"]').text()).toBe('已探索2 个文件 · 1 次搜索')
    expect(w.find('[data-testid="agent-tool-list"]').exists()).toBe(false)
    const lines = w.findAll('[data-testid="agent-tool-group"] > [data-testid="agent-tool-row"]')
    expect(lines.map((r) => r.text())).toEqual(['npm test', '已写入 c.ts', '已读取 d.ts'])
    expect(w.findAll('[data-testid="agent-tool-icon"]').map((i) => i.attributes('name'))).toEqual(['terminal', 'edit', 'doc'])
  })

  it('opens an explore line to its calls and closes it again', async () => {
    const w = mountGroup([{ title: 'Read', status: 'completed', summary: 'a.ts' }, { title: 'Glob', status: 'completed', summary: '*.vue' }])
    const head = w.get('[data-testid="agent-tool-explore-head"]')
    expect(head.attributes('aria-expanded')).toBe('false')
    await head.trigger('click')
    expect(head.attributes('aria-expanded')).toBe('true')
    expect(w.get('[data-testid="agent-tool-list"]').attributes('id')).toBe(head.attributes('aria-controls'))
    expect(w.findAll('[data-testid="agent-tool-list"] [data-testid="agent-tool-row"]').map((r) => r.text())).toEqual(['已读取 a.ts', '已查找 *.vue'])
    expect(w.findAll('[data-testid="agent-tool-list"] [data-testid="agent-tool-icon"]').map((i) => i.attributes('name'))).toEqual(['doc', 'search'])
    await head.trigger('click')
    expect(w.find('[data-testid="agent-tool-list"]').exists()).toBe(false)
  })

  it('keeps every live call on its own line and names the one still running', () => {
    const w = mountGroup([
      { title: 'LS', status: 'completed', summary: '.' },
      { title: 'LS', status: 'completed', summary: 'web/src' },
      { title: 'Read', status: 'completed', summary: 'web/src/a.ts' },
      { title: 'Grep', status: 'in_progress', summary: 'foo' },
    ], true)
    expect(w.find('[data-testid="agent-tool-explore"]').exists()).toBe(false)
    const rows = w.findAll('[data-testid="agent-tool-row"]')
    expect(rows.map((r) => r.attributes('data-state'))).toEqual(['done', 'done', 'done', 'running'])
    expect(rows.map((r) => r.text())).toEqual(['已列出文件', '已列出 src 中的文件', '已读取 a.ts', '正在搜索“foo”'])
    expect(rows[0]!.get('icon-stub').attributes('name')).toBe('folder')
    expect(rows[3]!.get('icon-stub').attributes('name')).toBe('search')
    expect(rows[3]!.get('icon-stub').classes()).toContain('agent-tool-running')
    expect(rows[2]!.get('[data-testid="agent-tool-summary"]').attributes('title')).toBe('web/src/a.ts')
  })

  it('names a failed command in the sentence', () => {
    const w = mountGroup([{ title: 'Shell', status: 'failed', summary: 'npm test', output: 'exit 1' }])
    expect(w.get('[data-testid="agent-tool-label"]').text()).toBe('命令执行失败（npm test）')
    expect(w.find('[data-testid="agent-tool-raw-name"]').exists()).toBe(false)
  })

  it('counts listings apart from searches', () => {
    const w = mountGroup([{ title: 'LS', summary: 'web' }, { title: 'Grep', summary: 'x' }, { title: 'LS', summary: 'docs' }])
    expect(w.get('[data-testid="agent-tool-explore-count"]').text()).toBe('1 次搜索 · 2 次列目录')
  })

  it('marks only running and failed calls, never a plain success', () => {
    const w = mountGroup(
      [
        { title: 'Shell', status: 'completed' },
        { title: 'Shell', status: 'running' },
        { title: 'write', status: 'failed' },
      ],
      true,
    )
    expect(w.get('[data-testid="agent-tool-group"]').attributes('data-state')).toBe('running')
    const rows = w.findAll('[data-testid="agent-tool-row"]')
    expect(rows.map((r) => r.attributes('data-state'))).toEqual(['done', 'running', 'failed'])
    expect(rows.map((r) => r.text())).toEqual(['运行命令', '运行命令运行中', '写入文件失败'])
    expect(w.findAll('[data-testid="agent-tool-label"]').map((l) => l.attributes('title'))).toEqual(['Shell', 'Shell', 'write'])
    expect(rows[1]!.get('icon-stub').attributes('name')).toBe('terminal')
    expect(rows[1]!.get('icon-stub').attributes('data-state')).toBe('running')
    expect(rows[2]!.get('icon-stub').attributes('name')).toBe('alert')
  })

  it('replays a working glyph on a calm loop and once more when the call ends', async () => {
    vi.useFakeTimers()
    try {
      const w = mountGroup([{ title: 'Shell', status: 'in_progress', summary: 'npm test' }], true)
      const key = () => Number(w.get('[data-testid="agent-tool-icon"]').attributes('motionkey'))
      await vi.advanceTimersByTimeAsync(0)
      expect(key()).toBe(1)
      await vi.advanceTimersByTimeAsync(1600 * 2)
      expect(key()).toBe(3)
      await w.setProps({ tools: [{ title: 'Shell', status: 'completed', summary: 'npm test' }] })
      expect(key()).toBe(4)
      await vi.advanceTimersByTimeAsync(5000)
      expect(key()).toBe(4)
    } finally {
      vi.useRealTimers()
    }
  })

  it('keeps rows restored from history still', async () => {
    vi.useFakeTimers()
    try {
      const w = mountGroup([{ title: 'Read', status: 'completed', summary: 'a.ts' }])
      await vi.advanceTimersByTimeAsync(3000)
      expect(Number(w.get('[data-testid="agent-tool-icon"]').attributes('motionkey'))).toBe(0)
    } finally {
      vi.useRealTimers()
    }
  })

  it('a still-running tool no longer spins once the turn ended', () => {
    const w = mountGroup([{ title: 'Shell', status: 'running' }, { title: 'x', status: 'pending' }], false)
    expect(w.find('[data-testid="agent-tool-group"]').attributes('data-state')).toBe('done')
    expect(w.findAll('[data-testid="agent-tool-icon"]').map((i) => i.attributes('data-state'))).toEqual(['done', 'done'])
  })

  it('failed wins over done when idle, and a failed read leaves the explore fold', () => {
    const w = mountGroup([
      { title: 'Read', status: 'completed', summary: 'a.ts' },
      { title: 'Read', status: 'failed', summary: 'missing.ts' },
      { title: 'Read', status: 'completed', summary: 'b.ts' },
    ])
    expect(w.get('[data-testid="agent-tool-group"]').attributes('data-state')).toBe('failed')
    expect(w.find('[data-testid="agent-tool-explore"]').exists()).toBe(false)
    expect(w.findAll('[data-testid="agent-tool-row"]').map((r) => r.attributes('data-state'))).toEqual(['done', 'failed', 'done'])
  })

  it('pluralises the explore count in English', () => {
    const one = mountGroup([{ title: 'Read' }, { title: 'Grep' }], false, 'en')
    expect(one.get('[data-testid="agent-tool-explore-count"]').text()).toBe('1 file · 1 search')
    const many = mountGroup([{ title: 'Read' }, { title: 'Read' }, { title: 'Grep' }, { title: 'Glob' }], false, 'en')
    expect(many.get('[data-testid="agent-tool-explore-head"]').text()).toBe('Explored2 files · 2 searches')
  })
})

describe('AgentToolGroup expanded prop', () => {
  it('follows the parent open state and still toggles locally', async () => {
    const w = mountGroup([{ title: 'Read' }, { title: 'Grep' }])
    expect(w.find('[data-testid="agent-tool-list"]').exists()).toBe(false)
    await w.setProps({ expanded: true })
    expect(w.find('[data-testid="agent-tool-list"]').exists()).toBe(true)
    await w.find('[data-testid="agent-tool-explore-head"]').trigger('click')
    expect(w.find('[data-testid="agent-tool-list"]').exists()).toBe(false)
    await w.setProps({ expanded: false })
    await w.setProps({ expanded: true })
    expect(w.find('[data-testid="agent-tool-list"]').exists()).toBe(true)
  })

  it('folds live reads once the turn ends', async () => {
    const w = mountGroup([{ title: 'Read' }, { title: 'Grep' }], true)
    expect(w.find('[data-testid="agent-tool-explore"]').exists()).toBe(false)
    expect(w.findAll('[data-testid="agent-tool-row"]')).toHaveLength(2)
    await w.setProps({ busy: false })
    expect(w.find('[data-testid="agent-tool-explore"]').exists()).toBe(true)
    expect(w.find('[data-testid="agent-tool-list"]').exists()).toBe(false)
  })
})

describe('AgentToolGroup details', () => {
  it('shows the summary and expands a call with input/output on its own', async () => {
    const w = mountGroup([
      { title: 'Shell', status: 'completed', summary: 'curl -sS http://x', input: '{\n  "command": "curl"\n}', output: 'ok' },
      { title: 'Read', status: 'completed', summary: 'a.ts' },
    ])
    expect(w.findAll('[data-testid="agent-tool-summary"]').map((s) => s.text())).toEqual(['curl -sS http://x', 'a.ts'])
    const toggles = w.findAll('[data-testid="agent-tool-row-toggle"]')
    expect(toggles).toHaveLength(1)
    expect(toggles[0]!.attributes('aria-expanded')).toBe('false')
    expect(w.find('[data-testid="agent-tool-detail"]').exists()).toBe(false)
    await toggles[0]!.trigger('click')
    expect(toggles[0]!.attributes('aria-expanded')).toBe('true')
    expect(w.get('[data-testid="agent-tool-detail"]').attributes('id')).toBe(toggles[0]!.attributes('aria-controls'))
    expect(w.find('[data-testid="agent-tool-input"]').text()).toContain('"command": "curl"')
    expect(w.find('[data-testid="agent-tool-output"]').text()).toBe('ok')
    expect(w.text()).toContain('入参')
    await toggles[0]!.trigger('click')
    expect(w.find('[data-testid="agent-tool-detail"]').exists()).toBe(false)
  })

  it('a call with only output shows just that section', async () => {
    const w = mountGroup([{ title: 'Shell', output: 'done' }])
    await w.find('[data-testid="agent-tool-row-toggle"]').trigger('click')
    expect(w.find('[data-testid="agent-tool-input"]').exists()).toBe(false)
    expect(w.find('[data-testid="agent-tool-output"]').text()).toBe('done')
  })
})

describe('AgentToolGroup Grasp-aware rows', () => {
  it('names Grasp MCP tools whatever prefix the agent adds, keeping the raw name in the tooltip', () => {
    const w = mountGroup([{ title: 'mcp__grasp__workspace_create', status: 'completed' }, { title: 'grasp-register_artifact', summary: 'spec.md' }, { title: 'custom_tool' }])
    const labels = w.findAll('[data-testid="agent-tool-label"]')
    expect(labels.map((l) => l.text())).toEqual(['创建工作区', '登记产物', 'custom_tool'])
    expect(labels[0]!.attributes('title')).toBe('mcp__grasp__workspace_create')
    expect(w.findAll('[data-testid="agent-tool-icon"]').map((i) => i.attributes('name'))).toEqual(['connector', 'artifact', 'sparkles'])
  })

  it('shows durations of a second or more', () => {
    const w = mountGroup([
      { title: 'Shell', durationMs: 42_000 },
      { title: 'Read', durationMs: 300 },
    ])
    expect(w.findAll('[data-testid="agent-tool-duration"]').map((d) => d.text())).toEqual(['42s'])
  })

  it('opens a failed call with its error', async () => {
    const w = mountGroup([
      { title: 'Shell', status: 'completed', output: 'ok' },
      { title: 'Shell', status: 'failed', summary: 'ls /missing', output: 'No such file' },
    ])
    const details = w.findAll('[data-testid="agent-tool-detail"]')
    expect(details).toHaveLength(1)
    expect(details[0]!.text()).toContain('No such file')
    expect(details[0]!.find('[data-testid="agent-tool-raw-name"]').exists()).toBe(false)
    const toggles = w.findAll('[data-testid="agent-tool-row-toggle"]')
    await toggles[1]!.trigger('click')
    expect(w.findAll('[data-testid="agent-tool-detail"]')).toHaveLength(0)
    await toggles[0]!.trigger('click')
    expect(w.findAll('[data-testid="agent-tool-detail"]')).toHaveLength(1)
  })
  it('keeps the raw name of a failed Grasp tool in its detail', () => {
    const w = mountGroup([{ title: 'mcp__grasp__workspace_create', status: 'failed', output: 'bad json' }])
    expect(w.get('[data-testid="agent-tool-raw-name"]').text()).toBe('mcp__grasp__workspace_create')
  })
})

describe('AgentToolGroup stage links', () => {
  it('does not borrow the sole mounted stage when no run identity was provided', async () => {
    const openArtifact = vi.fn()
    const unregister = registerStageLinks('another-conversation', {
      hasArtifact: () => true,
      openArtifact,
      canOpenPreview: () => true,
      openPreview: vi.fn(),
    })
    try {
      const w = mountGroup([{ title: 'register_artifact', status: 'completed', summary: 'plan.json' }, { title: 'set_preview', status: 'completed' }])
      await w.setProps({ expanded: true })
      expect(w.find('[data-testid="agent-tool-open-artifact"]').exists()).toBe(false)
      expect(w.find('[data-testid="agent-tool-open-preview"]').exists()).toBe(false)
      expect(openArtifact).not.toHaveBeenCalled()
      await w.setProps({ sessionId: 'missing-run' })
      expect(w.find('[data-testid="agent-tool-open-artifact"]').exists()).toBe(false)
      w.unmount()
    } finally {
      unregister()
    }
  })

  it('opens real artifacts and previews through the conversation workspace when available', async () => {
    const stageOpen = vi.fn()
    const open = vi.fn()
    const unregister = registerStageLinks('run-workspace', {
      hasArtifact: name => name === 'spec.md',
      openArtifact: stageOpen,
      canOpenPreview: () => true,
      openPreview: stageOpen,
    })
    try {
      const host = defineComponent({
        setup() {
          provideConversationArtifacts({ open })
          return () => h(AgentToolGroup, {
            sessionId: 'run-workspace', expanded: true,
            tools: [{ title: 'register_artifact', status: 'completed', summary: 'spec.md' }, { title: 'set_preview', status: 'completed' }],
          })
        },
      })
      const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })
      const w = mount(host, { global: { plugins: [i18n], stubs: { Icon: true } } })
      await w.get('[data-testid="agent-tool-open-artifact"]').trigger('click')
      await w.get('[data-testid="agent-tool-open-preview"]').trigger('click')
      expect(open.mock.calls).toEqual([[{ name: 'spec.md', sessionId: 'run-workspace' }], [{ sessionId: 'run-workspace', preview: true }]])
      expect(stageOpen).not.toHaveBeenCalled()
      w.unmount()
    } finally {
      unregister()
    }
  })

  function mountWithStage(tools: AgentTool[], artifacts: string[], preview: boolean) {
    const opened: string[] = []
    const unregister = registerStageLinks('run-1', {
      hasArtifact: (n) => artifacts.includes(n),
      openArtifact: (n) => opened.push(n),
      canOpenPreview: () => preview,
      openPreview: () => opened.push('preview'),
    })
    const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })
    const w = mount(AgentToolGroup, { props: { tools, sessionId: 'run-1', expanded: true }, global: { plugins: [i18n], stubs: { Icon: true } } })
    return { w, opened, unregister }
  }

  it('opens the artifact a finished call wrote and the preview it registered', async () => {
    const { w, opened, unregister } = mountWithStage(
      [
        { title: 'register_artifact', status: 'completed', summary: 'plan.json' },
        { title: 'register_artifact', status: 'completed', summary: 'spec.md' },
        { title: 'register_artifact', status: 'completed', summary: 'gone.md' },
        { title: 'set_preview', status: 'completed' },
        { title: 'register_artifact', status: 'failed', summary: 'research.json' },
      ],
      ['plan.json', 'spec.md', 'research.json'],
      true,
    )
    const views = w.findAll('[data-testid="agent-tool-open-artifact"]')
    expect(views.map((v) => v.attributes('title'))).toEqual(['plan.json', 'spec.md'])
    expect(views[0]!.text()).toBe('查看')
    await views[1]!.trigger('click')
    await w.find('[data-testid="agent-tool-open-preview"]').trigger('click')
    expect(opened).toEqual(['spec.md', 'preview'])
    unregister()
    await w.setProps({ tools: [{ title: 'register_artifact', status: 'completed', summary: 'plan.json' }] })
    expect(w.find('[data-testid="agent-tool-open-artifact"]').exists()).toBe(false)
  })

  it('offers no preview link when the stage cannot show one', () => {
    const { w, unregister } = mountWithStage([{ title: 'set_preview', status: 'completed' }], [], false)
    expect(w.find('[data-testid="agent-tool-open-preview"]').exists()).toBe(false)
    unregister()
  })
})
