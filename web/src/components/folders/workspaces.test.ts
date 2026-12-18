// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { vHoverInk } from '@/lib/shared/hoverInkDirective'
import { i18n } from '@/lib/shared/i18n'
import { api } from '@/lib/api/api'
import type { Folder, MergeReview, Proposal, Space } from '@/lib/api/clients/foldersClient'
import type { SoloSession } from '@/lib/api/apiTypes'
import { drafts, discardDrafts } from '@/lib/solo/sessionDrafts'
import { resetFolders, useFolders } from '@/lib/solo/useFolders'
import FolderManager from './FolderManager.vue'
import RepoReview from './RepoReview.vue'
import HandoffDialog from './HandoffDialog.vue'
import ConversationActions from './ConversationActions.vue'

const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/solo/:id', component: { render: () => null } }],
})
const global = { plugins: [i18n, router], directives: { 'hover-ink': vHoverInk }, stubs: { teleport: true } }
const t = (key: string) => i18n.global.t('folders.' + key)
const root: Space = {
  id: 'root',
  folderId: 'f',
  name: 'Default',
  ready: true,
  repos: ['api', 'web'].map((projectId) => ({
    projectId,
    name: projectId,
    repoDirName: projectId,
    ready: true,
    branch: 'main',
  })),
}
const child: Space = {
  ...root,
  id: 'child',
  name: 'Cart',
  parentId: 'root',
  repos: root.repos.map((row) => ({ ...row, branch: 'cart' })),
}
const partial: Space = {
  ...child,
  id: 'partial',
  name: 'Fix',
  parentId: child.id,
  ready: false,
  repos: [child.repos[0]!, { ...child.repos[1]!, ready: false, error: 'branchConflict' }],
}
const folder: Folder = { id: 'f', name: 'Shop', personal: false, defaultSpaceId: 'root', spaces: [root, child] }
const session = {
  id: 'source',
  agentName: 'Owner',
  spaceId: child.id,
  folderId: folder.id,
  status: 'running',
} as SoloSession
const proposal: Proposal = {
  id: 'proposal',
  sessionId: 'source',
  kind: 'agent_handoff',
  state: 'pending',
  agentName: 'Tester',
  spaceId: child.id,
  prompt: 'Review cart',
  createdAt: '',
}
const accepted: Proposal = { ...proposal, state: 'accepted', targetSessionId: 'target' }
const tree = useFolders()
const source = { session, canSummarize: true, turns: [], requestSummary: vi.fn(async () => true) }
function dialog(row?: Proposal) {
  return mount(HandoffDialog, {
    props: { ...source, proposal: row, folder: tree.folders.value[0]!, current: child },
    global,
  })
}

beforeAll(() => loadAppMessages())
beforeEach(async () => {
  await router.push('/solo/source')
  resetFolders()
  discardDrafts()
  tree.save(structuredClone(folder))
  vi.spyOn(api, 'listFolders').mockResolvedValue({ folders: [structuredClone(folder)] })
  vi.spyOn(api, 'listSoloSessions').mockResolvedValue({ sessions: [session], maxSandboxes: 4, usedSandboxes: 1 })
  vi.spyOn(api, 'listAgents').mockResolvedValue([
    { name: 'Owner' },
    { name: 'Tester', capabilities: { tools: ['read_artifact'] } },
  ] as never)
  vi.spyOn(api, 'listProjects').mockResolvedValue(['api', 'web', 'docs'].map((id) => ({ id, name: id })) as never)
  vi.spyOn(api, 'listModelConfigurations').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listModelConnections').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listCredentials').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'createSoloSession').mockRejectedValue(new Error('unexpected create'))
  vi.spyOn(api, 'sendSoloTurn').mockRejectedValue(new Error('unexpected send'))
  vi.spyOn(api, 'proposeHandoff').mockResolvedValue(proposal)
  vi.spyOn(api, 'confirmProposal').mockResolvedValue(accepted)
})
afterEach(() => {
  vi.restoreAllMocks()
  source.requestSummary.mockClear()
})

