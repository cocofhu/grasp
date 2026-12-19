import type { AppLocale } from '@/lib/shared/loadLocaleMessages'
import type { ThemeName } from '@/lib/shared/theme'
import { locale } from '@/lib/shared/locale'
import { theme } from '@/lib/shared/theme'
import { normalizeAgentName, validateAgentName } from '@/lib/agent/agentIO'

/** Empty Agent created by first-install setup for Solo conversations. */
export const ONBOARDING_SOLO_AGENT_NAME = 'Solo'

/** Built-in templates the wizard creates, in display order (server TeamEngineerTemplates). */
export type OnboardingTemplateId = 'clarify' | 'implement' | 'test_review' | 'deliver'

const ONBOARDING_TEMPLATES: readonly { id: OnboardingTemplateId; label: string }[] = [
  { id: 'clarify', label: '需求澄清' },
  { id: 'implement', label: '实现' },
  { id: 'test_review', label: '测试评审' },
  { id: 'deliver', label: '交付' },
]

/**
 * All four roles are required. Names are the canonical ones for the wizard
 * language and cannot be changed. Mirrors the server.
 */
export const ONBOARDING_REQUIRED_TEMPLATE_IDS: readonly OnboardingTemplateId[] = [
  'clarify',
  'implement',
  'test_review',
  'deliver',
]

const ONBOARDING_ROLE_NAMES_EN: Record<OnboardingTemplateId, string> = {
  clarify: 'Clarify',
  implement: 'Implement',
  test_review: 'TestReview',
  deliver: 'Deliver',
}

/** Canonical Chinese Agent names (the server's template labels). */
export const ONBOARDING_AGENT_NAMES: readonly string[] = ONBOARDING_TEMPLATES.map((t) => t.label)

/** Canonical English Agent names, in the same role order. */
const ONBOARDING_AGENT_NAMES_EN: readonly string[] = ONBOARDING_TEMPLATES.map((t) => ONBOARDING_ROLE_NAMES_EN[t.id])

/** True when the name is a Chinese or English canonical onboarding Agent. */
export function isProtectedOnboardingAgentName(name: string): boolean {
  const trimmed = name.trim()
  return ONBOARDING_AGENT_NAMES.includes(trimmed) || ONBOARDING_AGENT_NAMES_EN.includes(trimmed)
}

/** Default role names shown and saved for the given UI language. */
export function onboardingRoleNames(lang: AppLocale): string[] {
  return ONBOARDING_TEMPLATES.map((t) => (lang === 'en' ? ONBOARDING_ROLE_NAMES_EN[t.id] : t.label))
}

export type OnboardingMode = 'firstInstall' | 'retry'

export type OnboardingStepId = 'prefs' | 'credentials' | 'model' | 'team' | 'summary' | 'done'

type OnboardingStep = {
  id: OnboardingStepId
  labelKey: string
}

/** Same steps in every mode, one topic per page; `done` is the success page after generating. */
export const ONBOARDING_STEPS: OnboardingStep[] = [
  { id: 'prefs', labelKey: 'pages.onboarding.steps.prefs' },
  { id: 'credentials', labelKey: 'pages.onboarding.steps.credentials' },
  { id: 'model', labelKey: 'pages.onboarding.steps.model' },
  { id: 'team', labelKey: 'pages.onboarding.steps.team' },
  { id: 'summary', labelKey: 'pages.onboarding.steps.summary' },
  { id: 'done', labelKey: 'pages.onboarding.steps.done' },
]

export type OnboardingTeamMember = {
  templateId: OnboardingTemplateId
  enabled: boolean
  /** Full Agent name; '' lets the server derive it from the template. */
  name: string
  /** True once the user typed a name, so default refreshes leave it alone. */
  nameEdited: boolean
  /** Optional explicit configuration for this role instead of the chosen team model. */
  modelConfigurationId: string
}

export function freshOnboardingTeam(): OnboardingTeamMember[] {
  return ONBOARDING_TEMPLATES.map((t) => ({
    templateId: t.id,
    enabled: true,
    name: '',
    nameEdited: false,
    modelConfigurationId: '',
  }))
}

