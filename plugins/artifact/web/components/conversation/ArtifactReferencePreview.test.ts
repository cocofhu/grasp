// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it } from 'vitest'
import { ReferenceChipHost } from '@plugins/conversation/web/contracts/artifact-host'
import { withoutReference } from '@/test/plugins'

it.skipIf(withoutReference)('closes an out-of-text preview when its artifact or pinned version changes', async () => {
  const reference = (target: string, anchor: string) => ({
    id: 'ref-1', kind: 'artifact' as const, title: 'design.png', target, anchor,
  })
  const w = mount(ReferenceChipHost, {
    props: { reference: reference('image', '3'), link: true },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: {} })],
      stubs: { AppModal: true },
    },
  })
  const open = () => w.get('a').trigger('click')
  const hasDialog = () => w.find('app-modal-stub').exists()
  await open()
  expect(hasDialog()).toBe(true)
  await w.setProps({ reference: reference('image', '3') })
  expect(hasDialog()).toBe(true)
  await w.setProps({ reference: reference('image', '4') })
  expect(hasDialog()).toBe(false)
  await open()
  expect(hasDialog()).toBe(true)
  await w.setProps({ reference: reference('other', '4') })
  expect(hasDialog()).toBe(false)
  w.unmount()
})
