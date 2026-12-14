import type { Agent, AgentCapabilities, AgentFile, AgentIcon, MCPServer, ModelBinding } from '@/lib/api/api'
import { validateAgentName, normalizeAgentName } from '@/lib/agent/agentIO'
import { stripSecretKeysFromKV, stripSecretKeysFromRecord } from '@/lib/agent/secretEnvKeys'
import type { AgentLanguage } from '@/lib/shared/types'
import { buildFrontmatter } from '@/lib/shared/frontmatter'
import {
  ACP_BACKENDS,
  normalizeRegions,
  regionSummary,
  switchBackendRegions,
  type BackendId,
} from '@/lib/shared/regionPolicy'

export type WizardBackendId = BackendId
export { ACP_BACKENDS }
/** Wizard step ids. Internal `acp` is shown as Agent via i18n; capability/env steps are not in WIZARD_STEPS. */
export type WizardStepId =
  | 'basics'
  | 'acp'
  | 'env'
  | 'mcp'
  | 'rules'
  | 'skills'
  | 'commands'
  | 'review'

export type WizardKV = { k: string; v: string }

export type WizardMCP = {
  name: string
  transport: 'url' | 'command'
  url: string
  headers: WizardKV[]
  command: string
  args: string
  env: WizardKV[]
}

export type WizardSkill = { name: string; content: string }
export type WizardCommand = { name: string; content: string }

export type WizardSkipped = Partial<Record<WizardStepId, boolean>>

export type WizardDraft = {
  inheritModel?: boolean
  modelBinding?: ModelBinding
  step: number
  name: string
  description: string
  /**
   * Role pack id for POST /agents templateId.
   * Empty / "blank" = generic agent (default rule). Selection never rewrites name (plan g1.4).
   */
  templateId: string
  acpBackend: WizardBackendId
  configRoot: string
  env: WizardKV[]
  mcp: WizardMCP[]
  rulesEdited: boolean
  rulesContent: string
  skills: WizardSkill[]
  commands: WizardCommand[]
  skipped: WizardSkipped
  /** Null keeps the initial-letter mark. Not sent when absent. */
  icon: AgentIcon | null
  language: AgentLanguage
}

type WizardStepDef = {
  id: WizardStepId
  labelKey: string
  skip: boolean
}

/** Basics → coding tool and model (acp) → review. */
export const WIZARD_STEPS: WizardStepDef[] = [
  { id: 'basics', labelKey: 'pages.agentStudio.wizard.steps.basics', skip: false },
  { id: 'acp', labelKey: 'pages.agentStudio.wizard.steps.acp', skip: false },
  { id: 'review', labelKey: 'pages.agentStudio.wizard.steps.review', skip: false },
]

const DEFAULT_CONFIG_ROOT = '/root/.cursor'
const DEFAULT_WORKSPACE_DIR = '/root/workspace'

/** Starting capabilities of a blank Agent: one autonomous run reading every product. */
function blankAgentCapabilities(): AgentCapabilities {
  return { interaction: 'auto', reads: ['*'] }
}

/** First coding tool the build ships; custom manifests may leave out any given tool. */
const INITIAL_BACKEND = (ACP_BACKENDS[0]?.id ?? '') as WizardBackendId

export function freshDraft(language: AgentLanguage = 'zh-CN'): WizardDraft {
  return {
    inheritModel: true,
    step: 0,
    name: '',
    description: '',
    templateId: 'blank',
    acpBackend: INITIAL_BACKEND,
    modelBinding: { kind: 'configuration', configurationId: '' },
    configRoot: configRootFor(INITIAL_BACKEND),
    env: [],
    mcp: [],
    rulesEdited: false,
    rulesContent: '',
    skills: [],
    commands: [],
    skipped: {},
    icon: null,
    language,
  }
}

/** True when a role pack template is selected (not blank). */
export function hasRoleTemplate(draft: WizardDraft): boolean {
  const id = (draft.templateId || 'blank').trim()
  return id !== '' && id !== 'blank'
}

export function configRootFor(backend: WizardBackendId): string {
  return ACP_BACKENDS.find((b) => b.id === backend)?.configRoot || DEFAULT_CONFIG_ROOT
}

export function applyAcpBackend(draft: WizardDraft, id: WizardBackendId): void {
  draft.inheritModel = false
  if (draft.acpBackend !== id) draft.modelBinding = { kind: 'configuration', configurationId: '' }
  draft.acpBackend = id
  draft.configRoot = configRootFor(id)
  draft.env = recToKV(switchBackendRegions(kvToRec(draft.env), id))
}

