// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { i18n } from '@/plugins/api/shared/i18n'
import { expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import WorkspaceChangesEntry from './WorkspaceChangesEntry.vue'

vi.mock('./workspaceChangesClient', () => ({
  workspaceChangesClient: { list: () => new Promise(() => {}) },
}))

it.each(['en', 'zh-CN'] as const)('translates the loading state in %s before the first summary arrives', async (locale) => {
  await loadAppMessages(locale)
  const wrapper = mount(WorkspaceChangesEntry, {
    props: { target: { kind: 'conversation', id: 's1' } },
    global: { plugins: [i18n], stubs: { Icon: true, Teleport: true, WorkspaceChangesDialog: true } },
  })
  try {
    const button = wrapper.get('button')
    vi.spyOn(button.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(50, 30, 40, 20))
    await button.trigger('click')
    expect(wrapper.get('[role=status]').text()).toBe(i18n.global.t('common.loading.inProgress'))
  } finally {
    wrapper.unmount()
  }
})
