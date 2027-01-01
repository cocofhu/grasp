// @vitest-environment happy-dom
import { createApp, defineComponent, nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'

const mocks = vi.hoisted(() => ({
  listAgents: vi.fn(),
  saveAgent: vi.fn(),
  getAgent: vi.fn(),
  exportAgent: vi.fn(),
  renameAgent: vi.fn(),
  deleteAgent: vi.fn(),
  exportInstallationAgents: vi.fn(),
  triggerImport: vi.fn(),
}))

vi.mock('@plugins/agent/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/agent/web/contracts/client')>('@plugins/agent/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      listAgents: mocks.listAgents,
      saveAgent: mocks.saveAgent,
      getAgent: mocks.getAgent,
      exportAgent: mocks.exportAgent,
      renameAgent: mocks.renameAgent,
      deleteAgent: mocks.deleteAgent,
      exportInstallationAgents: mocks.exportInstallationAgents,
    },
  }
})

vi.mock('@plugins/identity/web/contracts/useInstallationContext', async () => {
  const { ref } = await import('vue')
  const installation = ref({ name: 'Workspace', description: '', variables: [] })
  return { useInstallationContext: () => ({ installation, ensureLoaded: async () => installation.value, reload: async () => installation.value }) }
})

vi.mock('@/plugins/api/composables/useBreakpoint', async () => {
  const { ref } = await import('vue')
  return { useBreakpoint: () => ({ isMobile: ref(false) }) }
})

vi.mock('./useAgentImport', async () => {
  const { ref } = await import('vue')
  return {
    useAgentImport: () => ({
      fileInput: ref(null),
      showDiscardConfirm: ref(false),
      showConflict: ref(false),
      showImportError: ref(false),
      importError: ref(''),
      conflictName: ref(''),
      conflictAction: ref('rename'),
      renameValue: ref(''),
      renameError: ref(''),
      showBatchConflict: ref(false),
      batchConflictNames: ref([]),
      triggerImport: mocks.triggerImport,
      onDiscardCancel: vi.fn(),
      onDiscardConfirm: vi.fn(),
      handleFileChange: vi.fn(),
      selectConflict: vi.fn(),
      closeConflict: vi.fn(),
      confirmConflict: vi.fn(),
      closeBatchConflict: vi.fn(),
      confirmBatchRename: vi.fn(),
      confirmBatchOverwrite: vi.fn(),
    }),
  }
})

import { useAgentStudio } from './useAgentStudio'

class MockResizeObserver {
  observe = vi.fn()
  disconnect = vi.fn()
  unobserve = vi.fn()
  constructor(_cb: ResizeObserverCallback) {}
}

async function withAgentStudio(path = '/agents?agent=agent-a') {
  let studio!: ReturnType<typeof useAgentStudio>
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { template: '<div />' } },
      { path: '/agents', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  await router.isReady()
  const Comp = defineComponent({
    setup() {
      studio = useAgentStudio()
      return () => null
    },
  })
  const app = createApp(Comp)
  app.use(i18n)
  app.use(router)
  app.mount(document.createElement('div'))
  return { studio, app, router }
}