/** True when switching Backend may remapping path-dependent configs. */
export function hasPathDeps(draft: WizardDraft): boolean {
  return (
    draft.mcp.length > 0 ||
    draft.skills.length > 0 ||
    draft.commands.length > 0 ||
    draft.rulesEdited
  )
}

/**
 * Starter workspace files are read by the Agent, so they are written in the
 * Agent's language rather than the UI's.
 */
const STARTER_TEXT: Record<AgentLanguage, { identity: string; rule: string; skill: string; command: string }> = {
  'zh-CN': {
    identity: '身份',
    rule: '描述该 Agent 的职责与行为。',
    skill: '描述该 Skill 的用途与用法。',
    command: '描述该 Command 的用途与触发方式。',
  },
  en: {
    identity: 'identity',
    rule: "Describe this Agent's responsibilities and behavior.",
    skill: 'Describe what this Skill is for and how to use it.',
    command: 'Describe what this Command does and when to trigger it.',
  },
}

/** Default alwaysApply identity rule; description (if any) becomes the preface. */
export function buildDefaultRule(name: string, description = '', language: AgentLanguage = 'zh-CN'): string {
  const n = name.trim() || 'agent'
  const text = STARTER_TEXT[language]
  const intro = description.trim() ? `${description.trim()}\n\n` : ''
  const fm = buildFrontmatter({ description: `${n} ${text.identity}`, alwaysApply: true }, 'rules')
  return `${fm}\n# ${n}\n\n${intro}${text.rule}`
}

function defaultSkillTemplate(name: string, language: AgentLanguage): string {
  const n = name.trim() || 'skill'
  return `${buildFrontmatter({ name: n, description: '' }, 'skill')}\n# ${n}\n\n${STARTER_TEXT[language].skill}\n`
}

function defaultCommandTemplate(name: string, language: AgentLanguage): string {
  const n = name.trim() || 'command'
  return `# ${n}\n\n${STARTER_TEXT[language].command}\n`
}

export function kvToRec(kvs: WizardKV[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const { k, v } of kvs) {
    if (k.trim()) out[k.trim()] = v
  }
  return out
}

function recToKV(rec: Record<string, string>): WizardKV[] {
  return Object.entries(rec).map(([k, v]) => ({ k, v }))
}

function normalizeWizardRegions(draft: WizardDraft): Record<string, string> {
  const normalized = normalizeRegions(kvToRec(draft.env), draft.acpBackend, 'strict').env
  draft.env = recToKV(normalized)
  return normalized
}

function draftMcpToApi(m: WizardMCP): MCPServer {
  if (m.transport === 'command') {
    return {
      name: m.name.trim(),
      command: m.command.trim(),
      args: m.args
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean),
      env: kvToRec(m.env),
    }
  }
  return {
    name: m.name.trim(),
    url: m.url.trim(),
    headers: kvToRec(m.headers),
  }
}

function collectFiles(draft: WizardDraft): AgentFile[] {
  const files: AgentFile[] = []
  if (hasRoleTemplate(draft)) return files
  const name = draft.name.trim() || 'agent'
  const ruleContent =
    draft.rulesEdited && draft.rulesContent.trim()
      ? draft.rulesContent
      : buildDefaultRule(name, draft.description, draft.language)
  files.push({ path: `rules/${name}.md`, content: ruleContent })

  for (const s of draft.skills) {
    const slug = s.name.trim()
    if (!slug) continue
    files.push({
      path: `skills/${slug}/SKILL.md`,
      content: s.content || defaultSkillTemplate(slug, draft.language),
    })
  }
  for (const c of draft.commands) {
    const slug = c.name.trim()
    if (!slug) continue
    files.push({
      path: `commands/${slug}.md`,
      content: c.content || defaultCommandTemplate(slug, draft.language),
    })
  }
  return files
}

/** Assemble POST /agents payload. Skip Rules still writes default rule.
 * Token-class keys are always stripped from env (write them in Workspace shared Agent config).
 * When templateId is set (not blank), payload includes templateId and omits default identity files
 * so the server can copy the embed pack and its capabilities; blank Agents start with
 * blankAgentCapabilities(). */