describe('child workspaces', () => {
  it('inherits parent repositories, supports overrides and retries only failed checkouts', async () => {
    const create = vi.spyOn(api, 'createSpace').mockResolvedValue(partial)
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue({ ...partial, ready: true, repos: child.repos })
    tree.manager.value = { kind: 'child', folderId: 'f', spaceId: 'child' }
    const w = mount(FolderManager, { global })
    await flushPromises()
    await w.get('[data-testid="workspace-name"]').setValue('Fix')
    const checkboxes = w.findAll<HTMLInputElement>('input[type=checkbox]')
    expect(checkboxes.map((row) => row.element.checked)).toEqual([true, true, false])
    await checkboxes[2]!.setValue(true)
    await checkboxes[2]!.setValue(false)
    expect(w.get('[data-testid="workspace-create"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="workspace-branch"]').setValue('fix')
    const inputs = w.findAll('input:not([type=checkbox]):not([data-testid])')
    await inputs[0]!.setValue('stable')
    await inputs[3]!.setValue('cart')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith('f', {
      parentId: 'child',
      name: 'Fix',
      branch: 'fix',
      requestId: expect.any(String),
      repos: [
        { projectId: 'api', baseRef: 'stable' },
        { projectId: 'web', branch: 'cart' },
      ],
    })
    const panel = w.get('[data-testid="space-retry"]')
    expect(panel.text()).toContain(t('branchConflict'))
    expect(panel.findAll('input')).toHaveLength(2)
    await panel.findAll('input')[1]!.setValue('fix-web')
    await panel.get('button').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(partial, [{ projectId: 'web', branch: 'fix-web', baseRef: '' }])
    expect(w.find('[data-testid="space-retry"]').exists()).toBe(false)
    expect(api.createSoloSession).not.toHaveBeenCalled()
    expect(w.findAllComponents(RepoReview)).toHaveLength(2)
    w.unmount()
  })
  it('submits an explicit empty base after the user removes an ambiguous ref', async () => {
    const space = structuredClone(partial)
    const failed = space.repos[1]!
    failed.baseRef = 'main'
    failed.error = 'ambiguousBase'
    tree.save(space)
    tree.manager.value = { kind: 'inspect', folderId: folder.id, spaceId: space.id }
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue({ ...space, ready: true, repos: child.repos })
    const w = mount(FolderManager, { global })
    await flushPromises()
    const panel = w.get('[data-testid="space-retry"]')
    expect(panel.text()).toContain(t('ambiguousBase'))
    const base = panel.get<HTMLInputElement>('input')
    expect(base.element.value).toBe('main')
    await base.setValue('')
    await panel.get('button').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(space, [{ projectId: 'web', baseRef: '', branch: 'cart' }])
    w.unmount()
  })

  it('lists both default checkouts without offering an unsupported review or merge', async () => {
    tree.manager.value = { kind: 'inspect', folderId: folder.id, spaceId: root.id }
    const w = mount(FolderManager, { global })
    await flushPromises()
    expect(w.findAllComponents(RepoReview)).toHaveLength(2)
    for (const repo of root.repos) expect(w.text()).toContain(repo.name)
    expect(w.find('select').exists()).toBe(false)
    for (const key of ['reviewNeeded', 'review', 'noTarget']) expect(w.text()).not.toContain(t(key))
    w.unmount()
  })

  it('binds merge confirmation to a clean, complete per-repository review', async () => {
    const review: MergeReview = {
      projectId: 'api',
      targetId: 'root',
      branch: 'cart',
      targetBranch: 'main',
      dirty: false,
      targetDirty: false,
      headSha: 'a1',
      targetSha: 'b2',
      diff: '+ok',
      truncated: false,
    }
    vi.spyOn(api, 'reviewSpace')
      .mockResolvedValueOnce({ ...review, dirty: true })
      .mockResolvedValue(review)
    const merge = vi.spyOn(api, 'mergeSpace').mockResolvedValue({ merged: false, conflict: true, sha: '' })
    const w = mount(RepoReview, {
      global,
      props: { folder, space: child, repo: { ...child.repos[0]!, skippedChanges: true, skippedFiles: ['local.txt'] } },
    })
    expect(w.text()).toContain('local.txt')
    await w.get('button').trigger('click')
    await flushPromises()
    expect(w.text()).toContain(t('mergeBlocked'))
    expect(w.findAll('button')).toHaveLength(1)
    await w.get('button').trigger('click')
    await flushPromises()
    expect(w.get('pre').text()).toBe('+ok')
    expect(merge).not.toHaveBeenCalled()
    await w.findAll('button')[1]!.trigger('click')
    await flushPromises()
    expect(merge).toHaveBeenCalledWith(child, review)
    expect(w.get('[role=alert]').text()).toBe(t('conflict'))
    expect(w.find('pre').exists()).toBe(false)
    w.unmount()
  })
})

describe('handoff confirmation', () => {
  it.each(['child', 'root'])('uses an existing location %s and prepares an editable draft only', async (spaceId) => {
    const w = dialog()
    await flushPromises()
    const notes = w.get<HTMLTextAreaElement>('#handoff-notes')
    expect(notes.element.value).toBe('')
    expect(w.text()).toContain('read_artifact')
    await w.get('[data-testid="handoff-target"]').setValue(spaceId)
    await notes.setValue('Review cart')
    await w.get('[data-testid="handoff-confirm"]').trigger('click')
    await flushPromises()
    expect(api.proposeHandoff).toHaveBeenCalledWith(
      'source',
      expect.objectContaining({ requestId: expect.any(String), spaceId, prompt: 'Review cart', agentName: 'Tester' }),
    )
    expect(api.confirmProposal).toHaveBeenCalledWith(proposal, { agentName: 'Tester', spaceId, prompt: 'Review cart' })
    expect(api.sendSoloTurn).not.toHaveBeenCalled()
    expect(source.requestSummary).not.toHaveBeenCalled()
    expect(router.currentRoute.value.path).toBe('/solo/target')
    expect(drafts.get('target')).toEqual({ text: 'Review cart', tokens: [], images: [], picks: [] })
    w.unmount()
  })
  it('keeps prepared files and resumes an interrupted composite confirmation', async () => {
    const row = {
      ...proposal,
      spaceId: undefined,
      workspace: { parentId: 'child', name: 'Fix', branch: 'cart' },
      fromAgent: true,
    }
    const pending = { ...row, spaceId: partial.id, claimed: true }
    vi.mocked(api.listFolders).mockResolvedValue({ folders: [{ ...folder, spaces: [root, child, partial] }] })
    vi.mocked(api.confirmProposal).mockResolvedValueOnce(pending)
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue({ ...partial, ready: true, repos: child.repos })
    const w = dialog(row)
    await flushPromises()
    const submit = w.get('[data-testid="handoff-confirm"]')
    await submit.trigger('click')
    await flushPromises()
    await w.setProps({ folder: tree.folders.value[0] })
    expect(w.find('[data-testid="space-retry"]').exists()).toBe(true)
    expect(drafts.size).toBe(0)
    expect(submit.attributes('disabled')).toBeDefined()
    await w.get('[data-testid="space-retry"] button').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledTimes(1)
    await submit.trigger('click')
    await flushPromises()
    expect(api.confirmProposal).toHaveBeenLastCalledWith(pending, {})
    expect(api.proposeHandoff).not.toHaveBeenCalled()
    expect(drafts.get('target')?.text).toBe('Review cart')
    expect(api.sendSoloTurn).not.toHaveBeenCalled()
    w.unmount()
  })
  it('does not act on a dismissed MCP proposal, and sends no data on expiry', async () => {
    vi.mocked(api.confirmProposal).mockResolvedValue({ ...proposal, state: 'expired' })
    const w = dialog({ ...proposal, fromAgent: true })
    await flushPromises()
    await w.get('[data-testid="handoff-confirm"]').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toBe(t('inactiveProposal'))
    expect(api.proposeHandoff).not.toHaveBeenCalled()
    expect(api.sendSoloTurn).not.toHaveBeenCalled()
    expect(drafts.size).toBe(0)
    w.unmount()
  })
  it('combines linked tool requests into one review, and cancellation has no side effects', async () => {
    const ws: Proposal = { ...proposal, kind: 'workspace_create', id: 'ws', agentName: undefined }
    const combined = { ...proposal, workspaceProposalId: 'ws' }
    vi.spyOn(api, 'listProposals').mockResolvedValueOnce([ws, combined]).mockResolvedValue([])
    vi.spyOn(api, 'cancelProposal').mockResolvedValue()
    const w = mount(ConversationActions, { global, props: source })
    await flushPromises()
    expect(w.get('[data-testid="proposal-review"]').text()).toContain('1')
    await w.get('[data-testid="conversation-options-trigger"]').trigger('click')
    await flushPromises()
    await w
      .findAll('button')
      .find((row) => row.text().includes(t('reject')))!
      .trigger('click')
    await flushPromises()
    expect(api.cancelProposal).toHaveBeenCalledWith(combined)
    expect(api.confirmProposal).not.toHaveBeenCalled()
    expect(api.sendSoloTurn).not.toHaveBeenCalled()
    w.unmount()
  })
})
