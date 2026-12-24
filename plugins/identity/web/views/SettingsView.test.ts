// @vitest-environment happy-dom
import { catalogText } from '@/test/catalogText'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'

const authMocks = vi.hoisted(() => ({ isAdmin: true }))

const apiMocks = vi.hoisted(() => ({
  getSettings: vi.fn(),
  updateSettings: vi.fn(),
  updateInstallation: vi.fn(),
  sandboxCapacity: vi.fn(),
}))

const installationState = await vi.hoisted(async () => {
  const { ref } = await import('vue')
  const installation = ref<any>({ id: 'ws-1', name: 'Studio', description: 'Our studio', unknownModelDisplayName: '' })
  return {
    installation,
    loading: ref(false),
    error: ref(''),
    ensureLoaded: vi.fn(async () => installation.value),
    reload: vi.fn(async () => installation.value),
  }
})

vi.mock('@plugins/identity/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/identity/web/contracts/client')>('@plugins/identity/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      getSettings: apiMocks.getSettings,
      updateSettings: apiMocks.updateSettings,
      updateInstallation: apiMocks.updateInstallation,
    },
  }
})
vi.mock('@plugins/sandbox/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/sandbox/web/contracts/client')>('@plugins/sandbox/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      sandboxCapacity: apiMocks.sandboxCapacity,
    },
  }
})

vi.mock('@/plugins/api/composables/useAuth', async () => {
  const { ref } = await import('vue')
  return {
    useAuth: () => ({ user: ref({ username: 'admin', isAdmin: authMocks.isAdmin }) }),
  }
})

vi.mock('../contracts/useInstallationContext', () => ({
  useInstallationContext: () => installationState,
}))

import SettingsView from './SettingsView.vue'

const src = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'SettingsView.vue'), 'utf8')

const SETTINGS = {
  brand: { product_name: 'Acme Flow', home_subtitle: 'Clarify together' },
  items: [
    { key: 'sandbox_idle_ttl_minutes', value: 60, min: 1, source: 'db', locked: false },
    { key: 'max_sandboxes', value: 3, min: 1, source: 'db', locked: false },
    { key: 'sandbox_memory_mb', value: 8192, min: 0, source: 'config', locked: false },
    { key: 'agent_idle_timeout_minutes', value: 20, min: 2, max: 120, source: 'config', locked: false },
  ],
}

function mountSettings(locale: 'zh-CN' | 'en' = 'zh-CN') {
  const i18n = createI18n({
    legacy: false,
    locale,
    messages: {
      'zh-CN': { ...common, ...pages },
      en: { ...enCommon, ...enPages },
    },
  })
  return mount(SettingsView, {
    global: {
      plugins: [i18n],
      stubs: {
        Icon: true,
        AppButton: { template: '<button type="button" v-bind="$attrs"><slot /></button>' },
      },
    },
  })
}

beforeEach(() => {
  apiMocks.sandboxCapacity.mockResolvedValue({ used: 0, limit: 3 })
  authMocks.isAdmin = true
  installationState.installation.value = { id: 'ws-1', name: 'Studio', description: 'Our studio', unknownModelDisplayName: '' }
  installationState.loading.value = false
  installationState.error.value = ''
  apiMocks.updateInstallation.mockImplementation(async (patch: Record<string, unknown>) => ({ ...installationState.installation.value, ...patch }))
})

describe('SettingsView loading source lock', () => {
  it('first load uses grouped form skeleton, not EmptyState loadingTitle', () => {
    expect(src).toMatch(/data-testid="settings-form-skeleton"/)
    expect(src).not.toMatch(/EmptyState/)
    expect(src).not.toMatch(/pages\.settings\.loadingTitle/)
    expect(src).toMatch(/admin-list-thin-bar bg-accent/)
    expect(src).toMatch(/opacity-\[0\.55\]/)
    expect(src).toMatch(/class="settings-page"/)
    expect(src).not.toMatch(/overflow-y-auto/)
    expect(src).toMatch(/data-testid="settings-save-actions"/)
  })
})

