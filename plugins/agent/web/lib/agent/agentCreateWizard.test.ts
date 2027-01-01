import { describe, expect, it } from 'vitest'
import { assembleCreatePayload, applyAcpBackend, buildReviewSummary, configRootFor, freshDraft, hasPathDeps, validateBasics, WIZARD_STEPS, ACP_BACKENDS } from './agentCreateWizard'
describe('Agent creation data contract', () => {
 it('has one combined tool and named-model step and no Git step', () => {
  expect(WIZARD_STEPS.map(step => [step.id, step.skip])).toEqual([['basics', false], ['acp', false], ['review', false]])
  expect(freshDraft()).toMatchObject({ acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: '' } })
  expect(freshDraft()).not.toHaveProperty('gitBindings')
 })
 it('seeds each new draft once and keeps cache opt-outs across tool changes', () => {
  const draft = freshDraft()
  expect(assembleCreatePayload(draft).env).toEqual({
   GOCACHE: '/root/.cache/go-build',
   GOMODCACHE: '/root/go/pkg/mod',
   PIP_CACHE_DIR: '/root/.cache/pip',
   UV_CACHE_DIR: '/root/.cache/uv',
   PNPM_CONFIG_STORE_DIR: '/root/.cache/pnpm/store',
  })
  draft.env.splice(0, draft.env.length, { k: 'FEATURE', v: 'on' })
  applyAcpBackend(draft, 'codebuddy')
  expect(assembleCreatePayload(draft).env).toEqual({ FEATURE: 'on', GRASP_CODEBUDDY_REGION: 'public' })
  expect(freshDraft().env).toHaveLength(5)
 })
 it.each(ACP_BACKENDS)('changes to $id with a matching layout and an empty explicit model selection', backend => {
  const d = freshDraft(); d.modelBinding = { kind: 'configuration', configurationId: 'cfg' }
  if (backend.id !== 'cursor') applyAcpBackend(d, backend.id)
  expect(d.configRoot).toBe(configRootFor(backend.id))
  expect(d.modelBinding?.configurationId).toBe(backend.id === 'cursor' ? 'cfg' : '')
 })
 it('does not clear a selection on reselection and detects path-dependent edits', () => {
  const d = freshDraft(); d.modelBinding = { kind: 'configuration', configurationId: 'cfg' }
  applyAcpBackend(d, 'cursor'); expect(d.modelBinding?.configurationId).toBe('cfg')
  expect(hasPathDeps(d)).toBe(false); d.skills.push({name: 'demo', content: ''}); expect(hasPathDeps(d)).toBe(true)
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
  expect(p.files?.map(f => f.path)).toEqual(['AGENTS.md', 'skills/git/SKILL.md', 'commands/ship.md'])
  expect(p.files?.[0].content).toBe(d.description)
 })
 it('omits empty instructions and writes English skill and command templates', () => {
  const d = freshDraft(); d.name = 'reviewer'
  d.skills = [{ name: 'git', content: '' }]
  d.commands = [{ name: 'ship', content: '' }]
  const files = assembleCreatePayload(d).files ?? []
  expect(files[0].content).toContain('description: "Use when the user asks for the git skill."')
  expect(files.map(f => f.content).join('\n')).not.toMatch(/\p{Script=Han}/u)
  expect(files.map(f => f.path)).toEqual(['skills/git/SKILL.md', 'commands/ship.md'])
 })
 it('serializes only a named model, excluding derived model and auth env and any Git authorization', () => {
  const d = freshDraft(); d.name = 'configured'; d.modelBinding = { kind: 'configuration', configurationId: 'cfg', allConfigurations: true }
  d.env = [{ k: 'GITHUB_TOKEN', v: 'secret' }, { k: 'OPENAI_API_KEY', v: 'secret' }, { k: 'ACP_BRIDGE_MODEL', v: 'derived' }, { k: 'FEATURE', v: 'on' }]
  const p = assembleCreatePayload(d)
  expect(p.modelBinding).toEqual(d.modelBinding); expect(p).not.toHaveProperty('gitBindings'); expect(p).not.toHaveProperty('inheritGit')
  expect(p.env).toEqual({ FEATURE: 'on' }); expect(JSON.stringify(p)).not.toContain('secret')
 })
 it('omits empty references and sends only explicit configurations', () => {
  const d = freshDraft(); d.name = 'local'
  expect(assembleCreatePayload(d)).toMatchObject({ acpBackend: 'cursor' })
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
 it('preserves the user’s instructions verbatim and supplies no language preference', () => {
  const draft=freshDraft()
  draft.name='reviewer'
  draft.description='请优先审查数据一致性。'
  const payload=assembleCreatePayload(draft)
  expect(payload.files?.[0].content).toBe(draft.description)
  expect(payload).not.toHaveProperty('language')
 })
})
