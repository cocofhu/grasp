// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import type { Artifact } from '@/plugins/api/shared/types'
import ArtifactList from './ArtifactList.vue'
import { withoutReference } from '@/test/plugins'

const packSessionArtifacts = vi.fn()
const downloadZip = vi.fn()
const toastError = vi.fn()

vi.mock('../../lib/api/api', () => ({
  api: {
    packSessionArtifacts: (...args: unknown[]) => packSessionArtifacts(...args),
  },
}))

vi.mock('@/plugins/api/shared/downloadZip', () => ({
  downloadZip: (...args: unknown[]) => downloadZip(...args),
}))

vi.mock('@/plugins/api/composables/useToast', () => ({
  useToast: () => ({ success: vi.fn(), error: toastError }),
}))

function artifact(name: string, id = name, sessionId = 'session-1'): Artifact {
  return {
    id,
    name,
    kind: 'json',
    sessionId,
    sizeBytes: 10,
    createdAt: '2026-07-18T00:00:00Z',
  }
}

function dragStart(el: Element) {
  const store = new Map<string, string>()
  const dataTransfer = { effectAllowed: 'all', setData: (k: string, v: string) => void store.set(k, v), getData: (k: string) => store.get(k) ?? '', clearData: () => store.clear() }
  const event = new Event('dragstart', { bubbles: true })
  Object.defineProperty(event, 'dataTransfer', { value: dataTransfer })
  el.dispatchEvent(event)
  return JSON.parse(store.get('application/x-grasp-reference') || 'null')
}

function mountList(props: Partial<InstanceType<typeof ArtifactList>['$props']> = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(ArtifactList, {
    props: {
      artifacts: props.artifacts ?? [artifact('research.json'), artifact('plan.json', 'a2')],
      scope: props.scope ?? 'session',
      activeId: props.activeId ?? null,
      ...props,
    },
    global: { plugins: [i18n], stubs: { Icon: true } },
  })
}