describe('SettingsView brand copy', () => {
  it('hydrates and saves both brand fields with scheduling values', async () => {
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    apiMocks.sandboxCapacity.mockResolvedValue({ used: 0, limit: 3 })
    apiMocks.updateSettings.mockResolvedValue({
      ...SETTINGS,
      brand: { product_name: 'New Name', home_subtitle: 'New subtitle' },
    })
    const w = mountSettings()
    await flushPromises()
    expect(w.get('[data-testid="brand-product-name"]').element).toHaveProperty('value', 'Acme Flow')
    expect(w.get('[data-testid="brand-home-subtitle"]').element).toHaveProperty('value', 'Clarify together')
    expect(w.get('[data-testid="brand-home-subtitle"]').attributes('placeholder')).toBe('我们应该做些什么？')
    await w.get('[data-testid="brand-product-name"]').setValue('New Name')
    await w.get('[data-testid="brand-home-subtitle"]').setValue('New subtitle')
    const saveButton = w.findAll('button').find((button) => button.text().includes('保存'))
    await saveButton!.trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).not.toHaveBeenCalled()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith({
      brand_product_name: 'New Name',
      brand_home_subtitle: 'New subtitle',
    })
    w.unmount()
  })
})

describe('SettingsView resource inputs', () => {
  it('labels the controls and exposes their units to assistive technology', async () => {
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    const w = mountSettings()
    await flushPromises()
    const ttl = w.get('#setting-sandbox_idle_ttl_minutes')
    expect(w.get('label[for="setting-sandbox_idle_ttl_minutes"]').text()).toBe('E2B 空闲回收时间')
    expect(w.get(`#${ttl.attributes('aria-describedby')}`).text()).toBe('分钟')
    expect(w.get('label[for="setting-max_sandboxes"]').text()).toBe('沙箱数量上限')
    expect(w.get('#setting-max_sandboxes').attributes('aria-describedby')).toBeUndefined()
    w.unmount()
  })
})

