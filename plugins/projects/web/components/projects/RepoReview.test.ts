// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { api } from '@plugins/projects/web/contracts/client'
import type { Project, MergeReview, Space, SpaceRepo } from '../../api/projectsClient'
import { vHoverInk } from '@/plugins/api/shared/hoverInkDirective'
import { i18n } from '@/plugins/api/shared/i18n'
import { loadAppMessages } from '@/test/appMessages'
import RepoReview from './RepoReview.vue'

const t = (key: string) => i18n.global.t('projects.' + key)
const repo: SpaceRepo = {
  name: 'Checkout',
  repositoryId: 'web',
  repoDirName: 'web',
  branch: 'cart',
  ready: true,
  skippedChanges: true,
  skippedFiles: ['local.txt'],
}
const child: Space = { id: 'work', projectId: 'shop', name: 'Cart', kind:'default',taskId:'work',revision:1, ready: true, repos: [repo] }
const root: Space = { ...child, id: 'root', taskId:'root', repos: [{ ...repo, branch: 'main' }] }
const sibling: Space = { ...child, id: 'other', name: 'Tests', repos: [{ ...repo, branch: 'qa' }] }
const project: Project = { revision: 1, id: 'shop', name: 'Shop', defaultSpaceId: 'root', spaces: [sibling, child, root] }
const pair = { repositoryId: 'web', targetId: 'root' }
const review: MergeReview = {
  ...pair,
  branch: 'cart',
  targetBranch: 'main',
  headSha: '1234567890',
  targetSha: 'abcdef1234',
  diff: '+new',
  truncated: false,
  mergeable: true,
  conflict: false,
  dirty: false,
  targetDirty: false,
}
const summary = { ...review, summaryOnly: true, diff: '' }
const status = '[data-testid="merge-status"]'
const inspect = '[data-testid="merge-review"]'
const confirm = '[data-testid="merge-confirm"]'
const refresh = '[data-testid="merge-refresh"]'
function panel(spaces = project.spaces) {
  return mount(RepoReview, {
    props: { project: { ...project, spaces }, space: child, repo },
    global: { plugins: [i18n], directives: { 'hover-ink': vHoverInk } },
  })
}

beforeAll(() => loadAppMessages())
afterEach(() => vi.restoreAllMocks())

