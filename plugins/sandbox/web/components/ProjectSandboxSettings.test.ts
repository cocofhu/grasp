// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/en/common.json'
import en from '../../locales/en.json'
import ProjectSandboxSettings from './ProjectSandboxSettings.vue'

const api = vi.hoisted(() => ({ listSandboxes: vi.fn(), setSandboxKeepAlive: vi.fn() }))
const updateSandbox = vi.hoisted(() => vi.fn())
vi.mock('../contracts/client', () => ({ api }))
vi.mock('@plugins/conversation/web/contracts/useConversations', () => ({
  useConversations: () => ({ updateSandbox }),
}))

const sandbox = { id: 7, projectId: 'shop', recoveryKind: 'snapshot', status: 'stopped', keepAlive: false }
const control = '[role="switch"]'

function pendingSave() {
  let resolve!: (value: typeof sandbox) => void
  const promise = new Promise<typeof sandbox>(done => { resolve = done })
  api.setSandboxKeepAlive.mockReturnValueOnce(promise)
  return resolve
}

async function render() {
  const page = mount(ProjectSandboxSettings, {
    props: { projectId: 'shop' },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, ...en } } })],
      stubs: { Icon: true },
    },
  })
  await flushPromises()
  return page
}

afterEach(() => vi.resetAllMocks())

describe('project sandbox settings', () => {
  it('updates only the selected project, even with the sandbox stopped and all chats closed', async () => {
    api.listSandboxes.mockResolvedValue([{ ...sandbox, id: 2, projectId: 'other', keepAlive: true }, sandbox])
    const resolve = pendingSave()
    const page = await render()
    const toggle = page.get(control)
    expect(toggle.attributes('aria-checked')).toBe('false')
    await toggle.trigger('click')
    expect(toggle.attributes('disabled')).toBeDefined()
    expect(api.setSandboxKeepAlive).toHaveBeenCalledWith(7, true)
    expect(updateSandbox).not.toHaveBeenCalled()
    const saved = { ...sandbox, keepAlive: true }
    resolve(saved)
    await flushPromises()
    expect(toggle.attributes('aria-checked')).toBe('true')
    expect(updateSandbox).toHaveBeenCalledWith(saved)
    api.setSandboxKeepAlive.mockResolvedValueOnce(sandbox)
    await toggle.trigger('click')
    await flushPromises()
    expect(api.setSandboxKeepAlive).toHaveBeenLastCalledWith(7, false)
    expect(toggle.attributes('aria-checked')).toBe('false')
    page.unmount()
  })

  it.each([
    { projectId: 'other' }, { cleanupPending: true }, { status: 'deleting' },
    { recoveryKind: 'files' }, { recoveryKind: undefined }, { id: 0 },
  ])('hides the switch for an inapplicable sandbox %o', async patch => {
    api.listSandboxes.mockResolvedValue([{ ...sandbox, ...patch }])
    const page = await render()
    expect(page.find(control).exists()).toBe(false)
    expect(page.find('[role="alert"]').exists()).toBe(false)
    page.unmount()
  })

  it('reloads the saved state after a failed request and rejects a mismatched response', async () => {
    api.listSandboxes.mockRejectedValueOnce(new Error()).mockResolvedValue([{ ...sandbox, status: 'running' }])
    api.setSandboxKeepAlive.mockRejectedValueOnce(new Error()).mockResolvedValueOnce({ ...sandbox, projectId: 'other' })
    const page = await render()
    for (let i = 0; i < 2; i++) {
      expect(page.get('[role="alert"]').text()).toContain('Could not confirm')
      await page.get('button').trigger('click')
      await flushPromises()
      expect(page.get(control).attributes('aria-checked')).toBe('false')
      await page.get(control).trigger('click')
      await flushPromises()
    }
    expect(page.get('[role="alert"]').text()).toContain('Could not confirm')
    expect(updateSandbox).not.toHaveBeenCalled()
    page.unmount()
  })

  it('ignores a save response after leaving the project', async () => {
    api.listSandboxes.mockResolvedValue([sandbox])
    const resolve = pendingSave()
    const page = await render()
    await page.get(control).trigger('click')
    page.unmount()
    expect(api.listSandboxes.mock.calls[0]![0].aborted).toBe(true)
    resolve({ ...sandbox, keepAlive: true })
    await flushPromises()
    expect(updateSandbox).not.toHaveBeenCalled()
  })
})
