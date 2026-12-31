// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, expect, it, vi } from 'vitest'
import Diagram from './Diagram.vue'
import messages from '../locales/en.json'

const hooks = vi.hoisted(() => ({
  changed: () => {}, dispose: vi.fn(), save: vi.fn(), load: vi.fn(async () => ({})),
}))
vi.mock('./Canvas', () => ({
  mountCanvas(_: unknown, __: unknown, ___: unknown, ____: unknown, changed: () => void) {
    hooks.changed = changed
    return { snapshot: () => '{"type":"excalidraw","elements":[]}', dispose: hooks.dispose }
  },
}))
vi.mock('./scene', () => ({ limit: 1000, loadScene: hooks.load }))
vi.mock('@/plugins/api/transport/httpCore', () => ({ req: hooks.save }))

function version(revision: number) {
  return { file: { name: 'x.excalidraw', artifactId: 'a', revision }, source: '/v/' + revision }
}
function editor() {
  return mount(Diagram, {
    props: { ...version(1), sessionId: 's', readOnly: false, active: true },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: messages } })],
      stubs: { AppButton: { template: '<button><slot /></button>' } },
    },
  })
}
afterEach(() => {
  vi.clearAllMocks()
  vi.restoreAllMocks()
})

it('does not discard an open draft when another writer advances the live head', async () => {
  const wrapper = editor()
  await flushPromises()
  hooks.changed()
  await wrapper.setProps(version(2))
  expect(wrapper.get('[role=alert]').text()).toContain('newer version')
  expect(hooks.load).toHaveBeenCalledTimes(1)
  expect(hooks.dispose).not.toHaveBeenCalled()
  expect(wrapper.find('[data-testid=diagram-save]').exists()).toBe(false)
  wrapper.unmount()
  expect(hooks.dispose).toHaveBeenCalledOnce()
})

it('keeps edits made during an in-flight save and advances the next editing base once', async () => {
  const wrapper = editor()
  await flushPromises()
  let finish!: () => void
  hooks.save.mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve({ artifact_id: 'a', revision: 2 })
  }))
  hooks.changed()
  await flushPromises()
  await wrapper.get('[data-testid=diagram-save]').trigger('click')
  await wrapper.setProps(version(2))
  hooks.changed()
  finish()
  await flushPromises()
  expect(wrapper.get('[role=status]').text()).toContain('v2 · Unsaved changes')
  expect(hooks.dispose).not.toHaveBeenCalled()
  hooks.save.mockRejectedValueOnce({ status: 409 })
  await wrapper.get('[data-testid=diagram-save]').trigger('click')
  await flushPromises()
  expect(JSON.parse(hooks.save.mock.calls[1]![1].body).base_revision).toBe(2)
  expect(wrapper.get('[role=alert]').text()).toContain('newer version')
  wrapper.unmount()
})

it.each([false, true])('retains the draft while waiting for a fresh head after a 409 (edited again: %s)', async editedAgain => {
  const wrapper = editor()
  await flushPromises()
  hooks.changed()
  hooks.save.mockRejectedValueOnce({ status: 409 })
  await flushPromises()
  await wrapper.get('[data-testid=diagram-save]').trigger('click')
  await flushPromises()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  await wrapper.findAll('button').find(button => button.text() === 'Reload latest')!.trigger('click')
  expect(wrapper.emitted('saved')).toHaveLength(1)
  expect(wrapper.text()).toContain('Download draft')
  expect(wrapper.text()).toContain('Unsaved changes')
  if (editedAgain) hooks.changed()
  await wrapper.setProps(version(2))
  await flushPromises()
  expect(hooks.load).toHaveBeenCalledTimes(editedAgain ? 1 : 2)
  expect(wrapper.get('[role=status]').text()).toContain(editedAgain ? 'v1 · Unsaved changes' : 'v2 · Saved')
  wrapper.unmount()
})