describe('repository merge review', () => {
  it('checks the parent on inspect and only confirms a newly opened, complete diff', async () => {
    const full = { ...review, headSha: '2345678901' }
    const check = vi.spyOn(api, 'reviewSpace').mockResolvedValueOnce(summary).mockResolvedValue(full)
    const merge = vi.spyOn(api, 'mergeSpace').mockResolvedValue({ merged: true, conflict: false, sha: full.headSha })
    const w = panel()
    expect(w.text()).toContain('local.txt')
    expect(w.get(status).text()).toBe(t('mergeChecking'))
    await flushPromises()
    expect(check).toHaveBeenCalledWith(child, { ...pair, summaryOnly: true })
    expect(w.get(status).text()).toBe(t('mergeReady'))
    expect(w.find('pre').exists()).toBe(false)
    expect(w.find(confirm).exists()).toBe(false)
    await w.get(inspect).trigger('click')
    await flushPromises()
    expect(check).toHaveBeenLastCalledWith(child, pair)
    expect(w.get('pre').text()).toBe('+new')
    expect(w.text()).toContain('23456789')
    expect(w.get(inspect).attributes('aria-expanded')).toBe('true')
    expect(merge).not.toHaveBeenCalled()
    await w.get(inspect).trigger('click')
    expect(w.find(confirm).exists()).toBe(false)
    await w.get(inspect).trigger('click')
    await flushPromises()
    await w.get(confirm).trigger('click')
    await flushPromises()
    expect(merge).toHaveBeenCalledTimes(1)
    expect(merge).toHaveBeenCalledWith(child, full)
    expect(w.get(status).text()).toBe(t('mergeDone'))
    expect(w.find('pre').exists()).toBe(false)
    expect(w.find(confirm).exists()).toBe(false)
    w.unmount()
  })

  it.each([
    [{ dirty: true }, 'mergeDirty'],
    [{ targetDirty: true }, 'mergeDirty'],
    [{ conflict: true }, 'mergeConflict'],
    [{ truncated: true }, 'mergePartial'],
    [{ targetSparse: true }, 'mergeSparse'],
    [{ pathBlocked: true, mergeable: false }, 'mergePathBlocked'],
    [{ mergeable: false }, 'unchanged'],
    [{ targetSha: review.headSha }, 'unchanged'],
  ] as const)('allows reading a blocked diff without enabling merge for %j', async (flags, key) => {
    vi.spyOn(api, 'reviewSpace').mockResolvedValue({ ...review, ...flags })
    const w = panel()
    await flushPromises()
    expect(w.get(status).text()).toBe(t(key))
    await w.get(inspect).trigger('click')
    await flushPromises()
    expect(w.get('pre').text()).toBe('+new')
    expect(w.find(confirm).exists()).toBe(false)
    if (key === 'mergeSparse') expect(w.text()).toContain(t('mergeSparseHelp'))
    if (key === 'mergePathBlocked') expect(w.text()).toContain(t('mergePathHelp'))
    if (key === 'mergeDirty') expect(w.text()).toContain(t('mergeBlocked'))
    if (key === 'mergePartial') expect(w.text()).toContain(t('truncated'))
    w.unmount()
  })

  it('discards a late diff after a target switch and resets the selection if that target disappears', async () => {
    let finish!: (r: MergeReview) => void
    const slow = new Promise<MergeReview>((resolve) => (finish = resolve))
    const other = { ...summary, targetId: sibling.id, targetBranch: 'qa', conflict: true, mergeable: false }
    const check = vi.spyOn(api, 'reviewSpace')
      .mockResolvedValueOnce(summary)
      .mockReturnValueOnce(slow)
      .mockResolvedValueOnce(other)
      .mockResolvedValue(summary)
    const w = panel()
    await flushPromises()
    await w.get(inspect).trigger('click')
    await w.get('select').setValue(sibling.id)
    await flushPromises()
    expect(check).toHaveBeenLastCalledWith(child, { ...pair, targetId: sibling.id, summaryOnly: true })
    finish(review)
    await flushPromises()
    expect(w.get(status).text()).toBe(t('mergeConflict'))
    expect(w.find('pre').exists()).toBe(false)
    expect(w.find(confirm).exists()).toBe(false)
    await w.setProps({ project: { ...project, spaces: [child, root] } })
    await flushPromises()
    expect(check).toHaveBeenLastCalledWith(child, { ...pair, summaryOnly: true })
    expect(w.get(status).text()).toBe(t('mergeReady'))
    w.unmount()
  })

  it('invalidates the reviewed diff after a refresh, failed request or stale merge', async () => {
    const check = vi.spyOn(api, 'reviewSpace').mockResolvedValue(review)
    const merge = vi.spyOn(api, 'mergeSpace').mockRejectedValueOnce(new Error('changed')).mockResolvedValue({
      merged: false, conflict: true, sha: '',
    })
    const w = panel()
    await flushPromises()
    await w.get(inspect).trigger('click')
    await flushPromises()
    expect(w.find(confirm).exists()).toBe(true)
    check.mockRejectedValueOnce(new Error('offline'))
    await w.get(refresh).trigger('click')
    await flushPromises()
    expect(w.get(status).text()).toBe(t('mergeFailed'))
    expect(w.get('[role=alert]').text()).toBe('offline')
    expect(w.find(confirm).exists()).toBe(false)
    for (const message of ['changed', t('conflict')]) {
      await w.get(refresh).trigger('click')
      await flushPromises()
      expect(w.find(confirm).exists()).toBe(false)
      await w.get(inspect).trigger('click')
      await flushPromises()
      await w.get(confirm).trigger('click')
      await flushPromises()
      expect(w.get('[role=alert]').text()).toBe(message)
      expect(w.find('pre').exists()).toBe(false)
      expect(w.find(confirm).exists()).toBe(false)
    }
    expect(merge).toHaveBeenCalledTimes(2)
    expect(w.get(status).text()).toBe(t('mergeConflict'))
    w.unmount()
  })

  it('ignores unrelated project refreshes and refuses a response for another repository', async () => {
    const check = vi.spyOn(api, 'reviewSpace').mockResolvedValueOnce(summary).mockResolvedValue({
      ...review, repositoryId: 'mobile',
    })
    const w = panel()
    await flushPromises()
    await w.setProps({ project: structuredClone(project) })
    await flushPromises()
    expect(check).toHaveBeenCalledTimes(1)
    await w.get(inspect).trigger('click')
    await flushPromises()
    expect(w.get(status).text()).toBe(t('mergeFailed'))
    expect(w.find(confirm).exists()).toBe(false)
    w.unmount()
  })

  it('skips unavailable, removed and missing target checkouts', async () => {
    const check = vi.spyOn(api, 'reviewSpace').mockResolvedValue(summary)
    const w = panel([
      child,
      { ...root, repos: [{ ...repo, ready: false }] },
      { ...sibling, id: 'removed', removalPending: true },
      { ...sibling, id: 'empty', repos: [] },
    ])
    await flushPromises()
    expect(w.text()).toContain(t('noTarget'))
    expect(w.find('select').exists()).toBe(false)
    await w.setProps({ project, repo: { ...repo, ready: false } })
    await flushPromises()
    expect(check).not.toHaveBeenCalled()
    w.unmount()
  })
})
