// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { i18n } from '@/plugins/api/shared/i18n'
import enErrors from 'virtual:grasp/error-messages/en'
import { loadAppMessages } from '@/test/appMessages'
import AccountSettingsView from './AccountSettingsView.vue'

afterEach(() => {
  vi.unstubAllGlobals()
  useAuth().clearUser()
  i18n.global.locale.value = 'zh-CN'
})

it('shows the catalog message when the current password is incorrect', async () => {
  const message = 'current password is incorrect'
  const fetch = vi.fn(async () => Response.json({ code: 'current_password_incorrect', message }, { status: 400 }))
  vi.stubGlobal('fetch', fetch)
  useAuth().setUser({ username: 'member', expiresAt: '2099-01-01T00:00:00Z' })
  await loadAppMessages('en')
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: AccountSettingsView }] })
  await router.push('/')
  const wrapper = mount(AccountSettingsView, { global: { plugins: [i18n, router] } })

  await wrapper.get('input[autocomplete="current-password"]').setValue('incorrect password')
  await wrapper.get('input[autocomplete="new-password"]').setValue('fixture replacement password')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(fetch).toHaveBeenCalledWith('/api/auth/password', expect.objectContaining({ method: 'PUT' }))
  expect(wrapper.get('[role="alert"]').text()).toBe(enErrors.errors.current_password_incorrect)
  wrapper.unmount()
})
