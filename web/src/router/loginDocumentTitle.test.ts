// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import zhRoute from 'virtual:grasp/plugin-messages/zh-CN'
import enRoute from 'virtual:grasp/plugin-messages/en'
import zhShell from '@/locales/zh-CN/shell.json'
import enShell from '@/locales/en/shell.json'
import { createAppRouter } from './index'

describe('login page title', () => {
  it('keeps /login on route.login', () => {
    const login = createAppRouter(createMemoryHistory()).resolve('/login')
    expect(login.name).toBe('login')
    expect(login.meta).toMatchObject({ titleKey: 'route.login', public: true, bare: true })
  })

  it('zh-CN and en login titles compose to 登录/Login · Grasp', () => {
    expect(zhRoute.route.login).toBe('登录')
    expect(enRoute.route.login).toBe('Login')
    expect(zhShell.shell.appName).toBe('Grasp')
    expect(enShell.shell.appName).toBe('Grasp')
    expect(`${zhRoute.route.login} · ${zhShell.shell.appName}`).toBe('登录 · Grasp')
    expect(`${enRoute.route.login} · ${enShell.shell.appName}`).toBe('Login · Grasp')
  })
})