describe('ArtifactList', () => {
  afterEach(() => {
    packSessionArtifacts.mockReset()
    downloadZip.mockReset()
    toastError.mockReset()
  })

  it('always renders exact filenames, including prototype property names', () => {
    const names = ['research.json', 'plan.json', 'constructor', 'toString', '__proto__']
    const wrapper = mountList({ artifacts: names.map((name, i) => artifact(name, String(i))) })
    expect(wrapper.findAll('.artifact-file-name').map(node => node.text())).toEqual(names)
    wrapper.unmount()
  })

  it('matches platform artifacts by original filename or session title', async () => {
    const requirement = artifact('clarified_requirement.json')
    const research = artifact('research.json', 'research')
    const wrapper = mountList({
      artifacts: [requirement, research],
      scope: 'platform',
      sessionSections: [
        { sessionId: 'session-1', sessionTitle: 'Session 1', items: [requirement, research] },
      ] as any,
    })
    const input = wrapper.get('input[type="search"]')
    const rowFor = (name: string) =>
      wrapper.get(`[title="${name}"]`).element.closest('button') as HTMLButtonElement
    await input.setValue('Session 1')
    expect(rowFor('research.json').style.display).not.toBe('none')
    await input.setValue('clarified_requirement')
    expect(rowFor('clarified_requirement.json').style.display).not.toBe('none')
    expect(rowFor('research.json').style.display).toBe('none')
    await input.setValue('research.json')
    expect(rowFor('research.json').style.display).not.toBe('none')
    expect(rowFor('clarified_requirement.json').style.display).toBe('none')
    wrapper.unmount()
  })

  it('filters artifacts locally by search', async () => {
    const wrapper = mountList()
    const input = wrapper.find('input[type="search"], input')
    if (input.exists()) {
      await input.setValue('plan')
      expect(wrapper.text()).toContain('plan.json')
      expect(wrapper.text()).not.toContain('research.json')
    }
    wrapper.unmount()
  })

  it('emits select when artifact clicked', async () => {
    const arts = [artifact('research.json')]
    const wrapper = mountList({ artifacts: arts })
    const row = wrapper.findAll('button').find((b) => b.text().includes('research.json'))
    expect(row).toBeTruthy()
    await row!.trigger('click')
    expect(wrapper.emitted('select')).toBeTruthy()
    expect((wrapper.emitted('select')![0][0] as Artifact).name).toBe('research.json')
    wrapper.unmount()
  })

  it('identifies the current file and keeps storage details out of the directory heading', async () => {
    const wrapper = mountList({ activeId: 'research.json' })
    const current = wrapper.get('[data-testid="artifact-list-row"][data-artifact-id="research.json"]')
    expect(current.attributes('aria-current')).toBe('true')
    expect(wrapper.get('[data-artifact-id="a2"]').attributes('aria-current')).toBeUndefined()
    expect(wrapper.find('.artifact-list-header > p').exists()).toBe(false)
    await wrapper.setProps({ headerSubtitle: '运行说明' })
    expect(wrapper.text()).toContain('运行说明')
    wrapper.unmount()
  })

  it('keeps server search controlled by the parent and exposes its accessible name', async () => {
    const wrapper = mountList({ scope: 'platform', serverSearch: true, search: 'research', groupTotal: 4, matchTotal: 1 })
    const input = wrapper.get('input[type="search"]')
    expect(input.attributes('aria-label')).toBe('搜索文件或会话…')
    await input.setValue('plan')
    expect(wrapper.emitted('update:search')).toEqual([['plan']])
    expect(wrapper.props('search')).toBe('research')
    wrapper.unmount()
  })

  it('shows empty text when no artifacts', () => {
    const wrapper = mountList({ artifacts: [] })
    expect(wrapper.text()).toMatch(/暂无|没有/)
    wrapper.unmount()
  })

  it('keeps user files named feedback in the list', async () => {
    const wrapper = mountList({
      artifacts: [
        artifact('research.json'),
        artifact('feedback_index.json', 'f0'),
        artifact('feedback.first.json', 'f1'),
        artifact('feedback.second.json', 'f2'),
      ],
    })
    expect(wrapper.find('[data-testid="artifact-feedback-group"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('research.json')
    expect(wrapper.text()).toContain('feedback_index.json')
    expect(wrapper.text()).toContain('feedback.first')
    expect(wrapper.text()).not.toContain('人工反馈台账')
    const rows = wrapper.findAll('[data-testid="artifact-list-row"]')
    expect(rows).toHaveLength(4)
    await rows[0].trigger('click')
    expect((wrapper.emitted('select')![0][0] as Artifact).name).toBe('research.json')
    wrapper.unmount()
  })

  it('scope=session has no pack button; scope=platform shows pack', () => {
    const arts = [artifact('research.json')]
    const session = mountList({ artifacts: arts, scope: 'session' })
    expect(session.find('[data-testid="artifact-session-pack"]').exists()).toBe(false)
    session.unmount()

    const platform = mountList({
      artifacts: arts,
      scope: 'platform',
      sessionSections: [{ sessionId: 'session-1', sessionTitle: 'Demo', items: arts }] as any,
    })
    const pack = platform.get('[data-testid="artifact-session-pack"]')
    expect(pack.text()).toContain('打包')
    expect(pack.attributes('aria-label')).toBe('打包')
    platform.unmount()
  })

  it('pack click does not change activeId or collapse, and downloads zip', async () => {
    const arts = [artifact('research.json')]
    packSessionArtifacts.mockResolvedValue({ blob: new Blob(['x']), filename: 'Demo-artifacts.zip' })
    const wrapper = mountList({
      artifacts: arts,
      scope: 'platform',
      activeId: 'research.json',
      sessionSections: [{ sessionId: 'session-1', sessionTitle: 'Demo', items: arts }] as any,
    })
    const fold = wrapper.get('.ui-fold')
    expect(fold.classes()).toContain('is-open')
    await wrapper.get('[data-testid="artifact-session-pack"]').trigger('click')
    expect(packSessionArtifacts).toHaveBeenCalledWith('session-1')
    expect(downloadZip).toHaveBeenCalled()
    expect(wrapper.emitted('select')).toBeFalsy()
    expect(wrapper.props('activeId')).toBe('research.json')
    expect(fold.classes()).toContain('is-open')
    wrapper.unmount()
  })

  it('empty session pack button is disabled; pack failure toasts without download', async () => {
    const other = artifact('plan.json', 'p2', 'session-2')
    const emptySec = { sessionId: 'session-empty', sessionTitle: 'Empty', items: [] as Artifact[] }
    const filled = { sessionId: 'session-2', sessionTitle: 'Filled', items: [other] }
    const wrapper = mountList({
      artifacts: [other],
      scope: 'platform',
      sessionSections: [emptySec, filled] as any,
    })
    const emptyPack = wrapper.findAll('[data-testid="artifact-session-pack"]').find(
      (b) => b.attributes('data-session-id') === 'session-empty',
    )!
    expect(emptyPack.attributes('disabled')).toBeDefined()

    packSessionArtifacts.mockRejectedValue(new Error('boom'))
    const filledPack = wrapper.findAll('[data-testid="artifact-session-pack"]').find(
      (b) => b.attributes('data-session-id') === 'session-2',
    )!
    await filledPack.trigger('click')
    await Promise.resolve()
    expect(toastError).toHaveBeenCalled()
    expect(downloadZip).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('pack remains available when session section is collapsed', async () => {
    const arts = [artifact('research.json')]
    packSessionArtifacts.mockResolvedValue({ blob: new Blob(['x']), filename: 'x.zip' })
    const wrapper = mountList({
      artifacts: arts,
      scope: 'platform',
      sessionSections: [{ sessionId: 'session-1', sessionTitle: 'Demo', items: arts }] as any,
    })
    const foldBtn = wrapper.findAll('button').find((b) => b.text().includes('Demo'))!
    await foldBtn.trigger('click')
    expect(wrapper.get('.ui-fold').classes()).not.toContain('is-open')
    await wrapper.get('[data-testid="artifact-session-pack"]').trigger('click')
    expect(packSessionArtifacts).toHaveBeenCalledWith('session-1')
    wrapper.unmount()
  })

  it.skipIf(withoutReference)('drags a row as a reference to its current revision', () => {
    const wrapper = mountList({ artifacts: [{ ...artifact('plan.json', 'a2'), revision: 4 }] })
    const row = wrapper.get('[data-testid="artifact-list-row"]')
    expect(row.attributes('draggable')).toBe('true')
    expect(dragStart(row.element)).toEqual({ kind: 'artifact', target: 'a2', title: 'plan.json', revision: 4 })
    wrapper.unmount()
  })
})