describe('SettingsView sandbox memory', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.sandboxCapacity.mockResolvedValue({ used: 0, limit: 3 })
  })

  it.each([undefined, 'template'])('saves editable memory in MiB even with an optional reason of %s', async (lockReason) => {
    apiMocks.getSettings.mockResolvedValue({
      ...SETTINGS,
      items: SETTINGS.items.map(item => item.key === 'sandbox_memory_mb' ? { ...item, lockReason } : item),
    })
    apiMocks.updateSettings.mockResolvedValue(SETTINGS)
    const w = mountSettings()
    await flushPromises()

    expect(w.text()).toContain('沙箱资源')
    const input = w.find('#setting-sandbox_memory_mb')
    expect(input.exists()).toBe(true)
    expect(input.attributes('disabled')).toBeUndefined()
    expect(input.element).toHaveProperty('value', '8192')
    expect(input.attributes('min')).toBe('0')
    expect(w.get('#unit-sandbox_memory_mb').text()).toBe('MiB')
    expect(w.find('label[for="setting-sandbox_memory_mb"]').text()).toContain('单个沙箱内存')

    await input.setValue('12288')
    const saveButton = w.findAll('button').find((button) => button.text().includes('保存'))
    await saveButton!.trigger('click')
    await flushPromises()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith(expect.objectContaining({
      sandbox_memory_mb: 12288,
    }))
    w.unmount()
  })

  it('clears memory overrides and displays the gateway default', async () => {
    const following = { ...SETTINGS, items: SETTINGS.items.map((item) => item.key === 'sandbox_memory_mb' ? { ...item, value: 0 } : item) }
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    apiMocks.updateSettings.mockResolvedValue(following)
    const w = mountSettings()
    await flushPromises()
    await w.get('#setting-sandbox_memory_mb').setValue('0')
    await w.findAll('button').find((button) => button.text().includes('保存'))!.trigger('click')
    await flushPromises()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith(expect.objectContaining({ sandbox_memory_mb: 0 }))
    expect(w.get('#setting-sandbox_memory_mb').element).toHaveProperty('value', '0')
    expect(w.get('#hint-sandbox_memory_mb').text()).toBe('0 使用默认值')
    w.unmount()
  })

  it.each([
    ['template', '由模板决定'],
    ['unavailable', '网关类型未知'],
  ])('shows the supplied reason %s on a disabled memory field', async (lockReason, label) => {
    const locked = {
      ...SETTINGS,
      items: SETTINGS.items.map(item => item.key === 'sandbox_memory_mb' ? { ...item, locked: true, lockReason } : item),
    }
    apiMocks.getSettings.mockResolvedValue(locked)
    apiMocks.updateSettings.mockResolvedValue(locked)
    const w = mountSettings()
    await flushPromises()
    const input = w.get('#setting-sandbox_memory_mb')
    expect(input.element).toHaveProperty('disabled', true)
    expect(input.element).toHaveProperty('value', label)
    expect(w.find('#unit-sandbox_memory_mb').exists()).toBe(false)
    expect(w.find('#lock-sandbox_memory_mb').exists()).toBe(false)
    await w.get('#setting-max_sandboxes').setValue('5')
    await w.findAll('button').find(button => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith({ max_sandboxes: 5 })
    expect(w.get('#setting-sandbox_memory_mb').element).toHaveProperty('disabled', true)
    w.unmount()
  })

  it('renders the agent no-activity limit with its range and saves it', async () => {
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    apiMocks.updateSettings.mockResolvedValue(SETTINGS)
    const w = mountSettings()
    await flushPromises()

    const input = w.find('#setting-agent_idle_timeout_minutes')
    expect(input.element).toHaveProperty('value', '20')
    expect(input.attributes('min')).toBe('2')
    expect(input.attributes('max')).toBe('120')
    expect(w.find('label[for="setting-agent_idle_timeout_minutes"]').text()).toContain('Agent 无活动超时')

    await input.setValue('45')
    const saveButton = w.findAll('button').find((button) => button.text().includes('保存'))
    await saveButton!.trigger('click')
    await flushPromises()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith(expect.objectContaining({
      agent_idle_timeout_minutes: 45,
    }))
    w.unmount()
  })
})

describe('SettingsView loading states', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.sandboxCapacity.mockResolvedValue({ used: 0, limit: 3 })
  })

  it('shows form skeleton before settings arrive', async () => {
    let release!: (v: unknown) => void
    apiMocks.getSettings.mockReturnValue(new Promise((resolve) => { release = resolve }))
    const w = mountSettings()
    await flushPromises()
    expect(w.find('[data-testid="settings-form-skeleton"]').exists()).toBe(true)
    release!(SETTINGS)
    await flushPromises()
    expect(w.find('[data-testid="settings-form-skeleton"]').exists()).toBe(false)
    expect(w.text()).toContain('沙箱数量上限')
    w.unmount()
  })

  it('reset keeps form fields on screen with thin progress', async () => {
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    const w = mountSettings()
    await flushPromises()
    expect(w.find('input').exists()).toBe(true)
    let release!: (v: unknown) => void
    apiMocks.getSettings.mockReturnValue(new Promise((resolve) => { release = resolve }))
    const resetBtn = w.findAll('button').find((b) => b.text().includes('重置'))
    expect(resetBtn).toBeTruthy()
    await resetBtn!.trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="settings-thin-progress"]').exists()).toBe(true)
    expect(w.find('input').exists()).toBe(true)
    expect(w.find('[data-testid="settings-form-skeleton"]').exists()).toBe(false)
    release!(SETTINGS)
    await flushPromises()
    w.unmount()
  })

  it('shows the permission state on 403', async () => {
    apiMocks.getSettings.mockRejectedValue(Object.assign(new Error('forbidden'), { status: 403 }))
    const w = mountSettings()
    await flushPromises()
    expect(w.find('[data-testid="settings-denied"]').exists()).toBe(true)
    expect(w.find('[data-testid="settings-form-skeleton"]').exists()).toBe(false)
    expect(w.find('[data-testid="installation-info-section"]').exists()).toBe(false)
    w.unmount()
  })
})

