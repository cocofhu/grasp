import { expect, test } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { installWorkspaceApiDefaults } from './helpers/workspaceApiDefaults'

test('creates the first administrator, manages accounts and signs in again', async ({ page }) => {
  const owner = { username: 'owner', is_admin: true, disabled: false }
  const session = { ...owner, expires_at: '2099-01-01T00:00:00Z' }
  const accounts = [owner]
  let initialized = false
  let signedIn = false
  await installWorkspaceApiDefaults(page)
  await page.addInitScript(() => localStorage.setItem('grasp-locale', 'en'))
  await routeApi(page, '**/api/auth/me', async (route) => {
    if (!signedIn) await route.fulfill({ status: 401, json: { code: 'authentication_required', message: 'unauthorized' } })
    else await route.fulfill({ json: session })
  })
  await routeApi(page, '**/api/auth/setup', async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({ json: { required: !initialized } })
      return
    }
    expect(route.request().postDataJSON()).toMatchObject({
      username: 'owner', password: 'first-password', setup_code: 'test-installation-code',
    })
    initialized = true
    signedIn = true
    await route.fulfill({ status: 201, json: { ...session, redirect: '/settings/account' } })
  })
  await routeApi(page, '**/api/admin/accounts', async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({ json: accounts })
      return
    }
    const member = { username: 'member', is_admin: false, disabled: false }
    expect(route.request().postDataJSON()).toMatchObject({ username: member.username, is_admin: false })
    accounts.push(member)
    await route.fulfill({ status: 201, json: member })
  })
  await routeApi(page, '**/api/admin/accounts/member', async (route) => {
    expect(route.request().postDataJSON()).toEqual({ disabled: true })
    accounts[1]!.disabled = true
    await route.fulfill({ json: accounts[1] })
  })
  await routeApi(page, '**/api/auth/password', async (route) => {
    expect(route.request().postDataJSON()).toEqual({ current_password: 'first-password', new_password: 'next-password' })
    signedIn = false
    await route.fulfill({ status: 204 })
  })

  await page.goto('/account.html')
  await page.getByLabel('Installation code').fill('test-installation-code')
  await page.locator('#username').fill('owner')
  await page.locator('#password').fill('first-password')
  await page.getByRole('button', { name: 'Create administrator' }).click()

  const settings = page.getByTestId('account-settings')
  await expect(settings).toBeVisible()
  await settings.getByLabel('Username').fill('member')
  await settings.getByLabel('Password', { exact: true }).fill('member-password')
  await settings.getByRole('button', { name: 'Create account' }).click()
  const memberRow = settings.getByRole('listitem').filter({ hasText: /^member/ })
  await memberRow.getByRole('button', { name: 'Disable', exact: true }).click()
  await expect(memberRow.getByRole('button', { name: 'Enable', exact: true })).toBeVisible()

  await settings.getByLabel('Current password').fill('first-password')
  await settings.getByLabel('New password').fill('next-password')
  await settings.getByRole('button', { name: 'Change password' }).click()
  await expect(page).toHaveURL(/\/login$/)
  await expect(page.locator('#password')).toHaveAttribute('autocomplete', 'current-password')
})
