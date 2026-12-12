import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import zhCommon from '@/locales/zh-CN/common.json'
import zhPages from '@/locales/zh-CN/pages.json'
import zhNav from '@/locales/zh-CN/nav.json'
import zhRoute from '@/locales/zh-CN/route.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'
import enNav from '@/locales/en/nav.json'
import enRoute from '@/locales/en/route.json'

describe('user-facing copy remediation keys', () => {
  const zh = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...zhCommon, ...zhPages } },
  })
  const en = createI18n({
    legacy: false,
    locale: 'en',
    messages: { en: { ...enCommon, ...enPages } },
  })

  it('admin list async-state copy matches Demo lock (creating/retry/four-state)', () => {
    expect(zh.global.t('common.buttons.creating')).toBe('创建中…')
    expect(en.global.t('common.buttons.creating')).toBe('Creating…')
    expect(zh.global.t('common.buttons.retry')).toBe('重试')
    expect(en.global.t('common.buttons.retry')).toBe('Retry')
    expect(zh.global.t('common.asyncState.loadFailedTitle')).toBe('加载失败')
    expect(en.global.t('common.asyncState.loadFailedTitle')).toBe('Failed to load')
    expect(zh.global.t('common.asyncState.loadFailedDesc')).toBe('无法获取列表，请稍后重试。')
    expect(en.global.t('common.asyncState.loadFailedDesc')).toBe('Could not fetch the list. Please retry.')
    expect(zh.global.t('common.asyncState.permissionDeniedTitle')).toBe('权限不足')
    expect(en.global.t('common.asyncState.permissionDeniedTitle')).toBe('Permission denied')
    expect(zh.global.t('common.asyncState.permissionDeniedDesc')).toBe(
      '你没有查看此资源的权限，可重试或联系管理员。',
    )
    expect(en.global.t('common.asyncState.permissionDeniedDesc')).toBe(
      'You do not have access to this resource. Retry or contact an admin.',
    )
    expect(zh.global.t('common.buttons.deleting')).toBe('删除中…')
    expect(en.global.t('common.buttons.deleting')).toBe('Deleting…')
    expect(zh.global.t('common.buttons.saving')).toBe('保存中…')
    expect(en.global.t('common.buttons.saving')).toBe('Saving…')
  })

  it('sandbox and shared-defaults copy name workflow runs and Solo sessions', () => {
    expect(zh.global.t('pages.sandboxes.empty')).toContain('Solo 会话')
    expect(en.global.t('pages.sandboxes.empty')).toMatch(/Solo sessions/)
    expect(zh.global.t('pages.workspace.sharedAgent.extendHint')).toContain('Run 与 Solo 会话')
    expect(en.global.t('pages.workspace.sharedAgent.extendHint')).toMatch(/Runs and Solo sessions/)
  })

  // Freeze contract: Approve opening hint stays exact zh「请先描述目标…」(en existing).
  // Scope is this placeholder only — skipInputPlaceholder is intentionally not locked here.
  it('clarify empty chat asks the user to state the goal first', () => {
    expect(zh.global.t('pages.clarify.clarifyInputPlaceholder')).toBe('请先描述目标…')
    expect(en.global.t('pages.clarify.clarifyInputPlaceholder')).toMatch(/goal first/i)
    expect(zh.global.t('pages.clarify.clarifyEmptyHint')).toContain('先说明本次要做的目标')
    expect(en.global.t('pages.clarify.clarifyEmptyHint')).toMatch(/goal first/i)
  })

  it('clarify empty-fail retry copy is user-facing (plan g1.1)', () => {
    expect(zh.global.t('pages.clarify.emptyFailTitle')).toBe('本轮没有输出')
    expect(zh.global.t('pages.clarify.retry')).toBe('重试')
    expect(en.global.t('pages.clarify.emptyFailTitle')).toMatch(/no output/i)
    expect(en.global.t('pages.clarify.retry')).toBe('Retry')
  })

  it('run list page title is 运行记录 not the terse 运行', () => {
    expect(zh.global.t('pages.runList.title')).toBe('运行记录')
    expect(en.global.t('pages.runList.title')).toBe('Run history')
    expect(zh.global.t('pages.runList.subtitle')).toBe('按工作流与状态筛选')
    expect(zhRoute.route.runs).toBe('运行记录')
    expect(enRoute.route.runs).toBe('Run history')
  })

  it('uses New request and Conversation consistently in navigation and page titles', () => {
    expect(zhNav.nav.dashboard).toBe('新需求')
    expect(zhRoute.route.dashboard).toBe('新需求')
    expect(zhNav.nav.dashboard).toBe(zhRoute.route.dashboard)
    expect(zhRoute.route.gates).toBe('对话')
    expect(enNav.nav.dashboard).toBe('New request')
    expect(enRoute.route.dashboard).toBe('New request')
    expect(enNav.nav.dashboard).toBe(enRoute.route.dashboard)
    expect(enRoute.route.gates).toBe('Conversation')
  })

  it('uses 智能体 for zh-CN agent nav/route/page title and points empty copy at the switcher', () => {
    expect(zhNav.nav.agents).toBe('智能体')
    expect(zhRoute.route.agents).toBe('智能体')
    expect(zh.global.t('pages.agentStudio.tree.title')).toBe('智能体')
    expect(zh.global.t('pages.agentStudio.switcher.choose')).toBe('选择智能体')
    expect(enNav.nav.agents).toBe('Agent studio')
    expect(enRoute.route.agents).toBe('Agent studio')
    expect(zh.global.t('pages.agentStudio.tree.noSelection')).toBe('未选中 Agent。')
    expect(en.global.t('pages.agentStudio.tree.noSelection')).toBe('No agent selected.')
    expect(zh.global.t('pages.agentStudio.tree.noSelection')).not.toContain('Agent 管理')
    expect(en.global.t('pages.agentStudio.tree.noSelection')).not.toMatch(/agent management/i)
    expect(zh.global.t('pages.agentStudio.tree.contextRename')).toBe('重命名')
    expect(zh.global.t('pages.agentStudio.tree.contextDelete')).toBe('删除')
    expect(en.global.t('pages.agentStudio.tree.contextRename')).toBe('Rename')
    expect(en.global.t('pages.agentStudio.tree.contextDelete')).toBe('Delete')
  })

  it('unknown model display name settings copy avoids 分桶 jargon', () => {
    const keys = [
      'pages.workspace.unknownModelDisplayNameLabel',
      'pages.workspace.unknownModelDisplayNamePlaceholder',
      'pages.workspace.unknownModelDisplayNameHelp',
      'pages.workspace.unknownModelDisplayNameClear',
    ]
    for (const k of keys) {
      expect(zh.global.t(k)).not.toMatch(/分桶/)
      expect(en.global.t(k)).not.toMatch(/unbucket/i)
    }
    expect(zh.global.t('pages.workspace.unknownModelDisplayNameLabel')).toBe('未知模型显示名')
    expect(zh.global.t('pages.tokenByModel.unknownBadge')).toBe('未知')
  })

  it('user-facing copy no longer mentions the removed workspace assistant', () => {
    const keys = [
      'pages.agentStudio.dialogs.renameCascadeHint',
    ] as const
    for (const key of keys) {
      expect(zh.global.t(key), key).not.toMatch(/工作区助手|助手设置/)
      expect(en.global.t(key), key).not.toMatch(/Workspace assistant|Assistant settings/i)
      expect(zh.global.t(key), key).not.toMatch(/(?<![A-Za-z0-9_-])PM(?![A-Za-z0-9_-])/)
      expect(en.global.t(key), key).not.toMatch(/(?<![A-Za-z0-9_-])PM(?![A-Za-z0-9_-])/)
    }

    expect(en.global.t('pages.board.tokenStats.chat')).toBe('pages.board.tokenStats.chat')
    expect(zh.global.t('pages.board.tokenStats.workflow')).toBe('工作流')
    expect(en.global.t('pages.board.tokenStats.workflow')).toBe('Workflow')
    // Do not verify Title Case with case-insensitive /workflow/ substring
    expect(en.global.t('pages.board.tokenStats.workflow')).not.toBe('workflow')

    expect(zh.global.t('pages.appPreview.novnc.inspect')).toBe('取点标注')
    expect(zh.global.t('pages.appPreview.novnc.cancelInspect')).toBe('取消标注')
    expect(en.global.t('pages.appPreview.novnc.inspect')).toBe('Pick to annotate')
    expect(en.global.t('pages.appPreview.novnc.cancelInspect')).toBe('Cancel annotation')
    expect(zh.global.t('pages.appPreview.novnc.cancelInspect')).not.toMatch(/取消取点/)

    // MCP server ids stay as protocol names
  })

  it('zh-CN bundle says 工作流, never the retired pipeline wording', () => {
    const retired = '\u6d41\u6c34\u7ebf'
    const bundles = import.meta.glob<Record<string, unknown>>('./zh-CN/*.json', {
      eager: true,
      import: 'default',
    })
    expect(Object.keys(bundles).length).toBeGreaterThan(0)
    const hits: string[] = []
    const walk = (node: unknown, path: string) => {
      if (typeof node === 'string') {
        if (node.includes(retired)) hits.push(`${path}: ${node}`)
      } else if (node && typeof node === 'object') {
        for (const [k, v] of Object.entries(node)) walk(v, path ? `${path}.${k}` : k)
      }
    }
    for (const [file, messages] of Object.entries(bundles)) walk(messages, file)
    expect(hits).toEqual([])
  })
})
