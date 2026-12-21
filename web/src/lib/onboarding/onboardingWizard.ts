import type { AppLocale } from '@/lib/shared/loadLocaleMessages'
import type { ThemeName } from '@/lib/shared/theme'
import { theme } from '@/lib/shared/theme'

/** Default Agent created during initial setup. */
export const DEFAULT_AGENT_NAME = 'Assistant'

export type OnboardingMode = 'firstInstall' | 'retry'

export type OnboardingStepId = 'prefs' | 'credentials' | 'model' | 'summary' | 'done'

type OnboardingStep = {
  id: OnboardingStepId
  labelKey: string
}

/** Same steps in every mode, one topic per page; `done` is the success page after generating. */
export const ONBOARDING_STEPS: OnboardingStep[] = [
  { id: 'prefs', labelKey: 'pages.onboarding.steps.prefs' },
  { id: 'credentials', labelKey: 'pages.onboarding.steps.credentials' },
  { id: 'model', labelKey: 'pages.onboarding.steps.model' },
  { id: 'summary', labelKey: 'pages.onboarding.steps.summary' },
  { id: 'done', labelKey: 'pages.onboarding.steps.done' },
]

export type OnboardingDraft = {
  step: number
  language: AppLocale
  theme: ThemeName
  modelConfigurationId: string
}

export type OnboardingBootstrapBody = {
  modelConfigurationId: string
  modelConfigurationIds?: string[]
  language?: AppLocale
  region?: string
}
export type OnboardingBootstrapResult = {
  defaultAgentId: string
  defaultAgentLanguageKept?: boolean
}

/**
 * Stops automatic first-install prompting in this browser. Written when the
 * user dismisses the wizard; explicit entries (settings) ignore it.
 */
export const ONBOARDING_SUPPRESS_KEY = 'grasp-onboarding-suppress'

export function isOnboardingSuppressed(): boolean {
  try {
    return localStorage.getItem(ONBOARDING_SUPPRESS_KEY) === '1'
  } catch {
    return true
  }
}

export function suppressOnboarding(): void {
  try {
    localStorage.setItem(ONBOARDING_SUPPRESS_KEY, '1')
  } catch {
    /* ignore */
  }
}

export function needsOnboarding(agents: { name?: string }[]): boolean {
  return agents.length === 0
}

export function shouldAutoOpenOnboarding(agents: { name?: string }[]): boolean {
  if (isOnboardingSuppressed()) return false
  return needsOnboarding(agents)
}

export function freshOnboardingDraft(): OnboardingDraft {
  return { step: 0, language: detectSystemLocale(), theme: theme.value, modelConfigurationId: '' }
}

/** First-install language defaults to the browser/OS language, not a prior app preference. */
export function detectSystemLocale(): AppLocale {
  if (typeof navigator === 'undefined') return 'zh-CN'
  return (navigator.language || '').toLowerCase().startsWith('zh') ? 'zh-CN' : 'en'
}

export function assembleBootstrapBody(draft: OnboardingDraft): OnboardingBootstrapBody {
  return { modelConfigurationId: draft.modelConfigurationId, language: draft.language }
}
