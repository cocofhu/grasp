// @vitest-environment happy-dom
import { describe, expect, it, beforeEach, beforeAll, vi } from 'vitest'
import {
  ONBOARDING_SUPPRESS_KEY,
  ONBOARDING_AGENT_NAMES,
  ONBOARDING_REQUIRED_TEMPLATE_IDS,
  ONBOARDING_STEPS,
  applyDefaultTeamNames,
  assembleBootstrapBody,
  deriveOnboardingAgentNames,
  onboardingRoleNames,
  detectSystemLocale,
  suppressOnboarding,
  freshOnboardingDraft,
  freshOnboardingTeam,
  isOnboardingSuppressed,
  isProtectedOnboardingAgentName,
  needsOnboarding,
  teamNameIssues,
  teamValid,
  shouldAutoOpenOnboarding,
} from './onboardingWizard'
import { i18n } from '@/lib/shared/i18n'
import { validateAgentName } from '@/lib/agent/agentIO'
import { loadLocaleMessages } from '@/lib/shared/loadLocaleMessages'
import { locale } from '@/lib/shared/locale'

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
    expect(ONBOARDING_STEPS.map((s) => s.id)).toEqual(['prefs', 'credentials', 'model', 'team', 'summary', 'done'])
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

  it('sends the wizard language so the server names agents in it', () => {
    const d = freshOnboardingDraft()
    d.language = 'en'
    expect(assembleBootstrapBody(d).language).toBe('en')
    d.language = 'zh-CN'
    expect(assembleBootstrapBody(d).language).toBe('zh-CN')
  })

  it('sends every canonical name and a per-agent model', () => {
    const d = freshOnboardingDraft()
    d.language = 'zh-CN'
    applyDefaultTeamNames(d.team, deriveOnboardingAgentNames('zh-CN'))
    expect(d.team.map((m) => m.name)).toEqual(['需求澄清', '实现', '测试评审', '交付'])
    d.team[1]!.modelConfigurationId = 'model-review'
    d.team[1]!.name = '编码'
    expect(assembleBootstrapBody(d).agents).toEqual([
      { templateId: 'clarify', name: '需求澄清' },
      { templateId: 'implement', name: '实现', modelConfigurationId: 'model-review' },
      { templateId: 'test_review', name: '测试评审' },
      { templateId: 'deliver', name: '交付' },
    ])
  })

  it('keeps every template required and resets names to the canonical defaults', () => {
    const team = freshOnboardingTeam()
    expect(team.every((m) => m.enabled)).toBe(true)
    expect(ONBOARDING_REQUIRED_TEMPLATE_IDS).toEqual(['clarify', 'implement', 'test_review', 'deliver'])

    applyDefaultTeamNames(team, ['需求澄清', '实现', '测试评审', '交付'])
    team[0]!.name = '澄清官'
    team[0]!.nameEdited = true
    applyDefaultTeamNames(team, ['Clarify', 'Implement', 'TestReview', 'Deliver'])
    expect(team.map((m) => m.name)).toEqual(['Clarify', 'Implement', 'TestReview', 'Deliver'])
  })

  it('validates team names: required, invalid, duplicate; unchecked members are ignored', () => {
    const team = freshOnboardingTeam()
    expect(teamNameIssues(team).clarify).toBe('required')
    expect(teamValid(team)).toBe(false)
    applyDefaultTeamNames(team, [...ONBOARDING_AGENT_NAMES])
    expect(teamValid(team)).toBe(true)
    team[0]!.name = 'a b'
    team[2]!.name = '实现'
    const issues = teamNameIssues(team)
    expect(issues.clarify).toBe('invalid')
    expect(issues.implement).toBe('duplicate')
    expect(issues.test_review).toBe('duplicate')
    team[2]!.enabled = false
    expect(teamNameIssues(team).implement).toBe('')
  })

  it('treats canonical agent names as protected', () => {
    expect(isProtectedOnboardingAgentName('需求澄清')).toBe(true)
    expect(isProtectedOnboardingAgentName(' Clarify ')).toBe(true)
    expect(isProtectedOnboardingAgentName('自建')).toBe(false)
  })

  it('treats only a workspace without agents as needing onboarding', () => {
    expect(needsOnboarding([])).toBe(true)
    expect(needsOnboarding([{ name: '实现' }])).toBe(false)
  })

  it('derives role names independently of the workspace name', () => {
    expect(ONBOARDING_AGENT_NAMES).toEqual(['需求澄清', '实现', '测试评审', '交付'])
    expect(deriveOnboardingAgentNames()).toEqual([...ONBOARDING_AGENT_NAMES])
    expect(deriveOnboardingAgentNames('zh-CN')).toEqual([...ONBOARDING_AGENT_NAMES])
  })

  it('localizes default role names and keeps every one a valid Agent name', () => {
    expect(onboardingRoleNames('zh-CN')).toEqual([...ONBOARDING_AGENT_NAMES])
    expect(onboardingRoleNames('en')).toEqual(['Clarify', 'Implement', 'TestReview', 'Deliver'])
    expect(deriveOnboardingAgentNames('en')).toEqual(['Clarify', 'Implement', 'TestReview', 'Deliver'])
    for (const name of [
      ...deriveOnboardingAgentNames('en'),
      ...onboardingRoleNames('en'),
      ...onboardingRoleNames('zh-CN'),
    ]) {
      expect(validateAgentName(name)).toBe('')
    }
  })

  it('new draft can inherit app locale, not browser language (g1.2)', () => {
    locale.value = 'zh-CN'
    i18n.global.locale.value = 'zh-CN'
    vi.stubGlobal('navigator', { language: 'en-US' })
    expect(detectSystemLocale()).toBe('en')
    expect(freshOnboardingDraft().language).toBe('en')
    expect(freshOnboardingDraft({ inheritAppLocale: true }).language).toBe('zh-CN')
    vi.unstubAllGlobals()
  })

  it('auto-opens only in an empty workspace', () => {
    expect(shouldAutoOpenOnboarding([])).toBe(true)
    // Existing agents (including default role names) keep it closed too.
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