describe('useAgentStudio', () => {
  beforeEach(() => {
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
    for (const fn of Object.values(mocks)) fn.mockReset()

    mocks.listAgents.mockResolvedValue([
      { name: 'agent-a', acpBackend: 'cursor' },
      { name: 'agent-b', acpBackend: 'cursor' },
    ])
    mocks.saveAgent.mockResolvedValue({ name: 'agent-a', acpBackend: 'cursor' })
    mocks.getAgent.mockResolvedValue({ name: 'agent-a', acpBackend: 'cursor' })
    mocks.exportAgent.mockResolvedValue(new Blob(['x']))
    mocks.renameAgent.mockResolvedValue({ name: 'agent-z', acpBackend: 'cursor' })
    mocks.deleteAgent.mockResolvedValue({ status: 'ok' })
    mocks.exportInstallationAgents.mockResolvedValue({ blob: new Blob(['zip']), filename: 'installation-agents.zip' })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('keeps later keystrokes dirty when a manual save waits behind an icon change', async () => {
    mocks.listAgents.mockResolvedValue([{ name: 'agent-a', acpBackend: 'cursor', revision: 'v1' }])
    let finish!: () => void
    mocks.saveAgent.mockReturnValueOnce(new Promise(resolve => { finish = () => resolve({ revision: 'v2' }) }))
      .mockResolvedValueOnce({ revision: 'v3' })
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    const draft = studio.draft.value!
    draft.env = [{ k: 'APP_ENV', v: 'submit-this' }]
    draft.icon = { iconId: 'book', color: 'blue' }
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0]).toMatchObject({ revision: 'v1', env: {} })
    const manual = studio.save()
    draft.env[0]!.v = 'still typing'
    finish()
    expect(await manual).toBe(true)
    expect(mocks.saveAgent.mock.calls[1][0]).toMatchObject({ revision: 'v2', env: { APP_ENV: 'submit-this' } })
    expect(studio.changed.value).toEqual(new Set(['env']))
    expect(studio.justSaved.value).toBe(false)
    await studio.save()
    expect(mocks.saveAgent.mock.calls[2][0]).toMatchObject({ revision: 'v3', env: { APP_ENV: 'still typing' } })
    app.unmount()
  })

  it('coalesces settings only on the same side of a manual save', async () => {
    let finish!: () => void
    mocks.saveAgent.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    const draft = studio.draft.value!
    draft.icon = { iconId: 'book', color: 'blue' }
    await flushPromises()
    draft.icon = { iconId: 'book', color: 'green' }
    draft.env = [{ k: 'FLAG', v: 'yes' }]
    await nextTick()
    const manual = studio.save()
    draft.icon = { iconId: 'book', color: 'red' }
    await nextTick()
    finish()
    await manual
    await flushPromises()
    expect(mocks.saveAgent.mock.calls.map(([a]) => [a.icon.color, a.env.FLAG])).toEqual([
      ['blue', undefined], ['green', undefined], ['green', 'yes'], ['red', 'yes'],
    ])
    expect(studio.dirty.value).toBe(false)
    app.unmount()
  })

  it('keeps drafts and never retries a conflict without the original revision', async () => {
    mocks.listAgents.mockResolvedValue([{ name: 'agent-a', acpBackend: 'cursor', revision: 'old' }])
    mocks.saveAgent.mockRejectedValue({ status: 409 })
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    const draft = studio.draft.value!
    draft.files.push({ path: 'AGENTS.md', content: 'keep me' })
    draft.icon = { iconId: 'book', color: 'blue' }
    await flushPromises()
    expect(studio.autoError.value).toBeTruthy()
    studio.retrySettings()
    await flushPromises()
    expect(await studio.save()).toBe(false)
    expect(studio.dirty.value).toBe(true)
    expect(draft.files[0]!.content).toBe('keep me')
    expect(mocks.saveAgent.mock.calls.map(([payload]) => payload.revision)).toEqual(['old', 'old', 'old'])
    expect(studio.agents.value[0]!.icon).toBeUndefined()
    app.unmount()
  })

  it('keeps an existing stdio argument vector intact on an unrelated autosave', async () => {
    const args = ['--name', '  spaces  ', '', 'one\ntwo', 'line\r\nbreak']
    mocks.listAgents.mockResolvedValue([{ name: 'agent-a', acpBackend: 'cursor', mcp: [{ name: 'tools', command: 'example', args }] }])
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.draft.value!.icon = { iconId: 'book', color: 'blue' }
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0].mcp[0].args).toEqual(args)
    expect(studio.dirty.value).toBe(false)
    app.unmount()
  })

  it('serializes rapid permission changes, including switching back before the first write resolves', async () => {
    mocks.listAgents.mockResolvedValue([{ name: 'agent-a', acpBackend: 'codex', capabilities: {} }])
    let finish!: () => void
    mocks.saveAgent.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    const draft = studio.draft.value!
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    draft.files.push({ path: 'AGENTS.md', content: 'in progress' })
    draft.capabilities!.tools = ['send_message']
    await flushPromises()
    expect(studio.saving.value).toBe(true)
    draft.capabilities!.tools = ['create_session']
    await nextTick()
    draft.capabilities!.tools = []
    await nextTick()
    draft.icon = { iconId: 'book', color: 'blue' }
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)
    expect(mocks.saveAgent.mock.calls[0][0]).toMatchObject({ files: [], capabilities: { tools: ['send_message'] } })
    finish()
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(2)
    expect(mocks.saveAgent.mock.calls[1][0]).toMatchObject({ files: [], capabilities: {}, icon: draft.icon })
    expect(studio.saving.value).toBe(false)
    expect([...studio.changed.value]).toEqual(['instructions'])
    studio.discardUnsavedChanges()
    await flushPromises()
    expect(studio.dirty.value).toBe(false)
    expect(studio.draft.value!.icon).toEqual(draft.icon)
    expect(mocks.saveAgent).toHaveBeenCalledTimes(2)
    app.unmount()
  })

  it('saves the new model, CLI, config directory and managed region without collecting other drafts', async () => {
    mocks.listAgents.mockResolvedValue([{
      name: 'agent-a', acpBackend: 'codebuddy', env: { GRASP_CODEBUDDY_REGION: 'ioa', FLAG: 'saved' },
      layout: { configRoot: '/root/.codebuddy', workspaceDir: '/work' },
    }])
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    const draft = studio.draft.value!
    draft.files.push({ path: 'skills/review/SKILL.md', content: 'draft' })
    draft.modelBinding = { kind: 'configuration', configurationId: 'team' }
    draft.acpBackend = 'trae'
    draft.layout.configRoot = '/root/.trae'
    draft.env = [{ k: 'FLAG', v: 'draft' }, { k: 'GRASP_TRAE_REGION', v: 'intl' }]
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)
    const payload = mocks.saveAgent.mock.calls[0][0]
    expect(payload).toMatchObject({
      acpBackend: 'trae', modelBinding: draft.modelBinding,
      layout: { configRoot: '/root/.trae', workspaceDir: '/work' }, files: [],
    })
    expect(payload.env).toEqual({ FLAG: 'saved', GRASP_TRAE_REGION: 'intl' })
    expect(studio.changed.value).toEqual(new Set(['env', 'skills']))
    await studio.save()
    expect(mocks.saveAgent.mock.calls[1][0]).toMatchObject({ env: { FLAG: 'draft' }, modelBinding: draft.modelBinding })
    expect(studio.dirty.value).toBe(false)
    app.unmount()
  })

  it('keeps MCP and subsequent choices in order and waits for pending saves before switching', async () => {
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    let finish!: () => void
    mocks.saveAgent.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
    const saved = studio.saveMcp([{ name: 'docs', transport: 'url', url: 'https://example.test', command: '', args: '', env: [], headers: [] }])
    studio.draft.value!.icon = { iconId: 'book', color: 'blue' }
    await flushPromises()
    const switching = studio.chooseAgent('agent-b')
    expect(studio.activeName.value).toBe('agent-a')
    finish()
    expect(await saved).toBe(true)
    await switching
    expect(mocks.saveAgent.mock.calls[1][0]).toMatchObject({ name: 'agent-a', mcp: [{ name: 'docs' }], icon: { iconId: 'book' } })
    expect(studio.activeName.value).toBe('agent-b')
    expect(studio.draft.value!.mcp).toEqual([])
    expect(studio.dirty.value).toBe(false)
    app.unmount()
  })

  it('protects manual edits on reload and navigation, then removes the guard after saving', async () => {
    const { studio, app, router } = await withAgentStudio()
    await flushPromises()
    const reload = () => window.dispatchEvent(new Event('beforeunload', { cancelable: true }))
    expect(reload()).toBe(true)
    studio.draft.value!.env.push({ k: 'LOCAL', v: 'draft' })
    await flushPromises()
    expect(reload()).toBe(false)
    const attempt = router.push('/')
    await flushPromises()
    expect(studio.leaveConfirmCfg.value).not.toBeNull()
    studio.leaveConfirmCancel()
    await attempt
    expect(router.currentRoute.value.path).toBe('/agents')
    expect(studio.dirty.value).toBe(true)
    const leaving = router.push('/')
    await flushPromises()
    await studio.leaveConfirmSave()
    await leaving
    expect(router.currentRoute.value.path).toBe('/')
    expect(mocks.saveAgent.mock.calls[0][0].env).toEqual({ LOCAL: 'draft' })
    expect(reload()).toBe(true)
    app.unmount()
  })

  it('loads agents on mount and selects query agent', async () => {
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    await nextTick()

    expect(studio.hasInitialLoaded.value).toBe(true)
    expect(studio.agents.value.length).toBe(2)
    expect(studio.activeName.value).toBe('agent-a')
    expect(studio.tab.value).toBe('instructions')

    studio.closeFullNameTip()

    window.dispatchEvent(new Event('resize'))
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))

    studio.openCreateAgent()
    studio.openSidebarSheet()
    expect(studio.showSidebarSheet.value).toBe(true)
    studio.closeSidebarSheet()
    expect(studio.showSidebarSheet.value).toBe(false)
    studio.requestStudioTab('mcp')
    studio.leaveConfirmCancel()
    studio.requestStudioTab('instructions')
    expect(studio.tab.value).toBe('instructions')
    studio.discardUnsavedChanges()
    studio.showToast('ok')
    studio.chooseAgent('agent-b')
    studio.chooseAgentFromSheet('agent-a')
    studio.onWizardCreated({ name: 'agent-c', acpBackend: 'cursor' } as never)
    await studio.load()
    await studio.save()
    await studio.select('agent-a')

    app.unmount()
  })

  it('allows rename and delete for existing role names', async () => {
    mocks.listAgents.mockResolvedValue([
      { name: '需求澄清', acpBackend: 'cursor' },
      { name: '自建', acpBackend: 'cursor' },
    ])
    const { studio, app } = await withAgentStudio('/agents?agent=自建')
    await flushPromises()
    studio.openRenameAgent('需求澄清')
    studio.confirmDeleteAgent('需求澄清')
    expect(studio.promptCfg.value?.title).toBeTruthy()
    expect(studio.confirmCfg.value?.title).toBeTruthy()
    expect(mocks.renameAgent).not.toHaveBeenCalled()
    expect(mocks.deleteAgent).not.toHaveBeenCalled()
    studio.openRenameAgent('自建')
    expect(studio.promptCfg.value?.title).toBeTruthy()
    app.unmount()
  })

  it('follows a rename only when the open agent is the one renamed', async () => {
    mocks.renameAgent.mockImplementation(async (_from: string, next: string) => ({ name: next, acpBackend: 'cursor' }))
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.draft.value!.files.push({ path: 'note.md', content: 'dirty' })
    expect(studio.dirty.value).toBe(true)

    studio.openRenameAgent('agent-b')
    expect(studio.promptCfg.value?.hint).toContain('助手目录')
    expect(studio.promptCfg.value?.validate('')).toBeTruthy()
    expect(studio.promptCfg.value?.validate('bad name')).toBeTruthy()
    studio.promptValue.value = 'agent-b2'
    await studio.promptOk()
    await flushPromises()

    expect(mocks.renameAgent).toHaveBeenCalledWith('agent-b', 'agent-b2')
    expect(studio.activeName.value).toBe('agent-a')
    expect(studio.draft.value?.files.some((file) => file.path === 'note.md')).toBe(true)
    expect(studio.dirty.value).toBe(true)
    expect(studio.agents.value.map((agent) => agent.name)).toEqual(['agent-a', 'agent-b2'])
    expect(studio.confirmCfg.value).toBeNull()

    studio.openRenameAgent('agent-a')
    studio.promptValue.value = 'agent-z'
    await studio.promptOk()
    await flushPromises()
    expect(mocks.renameAgent).toHaveBeenCalledWith('agent-a', 'agent-z')
    expect(studio.activeName.value).toBe('agent-z')
    expect(studio.draft.value?.files[0]?.content).toBe('dirty')
    studio.draft.value!.icon = { iconId: 'book', color: 'blue' }
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0]).toMatchObject({ name: 'agent-z', files: [] })
    expect(studio.promptCfg.value).toBeNull()
    app.unmount()
  })

  it('keeps the rename dialog open and the list unchanged when rename fails', async () => {
    mocks.renameAgent.mockRejectedValueOnce(new Error('rename failed'))
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.openRenameAgent('agent-b')
    studio.promptValue.value = 'agent-b2'
    await studio.promptOk()
    await flushPromises()
    expect(studio.promptCfg.value).not.toBeNull()
    expect(studio.promptError.value).toContain('rename failed')
    expect(studio.activeName.value).toBe('agent-a')
    expect(studio.agents.value.map((agent) => agent.name)).toEqual(['agent-a', 'agent-b'])
    app.unmount()
  })

  it('clears selection after deleting the open agent and leaves another draft alone', async () => {
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.draft.value!.files.push({ path: 'note.md', content: 'dirty' })
    studio.confirmDeleteAgent('agent-b')
    expect(studio.confirmCfg.value?.danger).toBe(true)
    expect(studio.confirmCfg.value?.message).toContain('agent-b')
    expect(studio.confirmCfg.value?.message).toContain('不可恢复')
    await studio.confirmOk()
    await flushPromises()
    expect(mocks.deleteAgent).toHaveBeenCalledWith('agent-b')
    expect(studio.activeName.value).toBe('agent-a')
    expect(studio.draft.value?.files.some((file) => file.path === 'note.md')).toBe(true)
    expect(studio.agents.value.map((agent) => agent.name)).toEqual(['agent-a'])

    studio.confirmDeleteAgent('agent-a')
    await studio.confirmOk()
    await flushPromises()
    expect(studio.activeName.value).toBe('')
    expect(studio.draft.value).toBeNull()
    expect(studio.agents.value).toEqual([])
    app.unmount()
  })

  it('lists agents directly and selects by their stable name', async () => {
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    expect(studio.treeNodes.value.map((row) => row.id)).toEqual(['agent-a', 'agent-b'])
    expect(studio.activeTreeKey.value).toBe('agent-a')
    studio.onTreeSelect('agent-b')
    await flushPromises()
    expect(studio.activeName.value).toBe('agent-b')
    expect(studio.activeTreeKey.value).toBe('agent-b')
    app.unmount()
  })

  it('imports directly into the workspace', async () => {
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.triggerImport()
    expect(mocks.triggerImport).toHaveBeenCalledTimes(1)
    expect(mocks.triggerImport).toHaveBeenLastCalledWith()
    studio.onImportInstallation()
    expect(mocks.triggerImport).toHaveBeenCalledTimes(2)
    expect(mocks.triggerImport).toHaveBeenLastCalledWith()
    app.unmount()
  })

  it('opens the individual Agent wizard', async () => {
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.openCreateAgent()
    expect(studio.showCreateWizard.value).toBe(true)
    app.unmount()
  })

  it('exports an installation bundle after the secrets confirmation', async () => {
    const createObjectURL = vi.fn(() => 'blob:x')
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL, revokeObjectURL: vi.fn() }))
    const { studio, app } = await withAgentStudio()
    await flushPromises()

    studio.onExportInstallation()
    expect(studio.pendingBundleExport.value).toBe(true)
    expect(studio.showBundleSecrets.value).toBe(true)
    expect(mocks.exportInstallationAgents).not.toHaveBeenCalled()
    await studio.confirmBundleSecrets()
    expect(mocks.exportInstallationAgents).toHaveBeenCalledWith()
    expect(createObjectURL).toHaveBeenCalled()
    expect(studio.showBundleSecrets.value).toBe(false)
    expect(studio.pendingBundleExport.value).toBe(false)
    app.unmount()
  })

  it('switching to capabilities then back to instructions stays clean', async () => {
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    expect(studio.dirty.value).toBe(false)
    studio.requestStudioTab('capabilities')
    await nextTick()
    expect(studio.tab.value).toBe('capabilities')
    expect(studio.dirty.value).toBe(false)
    studio.requestStudioTab('instructions')
    await nextTick()
    expect(studio.dirty.value).toBe(false)
    app.unmount()
  })

  it('editing capabilities marks dirty; save sends them and discard restores', async () => {
    mocks.listAgents.mockResolvedValue([
      {
        name: 'agent-a',
        acpBackend: 'cursor',
        capabilities: {},
      },
    ])
    mocks.saveAgent.mockImplementation(async (payload: { name: string }) => payload)
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    expect(studio.dirty.value).toBe(false)
    studio.requestStudioTab('capabilities')
    studio.draft.value!.capabilities!.tools = ['send_message']
    expect(studio.dirty.value).toBe(true)
    const saved = await studio.save()
    expect(saved).toBe(true)
    expect(mocks.saveAgent.mock.calls.at(-1)?.[0]).toMatchObject({
      capabilities: { tools: ['send_message'] },
    })
    expect(studio.dirty.value).toBe(false)

    studio.draft.value!.capabilities!.tools = ['create_session']
    expect(studio.dirty.value).toBe(true)
    studio.discardUnsavedChanges()
    await nextTick()
    expect(studio.draft.value!.capabilities!.tools).toEqual(['send_message'])
    expect(studio.dirty.value).toBe(false)
    app.unmount()
  })

  it('refuses to save an oversized draft even when files were added outside the uploader', async () => {
    mocks.listAgents.mockResolvedValue([{ name: 'agent-a', acpBackend: 'cursor' }])
    mocks.saveAgent.mockReset()
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.draft.value!.files = Array.from({ length: 4097 }, (_, i) => ({ path: 'skills/docs/' + i, content: '' }))
    expect(await studio.save()).toBe(false)
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    expect(studio.error.value).toBeTruthy()
    app.unmount()
  })

  it('save rejects invalid capabilities and opens the capabilities tab', async () => {
    mocks.listAgents.mockResolvedValue([
      {
        name: 'agent-a',
        acpBackend: 'cursor',
        capabilities: {},
      },
    ])
    mocks.saveAgent.mockReset()
    const { studio, app } = await withAgentStudio()
    await flushPromises()
    studio.requestStudioTab('instructions')
    studio.draft.value!.capabilities = { tools: ['unsupported'] }
    expect(await studio.save()).toBe(false)
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    expect(studio.tab.value).toBe('capabilities')
    app.unmount()
  })
})
