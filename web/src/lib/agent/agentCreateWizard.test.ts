import { describe, expect, it } from 'vitest'
import { assembleCreatePayload, applyAcpBackend, buildDefaultRule, buildReviewSummary, configRootFor, freshDraft, hasPathDeps, validateBasics, WIZARD_STEPS, ACP_BACKENDS } from './agentCreateWizard'
import { parseFrontmatter } from '@/lib/shared/frontmatter'
describe('Agent creation data contract', () => {
 it('has one combined tool and named-model step and no Git step', () => {
  expect(WIZARD_STEPS.map(step => [step.id, step.skip])).toEqual([['basics', false], ['acp', false], ['review', false]])
  expect(freshDraft()).toMatchObject({ inheritModel: true, acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: '' } })
  expect(freshDraft()).not.toHaveProperty('gitBindings')
 })
 it.each(ACP_BACKENDS)('changes to $id with a matching layout and an empty explicit model selection', backend => {
  const d = freshDraft(); d.modelBinding = { kind: 'configuration', configurationId: 'cfg' }
  if (backend.id !== 'cursor') applyAcpBackend(d, backend.id)
  expect(d.configRoot).toBe(configRootFor(backend.id))
  expect(d.modelBinding?.configurationId).toBe(backend.id === 'cursor' ? 'cfg' : '')
 })
 it('does not clear a selection on reselection and detects path-dependent edits', () => {
  const d = freshDraft(); d.modelBinding = { kind: 'configuration', configurationId: 'cfg' }
  applyAcpBackend(d, 'cursor'); expect(d.modelBinding?.configurationId).toBe('cfg'); expect(d.inheritModel).toBe(false)
  expect(hasPathDeps(d)).toBe(false); d.rulesEdited = true; expect(hasPathDeps(d)).toBe(true)
 })
 it('validates names and compares normalized duplicates', () => {
  const d = freshDraft(); expect(validateBasics(d, [])).toBe('required')
  d.name = 'bad name'; expect(validateBasics(d, [])).toBe('invalid')
  d.name = 'team'; expect(validateBasics(d, ['team'])).toBe('exists')
  expect(validateBasics(d, [])).toBe('')
 })
 it('writes identity, skills and commands while retaining their contents', () => {
  const d = freshDraft(); d.name = 'reviewer'; d.description = 'Review PRs'
  d.skills = [{ name: 'git', content: '# skill' }, { name: '', content: '' }]
  d.commands = [{ name: 'ship', content: '' }]
  const p = assembleCreatePayload(d)
  expect(p.files?.map(f => f.path)).toEqual(['rules/reviewer.md', 'skills/git/SKILL.md', 'commands/ship.md'])
  expect(p.files?.[0].content).toContain('Review PRs')
  expect(buildDefaultRule('reviewer')).toContain('alwaysApply: true')
  d.rulesEdited = true; d.rulesContent = '# custom'; expect(assembleCreatePayload(d).files?.[0].content).toBe('# custom')
 })
 it('writes starter files in the Agent language, not the UI language', () => {
  const d = freshDraft('en'); d.name = 'reviewer'
  d.skills = [{ name: 'git', content: '' }]
  d.commands = [{ name: 'ship', content: '' }]
  const files = assembleCreatePayload(d).files ?? []
  expect(files.map(f => f.content).join('\n')).not.toMatch(/\p{Script=Han}/u)
  expect(files[0].content).toContain('description: "reviewer identity"')
  expect(files[1].content).toContain('name: "git"\ndescription: ""\n---\n\n# git')
  expect(buildDefaultRule('reviewer')).toContain('reviewer 身份')
 })
 it('quotes Agent names that are not plain YAML scalars', () => {
  for (const name of ['API: 助手', '@bot', '"引号"']) {
   const { fm, body } = parseFrontmatter(buildDefaultRule(name))
   expect(fm).toEqual({ description: `${name} 身份`, alwaysApply: true })
   expect(body.startsWith(`\n# ${name}\n`)).toBe(true)
  }
 })
 it('uses role packs without synthesizing identity files or capabilities', () => {
  const d = freshDraft(); d.name = 'planner'; d.templateId = '需求澄清工程师'
  const p = assembleCreatePayload(d); expect(p.templateId).toBe('需求澄清工程师'); expect(p.files).toEqual([]); expect(p).not.toHaveProperty('capabilities')
 })
 it('serializes only a named model, excluding derived model and auth env and any Git authorization', () => {
  const d = freshDraft(); d.name = 'configured'; d.modelBinding = { kind: 'configuration', configurationId: 'cfg', allConfigurations: true }
  d.env = [{ k: 'GITHUB_TOKEN', v: 'secret' }, { k: 'OPENAI_API_KEY', v: 'secret' }, { k: 'ACP_BRIDGE_MODEL', v: 'derived' }, { k: 'FEATURE', v: 'on' }]
  const p = assembleCreatePayload(d)
  expect(p.modelBinding).toEqual(d.modelBinding); expect(p).not.toHaveProperty('gitBindings'); expect(p).not.toHaveProperty('inheritGit')
  expect(p.env).toEqual({ FEATURE: 'on' }); expect(JSON.stringify(p)).not.toContain('secret')
 })
 it('inherits the default model without submitting an invalid empty local reference', () => {
  const d = freshDraft(); d.name = 'inherited'; d.inheritModel = true
  expect(assembleCreatePayload(d)).toMatchObject({ inheritModel: true, acpBackend: 'cursor' })
  expect(assembleCreatePayload(d)).not.toHaveProperty('modelBinding')
  d.modelBinding = { kind: 'configuration', configurationId: 'local-model' }
  expect(assembleCreatePayload(d).modelBinding).toEqual(d.modelBinding)
  expect(d.modelBinding.configurationId).toBe('local-model')
 })
 it('maps both MCP transports and ignores unnamed records', () => {
  const d = freshDraft(); d.mcp = [{ name: 'stdio', transport: 'command', url: '', headers: [], command: 'npx', args: '-y\npkg', env: [{ k: 'CUSTOM', v: 'yes' }] }, { name: 'http', transport: 'url', url: 'https://mcp.example', headers: [{ k: 'X-Tag', v: 'team' }], command: '', args: '', env: [] }]
  expect(assembleCreatePayload(d).mcp).toEqual([{ name: 'stdio', command: 'npx', args: ['-y', 'pkg'], env: { CUSTOM: 'yes' } }, { name: 'http', url: 'https://mcp.example', headers: { 'X-Tag': 'team' } }])
 })
 it('normalizes only the selected tool region and reviews configured aliases', () => {
  const d = freshDraft(); applyAcpBackend(d, 'codebuddy'); d.modelBinding = { kind: 'configuration', configurationId: 'cfg' }
  const summary = buildReviewSummary(d, { model: 'Team model' })
  expect(summary.find(row => row.key === 'apiKey')?.detail).toBe('Team model')
  expect(summary.some(row => row.key === 'git')).toBe(false)
  expect(summary.find(row => row.key === 'icon')?.labelKey).toBe('pages.agentStudio.wizard.review.iconNone')
  d.icon = { iconId: 'flask', color: 'purple' }
  const withIcon = buildReviewSummary(d)
  expect(withIcon.find(row => row.key === 'icon')).toMatchObject({ kind: 'ok', detail: 'flask · purple' })
  expect(assembleCreatePayload(d).icon).toEqual({ iconId: 'flask', color: 'purple' })
  d.icon = null
  expect(assembleCreatePayload(d)).not.toHaveProperty('icon')
  d.env.push({ k: 'FEATURE', v: 'on' }, { k: '', v: '' })
 })
 it('creates the Agent in the chosen language, Chinese unless the wizard says otherwise', () => {
  expect(freshDraft().language).toBe('zh-CN')
  const d = freshDraft('en'); d.name = 'writer'
  expect(assembleCreatePayload(d).language).toBe('en')
  d.language = 'zh-CN'
  expect(assembleCreatePayload(d).language).toBe('zh-CN')
 })
})