/** Names always follow the canonical defaults for the current language. */
export function applyDefaultTeamNames(team: OnboardingTeamMember[], defaults: readonly string[]): void {
  ONBOARDING_TEMPLATES.forEach((t, i) => {
    const m = team.find((x) => x.templateId === t.id)
    if (m) m.name = defaults[i] || ''
  })
}

export type TeamNameIssue = '' | 'required' | 'invalid' | 'duplicate'

/** Per-member name problems for enabled members. */
export function teamNameIssues(team: OnboardingTeamMember[]): Record<OnboardingTemplateId, TeamNameIssue> {
  const out = { clarify: '', implement: '', test_review: '', deliver: '' } as Record<OnboardingTemplateId, TeamNameIssue>
  const counts = new Map<string, number>()
  for (const m of team) {
    if (!m.enabled) continue
    const n = normalizeAgentName(m.name)
    if (n) counts.set(n, (counts.get(n) || 0) + 1)
  }
  for (const m of team) {
    if (!m.enabled) continue
    const n = normalizeAgentName(m.name)
    if (!n) {
      out[m.templateId] = 'required'
      continue
    }
    if (validateAgentName(n)) out[m.templateId] = 'invalid'
    else if ((counts.get(n) || 0) > 1) out[m.templateId] = 'duplicate'
  }
  return out
}

export function teamValid(team: OnboardingTeamMember[]): boolean {
  return Object.values(teamNameIssues(team)).every((v) => !v)
}

export type OnboardingDraft = {
  step: number
  language: AppLocale
  theme: ThemeName
  modelConfigurationId: string
  team: OnboardingTeamMember[]
}
type OnboardingAgentChoice = { templateId: OnboardingTemplateId; name?: string; modelConfigurationId?: string }
type OnboardingBootstrapBody = {
  modelConfigurationId: string
  language: AppLocale
  agents?: OnboardingAgentChoice[]
}

export type OnboardingBootstrapResult = {
  agentIds: string[]
  soloAgentId?: string
  soloLanguageKept?: boolean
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

/** Agent role names used when bootstrapping an empty workspace. */
export function deriveOnboardingAgentNames(lang: AppLocale = 'zh-CN'): string[] {
  return onboardingRoleNames(lang)
}

/**
 * Existing Agents keep automatic first-install prompting closed.
 */
export function needsOnboarding(agents: { name?: string }[]): boolean {
  return agents.length === 0
}

export function shouldAutoOpenOnboarding(agents: { name?: string }[]): boolean {
  if (isOnboardingSuppressed()) return false
  return needsOnboarding(agents)
}

/**
 * @param opts.inheritAppLocale — seed from current app locale
 *   (not browser/OS). firstInstall/retry keep detectSystemLocale().
 */
export function freshOnboardingDraft(opts?: { inheritAppLocale?: boolean }): OnboardingDraft {
  return { step: 0, language: opts?.inheritAppLocale ? locale.value : detectSystemLocale(), theme: theme.value, modelConfigurationId: '', team: freshOnboardingTeam() }
}

/** First-install language defaults to the browser/OS language, not a prior app preference. */
export function detectSystemLocale(): AppLocale {
  if (typeof navigator === 'undefined') return 'zh-CN'
  return (navigator.language || '').toLowerCase().startsWith('zh') ? 'zh-CN' : 'en'
}

export function assembleBootstrapBody(draft: OnboardingDraft): OnboardingBootstrapBody {
  const body: OnboardingBootstrapBody = { modelConfigurationId: draft.modelConfigurationId, language: draft.language }
  const names = onboardingRoleNames(draft.language)
  body.agents = ONBOARDING_TEMPLATES.map((template, index) => {
    const member = draft.team.find((item) => item.templateId === template.id)
    const choice: OnboardingAgentChoice = { templateId: template.id, name: names[index] }
    if (member?.modelConfigurationId) choice.modelConfigurationId = member.modelConfigurationId
    return choice
  })
  return body
}