describe('SettingsView grouped form behavior', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    apiMocks.updateSettings.mockResolvedValue(SETTINGS)
    apiMocks.sandboxCapacity.mockResolvedValue({ used: 0, limit: 3 })
  })

  it('keeps environment-locked values read-only and omits them from saves', async () => {
    const locked = {
      ...SETTINGS,
      items: SETTINGS.items.map((item) => item.key === 'max_sandboxes' ? { ...item, source: 'env', locked: true } : item),
    }
    apiMocks.getSettings.mockResolvedValue(locked)
    apiMocks.updateSettings.mockResolvedValue(locked)
    const w = mountSettings()
    await flushPromises()
    expect(w.get('#setting-max_sandboxes').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('环境变量锁定')
    await w.get('[data-testid="brand-product-name"]').setValue('Renamed')
    await w.findAll('button').find((button) => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith(expect.objectContaining({ brand_product_name: 'Renamed' }))
    expect(apiMocks.updateSettings.mock.calls[0]![0]).not.toHaveProperty('max_sandboxes')
    w.unmount()
  })

  it('leaves brand fields read-only for non-admins and saves only allowed numeric values', async () => {
    authMocks.isAdmin = false
    const w = mountSettings()
    await flushPromises()
    expect(w.get('[data-testid="brand-product-name"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="brand-home-subtitle"]').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('仅管理员可修改品牌文案')
    await w.get('#setting-max_sandboxes').setValue(5)
    await w.findAll('button').find((button) => button.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith(expect.objectContaining({ max_sandboxes: 5 }))
    expect(apiMocks.updateSettings.mock.calls[0]![0]).not.toHaveProperty('brand_product_name')
    expect(apiMocks.updateSettings.mock.calls[0]![0]).not.toHaveProperty('brand_home_subtitle')
    w.unmount()
  })

  it('groups available limits with their sources and rules in a closed disclosure', async () => {
    const w = mountSettings()
    await flushPromises()
    const resources = w.get('[data-testid="sandbox-settings-group"]')
    const help = resources.get('details')
    expect(help.attributes('open')).toBeUndefined()
    expect(help.get('summary').text()).toBe('参数说明')
    expect(resources.findAll('input[type=number]')).toHaveLength(4)
    expect(help.findAll('dt')).toHaveLength(4)
    expect(help.text()).toContain('默认配置')
    expect(help.text()).toContain('自定义内存至少为 1024 MiB')
    expect(help.text()).toContain('E2B 的值须与所选模板一致')
    expect(help.text()).toContain('每个项目最多使用一个活动沙箱')
    expect(resources.get('.settings-fields').text()).not.toContain('默认配置')
    w.unmount()
  })

  it('rejects an invalid sandbox limit and keeps the edit after a save failure', async () => {
    const w = mountSettings()
    await flushPromises()
    await w.get('#setting-max_sandboxes').setValue(0)
    const save = w.findAll('button').find((button) => button.text() === '保存')!
    await save.trigger('click')
    expect(apiMocks.updateSettings).not.toHaveBeenCalled()
    expect(w.get('[role="alert"]').text()).toContain('不能小于 1')
    await w.get('#setting-max_sandboxes').setValue(6)
    apiMocks.updateSettings.mockRejectedValueOnce(new Error('Save unavailable'))
    await save.trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toContain('Save unavailable')
    expect(w.get('#setting-max_sandboxes').element).toHaveProperty('value', '6')
    w.unmount()
  })

  it.each([
    ['zh-CN', '保存', 'E2B 空闲回收时间不能超过 1440 分钟'],
    ['en', 'Save', 'E2B idle reclaim time cannot exceed 1440 min.'],
  ] as const)('checks the advertised idle limit before either save in %s', async (locale, action, message) => {
    apiMocks.getSettings.mockResolvedValue({
      ...SETTINGS,
      items: SETTINGS.items.map(item => item.key === 'sandbox_idle_ttl_minutes' ? { ...item, max: 1440 } : item),
    })
    const w = mountSettings(locale)
    await flushPromises()
    const ttl = w.get('#setting-sandbox_idle_ttl_minutes')
    expect(ttl.attributes('max')).toBe('1440')
    const save = w.findAll('button').find(button => button.text() === action)!
    await w.get('#installation-meta-name').setValue('Updated studio')
    await ttl.setValue('1441')
    await save.trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe(message)
    expect(apiMocks.updateInstallation).not.toHaveBeenCalled()
    expect(apiMocks.updateSettings).not.toHaveBeenCalled()
    await ttl.setValue('1440')
    await save.trigger('click')
    await flushPromises()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith({ sandbox_idle_ttl_minutes: 1440 })
    expect(w.find('[role="alert"]').exists()).toBe(false)
    w.unmount()
  })

  it('retries a failed initial settings request', async () => {
    apiMocks.getSettings.mockRejectedValueOnce(new Error('Service unavailable'))
    const w = mountSettings()
    await flushPromises()
    expect(w.find('[data-testid="settings-failed"]').exists()).toBe(true)
    await w.get('[data-testid="settings-retry"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="settings-failed"]').exists()).toBe(false)
    expect(w.get('#setting-max_sandboxes').element).toHaveProperty('value', '3')
    w.unmount()
  })

  it('polls capacity every five seconds, retains the last values on failure, and stops on unmount', async () => {
    vi.useFakeTimers()
    const w = mountSettings()
    try {
      apiMocks.sandboxCapacity.mockResolvedValue({ used: 5, limit: 3 })
      await flushPromises()
      await vi.advanceTimersByTimeAsync(5000)
      await flushPromises()
      const usage = w.get('[data-testid="settings-capacity-usage"]')
      expect(usage.text()).toContain('5 / 3')
      expect(usage.findAll('[role="progressbar"]')).toHaveLength(1)
      expect(usage.text()).not.toContain('4/4')
      expect(usage.find('.bg-err').exists()).toBe(true)
      await w.get('#setting-max_sandboxes').setValue(12)
      apiMocks.sandboxCapacity.mockResolvedValueOnce({ used: 2, limit: 3 })
      await vi.advanceTimersByTimeAsync(5000)
      await flushPromises()
      expect(usage.text()).toContain('2 / 3')
      expect(w.get('#setting-max_sandboxes').element).toHaveProperty('value', '12')
      apiMocks.sandboxCapacity.mockRejectedValueOnce(new Error('Usage unavailable'))
      await vi.advanceTimersByTimeAsync(5000)
      await flushPromises()
      expect(usage.text()).toContain('Usage unavailable')
      expect(usage.text()).toContain('2 / 3')
      w.unmount()
      const callCount = apiMocks.sandboxCapacity.mock.calls.length
      await vi.advanceTimersByTimeAsync(10000)
      expect(apiMocks.sandboxCapacity.mock.calls.length).toBe(callCount)
    } finally {
      w.unmount()
      vi.useRealTimers()
    }
  })
})

describe('SettingsView installation information on the general page', () => {
  function saveButton(w: ReturnType<typeof mountSettings>) {
    return w.findAll('button').find((button) => button.text() === '保存')!
  }

  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    apiMocks.updateSettings.mockResolvedValue(SETTINGS)
    apiMocks.sandboxCapacity.mockResolvedValue({ used: 0, limit: 3 })
    apiMocks.updateInstallation.mockImplementation(async (patch: Record<string, unknown>) => ({ ...installationState.installation.value, ...patch }))
  })

  it('places installation information above brand copy and keeps a single footer', async () => {
    const w = mountSettings()
    await flushPromises()
    const titles = w.findAll('h2').map((heading) => heading.text())
    expect(w.find('[data-testid="interface-language"]').exists()).toBe(true)
    expect(titles.slice(1)).toEqual(['平台信息', '品牌文案', '沙箱资源'])
    expect(w.findAll('[data-testid="settings-save-actions"]')).toHaveLength(1)
    expect(w.get('#installation-meta-name').element).toHaveProperty('value', 'Studio')
    expect(w.find('[data-testid="installation-meta-unknown-display-clear"]').exists()).toBe(false)
    expect(w.get('[data-testid="settings-save-actions"]').text()).toContain('重置')
    expect(w.get('[data-testid="settings-save-actions"]').text()).toContain('保存')
    w.unmount()
  })

  it('submits only the installation when its fields change', async () => {
    const w = mountSettings()
    await flushPromises()
    await w.get('#installation-meta-name').setValue('New studio')
    await w.get('#installation-meta-desc').setValue('A shared installation')
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).toHaveBeenCalledWith({ name: 'New studio', description: 'A shared installation', unknownModelDisplayName: '' })
    expect(apiMocks.updateSettings).not.toHaveBeenCalled()
    expect(installationState.installation.value.name).toBe('New studio')
    expect(w.get('[data-testid="settings-save-actions"]').text()).toContain('已保存')
    expect(saveButton(w).attributes('disabled')).toBeDefined()
    w.unmount()
  })

  it('submits only changed platform values when installation information is untouched', async () => {
    const w = mountSettings()
    await flushPromises()
    await w.get('#setting-max_sandboxes').setValue('8')
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).not.toHaveBeenCalled()
    expect(apiMocks.updateSettings).toHaveBeenCalledWith({ max_sandboxes: 8 })
    w.unmount()
  })

  it('submits both sides from one click and omits locked values and brand for non-admins', async () => {
    authMocks.isAdmin = false
    const locked = {
      ...SETTINGS,
      items: SETTINGS.items.map((item) => item.key === 'sandbox_memory_mb' ? { ...item, locked: true, source: 'env' } : item),
    }
    apiMocks.getSettings.mockResolvedValue(locked)
    const w = mountSettings()
    await flushPromises()
    expect(w.get('#setting-sandbox_memory_mb').attributes('aria-describedby')).toContain('lock-sandbox_memory_mb')
    expect(w.get('#lock-sandbox_memory_mb').text()).toContain('环境变量锁定')
    await w.get('#installation-meta-name').setValue('Renamed')
    await w.get('#setting-max_sandboxes').setValue('9')
    await w.get('#setting-sandbox_memory_mb').setValue('2048')
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).toHaveBeenCalledWith(expect.objectContaining({ name: 'Renamed' }))
    expect(apiMocks.updateSettings).toHaveBeenCalledWith({ max_sandboxes: 9 })
    expect(apiMocks.updateSettings.mock.calls[0]![0]).not.toHaveProperty('brand_product_name')
    expect(apiMocks.updateSettings.mock.calls[0]![0]).not.toHaveProperty('sandbox_memory_mb')
    w.unmount()
  })

  it('blocks both requests when the name, display name, or sandbox limit is invalid', async () => {
    const w = mountSettings()
    await flushPromises()
    await w.get('#installation-meta-name').setValue('   ')
    await w.get('#setting-max_sandboxes').setValue('8')
    await saveButton(w).trigger('click')
    expect(apiMocks.updateInstallation).not.toHaveBeenCalled()
    expect(apiMocks.updateSettings).not.toHaveBeenCalled()
    expect(w.get('[data-testid="installation-meta-name-error"]').text()).toContain('平台名称不能为空')

    await w.get('#installation-meta-name').setValue('Studio')
    await w.get('[data-testid="installation-meta-unknown-display"]').setValue('x'.repeat(65))
    await saveButton(w).trigger('click')
    expect(apiMocks.updateInstallation).not.toHaveBeenCalled()
    expect(apiMocks.updateSettings).not.toHaveBeenCalled()
    expect(w.get('[data-testid="installation-meta-unknown-display-error"]').text()).toContain('64')

    await w.get('[data-testid="installation-meta-unknown-display"]').setValue('gpt-5')
    await w.get('#setting-max_sandboxes').setValue('0')
    await saveButton(w).trigger('click')
    expect(apiMocks.updateInstallation).not.toHaveBeenCalled()
    expect(apiMocks.updateSettings).not.toHaveBeenCalled()
    expect(w.get('[role="alert"]').text()).toContain('不能小于 1')
    w.unmount()
  })

  it('keeps the failed side editable and does not roll back the saved side', async () => {
    apiMocks.updateSettings.mockRejectedValueOnce(new Error('platform down'))
    const w = mountSettings()
    await flushPromises()
    await w.get('#installation-meta-name').setValue('Kept')
    await w.get('#setting-max_sandboxes').setValue('8')
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe('平台参数保存失败：platform down')
    expect(w.get('[role="alert"]').text()).not.toContain('平台信息保存失败')
    expect(installationState.installation.value.name).toBe('Kept')
    expect(w.get('#setting-max_sandboxes').element).toHaveProperty('value', '8')
    expect(saveButton(w).attributes('disabled')).toBeUndefined()

    apiMocks.updateSettings.mockResolvedValueOnce({
      ...SETTINGS,
      items: SETTINGS.items.map((item) => item.key === 'max_sandboxes' ? { ...item, value: 8 } : item),
    })
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).toHaveBeenCalledTimes(1)
    expect(apiMocks.updateSettings).toHaveBeenCalledTimes(2)
    expect(saveButton(w).attributes('disabled')).toBeDefined()
    w.unmount()
  })

  it('retains installation edits when only that side fails', async () => {
    apiMocks.updateInstallation.mockRejectedValueOnce(new Error('installation down'))
    apiMocks.updateSettings.mockResolvedValueOnce({
      ...SETTINGS,
      items: SETTINGS.items.map((item) => item.key === 'max_sandboxes' ? { ...item, value: 8 } : item),
    })
    const w = mountSettings()
    await flushPromises()
    await w.get('#installation-meta-name').setValue('Still editing')
    await w.get('#setting-max_sandboxes').setValue('8')
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe('平台信息保存失败：installation down')
    expect(w.get('[role="alert"]').text()).not.toContain('平台参数保存失败')
    expect(w.get('#installation-meta-name').element).toHaveProperty('value', 'Still editing')
    expect(w.get('#setting-max_sandboxes').element).toHaveProperty('value', '8')
    expect(installationState.installation.value.name).toBe('Studio')
    expect(saveButton(w).attributes('disabled')).toBeUndefined()
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).toHaveBeenCalledTimes(2)
    expect(apiMocks.updateSettings).toHaveBeenCalledTimes(1)
    w.unmount()
  })

  it('hides the saved status after clearing a display name that was just saved', async () => {
    const w = mountSettings()
    await flushPromises()
    await w.get('[data-testid="installation-meta-unknown-display"]').setValue('gpt-5')
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).toHaveBeenCalledTimes(1)
    expect(w.get('[data-testid="settings-save-actions"]').text()).toContain('已保存')

    await w.get('[data-testid="installation-meta-unknown-display-clear"]').trigger('click')
    expect(apiMocks.updateInstallation).toHaveBeenCalledTimes(1)
    expect(w.get('[data-testid="installation-meta-unknown-display"]').element).toHaveProperty('value', '')
    expect(w.get('[data-testid="settings-save-actions"]').text()).not.toContain('已保存')
    expect(saveButton(w).attributes('disabled')).toBeUndefined()
    w.unmount()
  })

  it('joins an English failure reason with an ASCII colon', async () => {
    apiMocks.updateSettings.mockRejectedValueOnce(new Error('platform down'))
    const w = mountSettings('en')
    await flushPromises()
    await w.get('#installation-meta-name').setValue('Kept')
    await w.get('#setting-max_sandboxes').setValue('8')
    await w.findAll('button').find((button) => button.text() === 'Save')!.trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe('Platform settings failed to save: platform down')
    expect(w.get('[role="alert"]').text()).not.toContain('：')
    w.unmount()
  })

  it('clears the display name locally and saves it with the footer', async () => {
    installationState.installation.value = { ...installationState.installation.value, unknownModelDisplayName: 'gpt-5' }
    const w = mountSettings()
    await flushPromises()
    await w.get('[data-testid="installation-meta-unknown-display-clear"]').trigger('click')
    expect(apiMocks.updateInstallation).not.toHaveBeenCalled()
    expect(w.get('[data-testid="installation-meta-unknown-display"]').element).toHaveProperty('value', '')
    expect(w.get('[data-testid="settings-save-actions"]').text()).not.toContain('已保存')
    expect(saveButton(w).attributes('disabled')).toBeUndefined()
    await saveButton(w).trigger('click')
    await flushPromises()
    expect(apiMocks.updateInstallation).toHaveBeenCalledWith(expect.objectContaining({ unknownModelDisplayName: '' }))
    expect(apiMocks.updateSettings).not.toHaveBeenCalled()
    w.unmount()
  })

  it('resets both drafts and ignores a save that finishes after leaving the page', async () => {
    const w = mountSettings()
    await flushPromises()
    await w.get('#installation-meta-name').setValue('Temporary')
    await w.get('#setting-max_sandboxes').setValue('8')
    await w.findAll('button').find((button) => button.text() === '重置')!.trigger('click')
    expect(w.get('#installation-meta-name').element).toHaveProperty('value', 'Studio')
    expect(w.get('#setting-max_sandboxes').element).toHaveProperty('value', '3')

    let resolveSave!: (value: unknown) => void
    apiMocks.updateInstallation.mockReturnValueOnce(new Promise((resolve) => { resolveSave = resolve }))
    await w.get('#installation-meta-name').setValue('Late')
    await saveButton(w).trigger('click')
    w.unmount()
    resolveSave({ id: 'ws-1', name: 'Late', description: 'Our studio', unknownModelDisplayName: '' })
    await flushPromises()
    expect(installationState.installation.value.name).toBe('Studio')
  })

  it('does not show a saveable installation form when installation context failed', async () => {
    installationState.installation.value = null
    installationState.error.value = 'installation unavailable'
    const w = mountSettings()
    await flushPromises()
    expect(w.find('[data-testid="settings-failed"]').exists()).toBe(true)
    expect(w.find('#installation-meta-name').exists()).toBe(false)
    expect(w.find('[data-testid="settings-save-actions"]').exists()).toBe(false)
    w.unmount()
  })
})

describe('SettingsView sandbox capacity', () => {
  it('shows usage once, alongside the editable limit', async () => {
    apiMocks.getSettings.mockResolvedValue(SETTINGS)
    apiMocks.sandboxCapacity.mockResolvedValue({ used: 5, limit: 15 })
    const w = mountSettings()
    await flushPromises()
    const resources = w.get('[data-testid="sandbox-settings-group"]')
    expect(resources.get('[data-testid="sandbox-capacity-total"]').text()).toBe('5 / 15')
    expect(resources.find('#setting-max_sandboxes').exists()).toBe(true)
    expect(w.findAll('[role="progressbar"]')).toHaveLength(1)
    expect(w.find('[data-testid="settings-overview-stats"]').exists()).toBe(false)
    expect(w.get('[data-testid="settings-page-header"] h1').text()).toBe(catalogText(pages, 'pages.settings.title'))
    w.unmount()
  })

  it('hides usage when the settings fail to load', async () => {
    apiMocks.getSettings.mockRejectedValue(new Error('boom'))
    const w = mountSettings()
    await flushPromises()
    expect(w.find('[data-testid="settings-capacity-usage"]').exists()).toBe(false)
    w.unmount()
  })
})
