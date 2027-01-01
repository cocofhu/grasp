// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en.json'
import ProjectServices from './ProjectServices.vue'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/plugins/api/transport/httpCore', () => ({ req: request }))
vi.mock('@plugins/projects/web/contracts/useProjects', () => ({
  useProjects: () => ({
    projects: { value: [{ id: 'project', spaces: [{
      ready: true, id: 'work', name: 'Main', repos: [{ ready: true, repositoryId: 'repo', name: 'App' }],
    }] }] },
  }),
}))

const active = {
  id: 'service', spaceId: 'work', repositoryId: 'repo', name: 'Dev', shared: true, command: '', directory: '.',
  port: 3000, healthPath: '', revision: 5, runId: 'new', runVersion: 5,
}
const status = {
  service: active, available: true, running: true, ready: false, recentRuns: [{ runId: 'old', version: 4 }],
}

async function render(owner: boolean, removalSpaces?: string[]) {
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const page = mount(ProjectServices, {
    props: { projectId: 'project', owner, removalSpaces },
    global: {
      plugins: [i18n],
      stubs: {
        AppButton: { template: '<button><slot /></button>' },
        AppSkeleton: true,
      },
    },
  })
  await flushPromises()
  return page
}

afterEach(() => {
  request.mockReset()
  vi.useRealTimers()
})

describe('project service permissions', () => {
  it('only stops and removes services from the frozen workspace preview after explicit actions', async () => {
    const other = { ...active, id: 'other', name: 'Unrelated', spaceId: 'elsewhere' }
    const actions: string[] = []
    request.mockImplementation(async (_url, opts) => {
      if (!opts.body) return actions.includes('remove') ? [other] : [active, other]
      const { action, service } = JSON.parse(opts.body)
      expect(service).toEqual(active)
      actions.push(action)
      return { ...status, running: action === 'status' }
    })
    const page = await render(true, ['parent', 'work'])
    const click = async (name: string) => {
      await page.findAll('button').find(btn => btn.text() === name)!.trigger('click')
      await flushPromises()
    }
    try {
      expect(page.text()).not.toMatch(/Unrelated|Add service|Restart|Run log|Remove|Edit/)
      expect(actions).toEqual(['status'])
      await click('Stop')
      await click('Remove')
      await click('Cancel')
      expect(actions).toEqual(['status', 'stop'])
      expect(page.emitted('cleared')).toBeUndefined()
      await click('Remove')
      await click('Confirm removal')
      expect(actions).toEqual(['status', 'stop', 'remove'])
      expect(page.emitted('cleared')).toHaveLength(1)
    } finally {
      page.unmount()
    }
  })

  it('removes an offline definition without starting or stopping it and rejects a stale retry', async () => {
    request.mockResolvedValueOnce([active])
      .mockResolvedValueOnce({ service: active, running: false, available: false })
      .mockRejectedValueOnce({ status: 409 })
      .mockResolvedValueOnce([])
    const page = await render(true, ['work'])
    try {
      expect(page.text()).toContain('Sandbox offline')
      await page.findAll('button').find(btn => btn.text() === 'Remove')!.trigger('click')
      await page.findAll('button').find(btn => btn.text() === 'Confirm removal')!.trigger('click')
      await flushPromises()
      expect(JSON.parse(request.mock.calls[2]![1].body)).toMatchObject({ action: 'remove', service: active })
      expect(page.text()).not.toContain('Remove')
      expect(page.emitted('cleared')).toBeUndefined()
      await page.get('button[aria-label="Refresh"]').trigger('click')
      await flushPromises()
      expect(page.emitted('cleared')).toHaveLength(1)
    } finally {
      page.unmount()
    }
  })

  it('keeps removal blocked on a failed read and refreshes the list on request', async () => {
    request.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([])
    const page = await render(true, ['work'])
    try {
      expect(page.find('[role=alert]').exists()).toBe(true)
      expect(page.emitted('cleared')).toBeUndefined()
      await page.get('button[aria-label="Refresh"]').trigger('click')
      await flushPromises()
      expect(page.emitted('cleared')).toHaveLength(1)
    } finally {
      page.unmount()
    }
  })

  it('does not load the workspace cleanup controls for a shared project', async () => {
    const page = await render(false, ['work'])
    expect(request).not.toHaveBeenCalled()
    expect(page.find('button').exists()).toBe(false)
    page.unmount()
  })

  it('uses owner-only and basic defaults and records an explicit choice of sharing and mode reference', async () => {
    request.mockResolvedValue([])
    const page = await render(true)
    try {
      await page.findAll('button').find(button => button.text() === 'Add service')!.trigger('click')
      const share = page.get('[role="switch"]')
      expect(share.attributes('aria-checked')).toBe('false')
      const environment = page.findAll('select')[1]!
      expect(environment.element.value).toBe('')
      await environment.setValue('sandbox.env')
      expect(page.text()).toContain('NODE_ENV')
      await share.trigger('click')
      request.mockResolvedValueOnce(status)
      await page.get('form').trigger('submit')
      await flushPromises()
      const input = JSON.parse(request.mock.calls[1]![1].body)
      expect(input).toMatchObject({ action: 'save', service: { shared: true, environmentRef: 'sandbox.env' } })
    } finally {
      page.unmount()
    }
  })

  it('restricts controls and switches log runs with independent cursors, clearing output on unpublish', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    let published = true
    request.mockImplementation(async (_url, opts) => {
      if (!opts.body) return published ? [active] : []
      const input = JSON.parse(opts.body)
      if (input.action === 'status') return status
      return { ...status, log: input.logRunId + ' output', next: input.cursor + 10, gap: false }
    })
    const page = await render(false)
    try {
      expect(page.text()).not.toMatch(/Add service|Remove|Edit/)
      expect(page.text()).toContain('Running')
      expect(page.text()).toContain('Waiting for health check')
      expect(page.text()).toContain('Restart')
      await page.findAll('button').find(button => button.text() === 'Run log')!.trigger('click')
      await flushPromises()
      expect(page.get('pre').text()).toBe('new output')
      await page.get('select').setValue('old')
      await flushPromises()
      expect(page.get('pre').text()).toBe('old output')
      expect(JSON.parse(request.mock.calls.at(-1)![1].body)).toMatchObject({ cursor: 0, logRunId: 'old' })
      await page.findAll('button').find(button => button.text() === 'Read new output')!.trigger('click')
      await flushPromises()
      expect(JSON.parse(request.mock.calls.at(-1)![1].body)).toMatchObject({ cursor: 10, logRunId: 'old' })
      published = false
      await vi.advanceTimersByTimeAsync(5000)
      await flushPromises()
      expect(page.find('pre').exists()).toBe(false)
      expect(page.find('article').exists()).toBe(false)
    } finally {
      page.unmount()
    }
  })
})
