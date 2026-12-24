// @vitest-environment happy-dom
import { describe, expect, it, beforeEach, beforeAll, vi } from 'vitest'
import {
  ONBOARDING_SUPPRESS_KEY,
  ONBOARDING_STEPS,
  assembleBootstrapBody,
  detectSystemLocale,
  suppressOnboarding,
  freshOnboardingDraft,
  isOnboardingSuppressed,
  needsOnboarding,
  shouldAutoOpenOnboarding,
} from './onboardingWizard'
import { i18n } from '@/plugins/api/shared/i18n'
import { loadLocaleMessages } from '@/plugins/api/shared/loadLocaleMessages'
import { locale } from '@/plugins/api/shared/locale'

beforeAll(async () => {
  const [zh, en] = await Promise.all([loadLocaleMessages('zh-CN'), loadLocaleMessages('en')])
  i18n.global.setLocaleMessage('zh-CN', zh)
  i18n.global.setLocaleMessage('en', en)
})

describe('onboardingWizard', () => {
  beforeEach(() => {
    localStorage.clear()
    i18n.global.locale.value = 'zh-CN'
    locale.value = 'zh-CN'
  })

  it('has one topic per step and defaults language from the system', () => {
    expect(ONBOARDING_STEPS.map((s) => s.id)).toEqual(['prefs', 'credentials', 'model', 'summary', 'done'])
    vi.stubGlobal('navigator', { language: 'zh-CN' })
    expect(detectSystemLocale()).toBe('zh-CN')
    expect(freshOnboardingDraft().language).toBe('zh-CN')
    vi.stubGlobal('navigator', { language: 'en-US' })
    expect(detectSystemLocale()).toBe('en')
    expect(freshOnboardingDraft().language).toBe('en')
    vi.unstubAllGlobals()
  })

  it('defaults theme from the current app theme', () => {
    expect(freshOnboardingDraft().theme).toBe('dark')
  })

  it('submits the model configuration without a default repository without secrets', () => {
    const d = freshOnboardingDraft()
    d.modelConfigurationId = 'model-main'
    const body = assembleBootstrapBody(d)
    expect(body.modelConfigurationId).toBe('model-main')
    expect(body).not.toHaveProperty('repoCredentialId')
    for (const field of [
      'gitBindings',
      'apiKey',
      'acpBackend',
      'cliModel',
      'openCodeProvider',
      'githubToken',
      'gitCredentialType',
      'herokuRepos',
      'featureHint',
    ])
      expect(body).not.toHaveProperty(field)
  })

  it('submits only the selected configuration and language', () => {
    const draft = freshOnboardingDraft()
    draft.language = 'en'
    draft.modelConfigurationId = 'model-main'
    expect(assembleBootstrapBody(draft)).toEqual({ modelConfigurationId: 'model-main' })
  })

  it('treats only a workspace without agents as needing onboarding', () => {
    expect(needsOnboarding([])).toBe(true)
    expect(needsOnboarding([{ name: '实现' }])).toBe(false)
  })

  it('auto-opens only in an empty workspace', () => {
    expect(shouldAutoOpenOnboarding([])).toBe(true)
    // Existing agents keep it closed too.
    expect(shouldAutoOpenOnboarding([{ name: '实现' }])).toBe(false)
    expect(shouldAutoOpenOnboarding([{ name: 'Clarify' }])).toBe(false)
  })

  it('the storage escape hatch suppresses auto-open for tests and debugging', () => {
    expect(isOnboardingSuppressed()).toBe(false)
    suppressOnboarding()
    expect(isOnboardingSuppressed()).toBe(true)
    expect(ONBOARDING_SUPPRESS_KEY).toBe('grasp-onboarding-suppress')
    expect(localStorage.getItem(ONBOARDING_SUPPRESS_KEY)).toBe('1')
    expect(shouldAutoOpenOnboarding([])).toBe(false)
  })
})