export function assembleCreatePayload(draft: WizardDraft): Agent & { templateId?: string } {
  const name = normalizeAgentName(draft.name)
  const envDraft: WizardDraft = {
    ...draft,
    env: stripSecretKeysFromKV(draft.env),
  }
  const env = stripSecretKeysFromRecord(normalizeWizardRegions(envDraft))
  for (const key of ['ACP_BRIDGE_MODEL', 'ACP_BRIDGE_REASONING_EFFORT', 'GRASP_OPENCODE_PROVIDER', 'GRASP_OPENCODE_BASE_URL', 'GRASP_OPENCODE_MODEL_VISION']) delete env[key]
  const useTemplate = hasRoleTemplate(draft)
  const files = collectFiles(draft)
  return {
    name,
    ...(draft.inheritModel !== undefined ? { inheritModel: draft.inheritModel } : {}),
    acpBackend: draft.acpBackend,
    ...(!draft.inheritModel || draft.modelBinding?.configurationId?.trim()
      ? { modelBinding: { kind: 'configuration' as const, configurationId: draft.modelBinding?.configurationId || '', ...(draft.modelBinding?.allConfigurations ? { allConfigurations: true } : draft.modelBinding?.configurationIds ? { configurationIds: [...draft.modelBinding.configurationIds] } : {}) } }
      : {}),
    ...(useTemplate ? { templateId: draft.templateId.trim() } : {}),
    files,
    mcp: draft.mcp.filter((m) => m.name.trim()).map(draftMcpToApi),
    env,
    layout: {
      configRoot: draft.configRoot.trim() || configRootFor(draft.acpBackend),
      workspaceDir: DEFAULT_WORKSPACE_DIR,
    },
    ...(draft.icon ? { icon: { iconId: draft.icon.iconId, color: draft.icon.color } } : {}),
    language: draft.language,
    ...(useTemplate ? {} : { capabilities: blankAgentCapabilities() }),
  }
}

export function validateBasics(draft: WizardDraft, existingNames: string[]): string {
  const code = validateAgentName(draft.name)
  if (code === 'required') return 'required'
  if (code === 'invalid') return 'invalid'
  const normalized = normalizeAgentName(draft.name)
  if (existingNames.includes(normalized)) return 'exists'
  return ''
}

type ReviewChipKind = 'ok' | 'empty' | 'def'

type ReviewSummaryItem = {
  key: string
  kind: ReviewChipKind
  labelKey: string
  detail?: string
}

/** Aliases resolved by the wizard. Ids are the fallback when a name is unknown. */
type WizardReviewNames = {
  model?: string
}

/** Build confirmation-page summary chips aligned to the 3-step wizard. */
export function buildReviewSummary(draft: WizardDraft, names: WizardReviewNames = {}): ReviewSummaryItem[] {
  const normalizedEnv = normalizeRegions(kvToRec(draft.env), draft.acpBackend, 'strict').env
  const region = regionSummary(normalizedEnv, draft.acpBackend, 'strict')
  const name = draft.name.trim() || '—'
  const authConfigured = !!draft.modelBinding?.configurationId
  const apiKeySkipped = !authConfigured

  const templateDetail = hasRoleTemplate(draft) ? draft.templateId.trim() : 'blank'
  const items: ReviewSummaryItem[] = [
    { key: 'name', kind: 'ok', labelKey: 'pages.agentStudio.wizard.review.name', detail: name },
    {
      key: 'icon',
      kind: draft.icon ? 'ok' : 'empty',
      labelKey: draft.icon ? 'pages.agentStudio.wizard.review.icon' : 'pages.agentStudio.wizard.review.iconNone',
      detail: draft.icon ? `${draft.icon.iconId} · ${draft.icon.color}` : undefined,
    },
    {
      key: 'template',
      kind: 'ok',
      labelKey: 'pages.agentStudio.wizard.review.template',
      detail: templateDetail,
    },
    {
      key: 'acp',
      kind: 'ok',
      labelKey: 'pages.agentStudio.wizard.review.acp',
      detail: `${draft.acpBackend} · ${draft.configRoot}`,
    },
    ...(region
      ? [
          {
            key: 'region',
            kind: 'ok' as const,
            labelKey: region.labelKey!,
            detail: region.region,
          },
        ]
      : []),
    {
      key: 'apiKey',
      kind: authConfigured ? 'ok' : 'empty',
      labelKey: 'pages.agentStudio.wizard.review.modelSource_configuration',
      detail: names.model || draft.modelBinding?.configurationId,
    },
  ]
  if (apiKeySkipped && !authConfigured) {
    items.push({
      key: 'authReminder',
      kind: 'def',
      labelKey: 'pages.agentStudio.wizard.review.authReminder',
    })
  }
  return items
}
