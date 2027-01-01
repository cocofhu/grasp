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

async function render(owner: boolean) {
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const page = mount(ProjectServices, {
    props: { projectId: 'project', owner },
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
