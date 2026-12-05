import { beforeAll, describe, expect, it } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import type { ModelConfiguration } from '@/lib/api/apiTypes'
import { boundModelChoices, configurationCatalog, configuredModelChoices, defaultReasoningEffort } from './configuredModels'

describe('defaultReasoningEffort', () => {
  beforeAll(() => loadAppMessages())

  it('prefers the tool\'s listed default, then max, then the last level', () => {
    expect(defaultReasoningEffort(['low', 'medium', 'max'], 'medium')).toBe('medium')
    expect(defaultReasoningEffort(['low', 'medium', 'max'], 'xhigh')).toBe('max')
    expect(defaultReasoningEffort(['low', 'high'])).toBe('high')
    expect(defaultReasoningEffort([])).toBe('')
  })
})

describe('configuredModelChoices', () => {
  it('offers Cursor its catalog levels, default level and Fast per model', () => {
    const choices = configuredModelChoices({
      backend: 'cursor', catalogReady: true,
      binding: { kind: 'platform', credentialId: 'cursor-key', modelId: 'gpt-5.5', auxiliaryModelIds: ['composer-2.5'] },
      cliModels: [
        { id: 'gpt-5.5', name: 'GPT-5.5', vendor: 'openai', efforts: ['none', 'low', 'medium', 'high', 'xhigh'], defaultEffort: 'medium', serviceTiers: ['fast'] },
        { id: 'composer-2.5', name: 'Composer 2.5', vendor: 'cursor', serviceTiers: ['fast'] },
      ],
    })
    expect(choices.map(({ id, efforts, defaultEffort, serviceTiers }) => ({ id, efforts, defaultEffort, serviceTiers }))).toEqual([
      { id: 'gpt-5.5', efforts: ['none', 'low', 'medium', 'high', 'xhigh'], defaultEffort: 'medium', serviceTiers: ['fast'] },
      { id: 'composer-2.5', efforts: [], defaultEffort: undefined, serviceTiers: ['fast'] },
    ])
  })

  it('uses Fast capabilities from the selected platform or API route', () => {
    const input = {
      backend: 'codex', catalogReady: true,
      cliModels: [{ id: 'gpt-6.2-sol', name: 'GPT-6.2 Sol', vendor: 'openai', serviceTiers: ['fast'] }],
    }
    const platform = configuredModelChoices({ ...input, binding: { kind: 'platform', credentialId: 'codex-login', modelId: 'gpt-6.2-sol', auxiliaryModelIds: ['gpt-future'] } })
    expect(platform.map(model => model.serviceTiers)).toEqual([['fast'], undefined])
    const connection = configuredModelChoices({ ...input, binding: { kind: 'connection', connectionId: 'api', modelId: 'gpt-6.2-sol' } })
    expect(connection[0]?.serviceTiers).toBeUndefined()
    const api = configuredModelChoices({
      ...input, binding: { kind: 'connection', connectionId: 'api', modelId: 'gpt-6.2-sol', auxiliaryModelIds: ['custom', 'constructor'] },
      connectionModels: [{ id: 'gpt-6.2-sol' }, { id: 'custom' }, { id: 'constructor' }],
      connectionModelServiceTiers: { 'gpt-6.2-sol': ['fast'] },
    })
    expect(api.map(model => model.serviceTiers)).toEqual([['fast'], undefined, undefined])
    const otherTool = configuredModelChoices({ ...input, backend: 'claude_code', binding: { kind: 'platform', credentialId: 'claude-login', modelId: 'gpt-6.2-sol' } })
    expect(otherTool[0]?.serviceTiers).toBeUndefined()
  })

  it('uses real model names instead of the configuration name while preserving upstream IDs', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'kimi-account', modelId: 'kimi-k3.1-pro', auxiliaryModelIds: ['kimi-k2.5', 'kimi-k3.1-pro'] },
      configurationName: 'TokenHub',
      backend: 'opencode',
      connectionModels: [{ id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro' }, { id: 'kimi-k2.5', name: 'Kimi K2.5' }],
      providerId: 'moonshot',
      catalogReady: true,
    })
    expect(choices.map(({ id, name, hint, vendor, backend, unavailable }) => ({ id, name, hint, vendor, backend, unavailable }))).toEqual([
      { id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro', hint: 'kimi-k3.1-pro', vendor: 'kimi', backend: false, unavailable: false },
      { id: 'kimi-k2.5', name: 'Kimi K2.5', hint: 'kimi-k2.5', vendor: 'kimi', backend: false, unavailable: false },
    ])
    expect(JSON.stringify(choices)).not.toContain('TokenHub')
  })

  it('uses a saved name for an automatic platform primary without changing its empty ID', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'platform', credentialId: 'cursor-key', auxiliaryModelIds: ['grok-4.7'] },
      configurationName: 'Cursor daily',
      backend: 'cursor',
      cliModels: [{ id: 'grok-4.7', name: 'Grok 4.7', vendor: 'xai' }],
      catalogReady: true,
    })
    expect(choices[0]).toMatchObject({ id: '', name: 'Cursor daily', vendor: 'cursor', backend: true, unavailable: false })
    expect(choices[1]).toMatchObject({ id: 'grok-4.7', name: 'Grok 4.7', vendor: 'xai', backend: false })
  })

  it('identifies each configured model brand through an aggregator without using the configuration name', () => {
    const ids = ['kimi-k3.1-pro', 'GPT-5.5', 'glm-5.1', 'hy3-pro', 'ep-private-deployment'] as const
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'tokenhub-account', modelId: ids[0], auxiliaryModelIds: ids.slice(1) },
      configurationName: 'Kimi',
      backend: 'deepseek_harness',
      providerId: 'tokenhub',
      connectionModels: [
        { id: ids[0]!, name: 'Kimi K3.1 Pro' },
        { id: ids[1]!, name: 'GPT 5.5' },
        { id: ids[2]!, name: 'GLM 5.1' },
        { id: ids[3]!, name: 'HY 3 Pro' },
        { id: ids[4]!, name: 'Kimi Private Deployment' },
      ],
      catalogReady: true,
    })
    expect(choices.map(({ id, vendor, backend }) => ({ id, vendor, backend }))).toEqual([
      { id: ids[0], vendor: 'kimi', backend: false },
      { id: ids[1], vendor: 'openai', backend: false },
      { id: ids[2], vendor: 'zhipu', backend: false },
      { id: ids[3], vendor: 'hunyuan', backend: false },
      { id: ids[4], vendor: 'kimi', backend: false },
    ])
    expect(choices[0]).toMatchObject({ name: 'Kimi K3.1 Pro', hint: ids[0], unavailable: false })
    expect(choices[4]).toMatchObject({ name: 'Kimi Private Deployment', hint: ids[4] })
  })

  it('uses a known model brand before a conflicting catalog vendor and configuration alias', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'platform', credentialId: 'codex-key', modelId: 'kimi-k3.1-pro' },
      configurationName: 'GPT team alias',
      backend: 'codex',
      cliModels: [{ id: 'kimi-k3.1-pro', name: 'GPT model alias', vendor: 'openai' }],
      catalogReady: true,
    })
    expect(choices[0]).toMatchObject({ id: 'kimi-k3.1-pro', name: 'GPT model alias', vendor: 'kimi', backend: false })
  })

  it('keeps the coding-tool fallback for an unknown model without a model vendor', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'private-account', modelId: 'private/internal-model' },
      backend: 'deepseek_harness',
      connectionModels: [{ id: 'private/internal-model', name: 'Internal model' }],
      catalogReady: true,
    })
    expect(choices[0]).toMatchObject({ id: 'private/internal-model', vendor: 'deepseek_harness', backend: true, unavailable: false })
  })

  it.each([undefined, '  '])('uses the catalog name when the configuration name is %s', (configurationName) => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'kimi-account', modelId: 'kimi-k3.1-pro' },
      configurationName,
      backend: 'opencode',
      connectionModels: [{ id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro' }],
      catalogReady: true,
    })
    expect(choices[0]).toMatchObject({ id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro', hint: 'kimi-k3.1-pro', unavailable: false })
  })

  it.each([false, true])('keeps availability tied to the catalog when a named primary is missing (catalog ready: %s)', (catalogReady) => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'kimi-account', modelId: 'kimi-k3.1-pro' },
      configurationName: 'Kimi',
      backend: 'opencode',
      connectionModels: [],
      catalogReady,
    })
    expect(choices[0]).toMatchObject({ id: 'kimi-k3.1-pro', name: 'kimi-k3.1-pro', hint: 'kimi-k3.1-pro', unavailable: catalogReady })
  })

  it('offers only the Codex effort levels advertised for each configured model', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'platform', credentialId: 'codex-key', modelId: 'codex-main', auxiliaryModelIds: ['codex-fast'] },
      configurationName: 'Codex', backend: 'codex', catalogReady: true,
      cliModels: [
        { id: 'codex-main', name: 'Main', vendor: 'openai', efforts: ['low', 'high', 'high'] },
        { id: 'codex-fast', name: 'Fast', vendor: 'openai', efforts: ['minimal', 'medium'] },
      ],
    })
    expect(choices[0]).toMatchObject({ name: 'Main', id: 'codex-main', vendor: 'openai', backend: false, efforts: ['low', 'high'] })
    expect(choices[1]).toMatchObject({ name: 'Fast', id: 'codex-fast', efforts: ['minimal', 'medium'] })
    expect(choices[0]?.efforts).not.toContain('ultra')
  })

  it('offers connection-declared levels for a single model without adding model alternatives', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'deepseek-account', modelId: 'deepseek-pro' },
      configurationName: 'DeepSeek', backend: 'deepseek_harness', catalogReady: true,
      connectionModels: [{ id: 'deepseek-pro', reasoningEfforts: [' low ', 'high', 'high'] }],
    })
    expect(choices).toHaveLength(1)
    expect(choices[0]).toMatchObject({ name: 'deepseek-pro', id: 'deepseek-pro', efforts: ['low', 'high'] })
  })

  it('offers Kimi Code effort levels from the CLI catalog for each supported model', () => {
    const ids = ['k3.1-pro', 'k3.1-pro-highspeed', 'k3', 'k3-256k', 'kimi-for-coding', 'kimi-for-coding-highspeed']
    const choices = configuredModelChoices({
      binding: { kind: 'platform', credentialId: 'kimi-key', modelId: ids[0], auxiliaryModelIds: ids.slice(1) },
      backend: 'kimi_code', catalogReady: true,
      cliModels: ids.map((id, index) => ({ id, name: id, vendor: 'kimi', efforts: index < 5 ? ['low', 'high', 'max'] : undefined })),
    })
    expect(choices.map(choice => ({ id: choice.id, efforts: choice.efforts }))).toEqual([
      { id: 'k3.1-pro', efforts: ['low', 'high', 'max'] },
      { id: 'k3.1-pro-highspeed', efforts: ['low', 'high', 'max'] },
      { id: 'k3', efforts: ['low', 'high', 'max'] },
      { id: 'k3-256k', efforts: ['low', 'high', 'max'] },
      { id: 'kimi-for-coding', efforts: ['low', 'high', 'max'] },
      { id: 'kimi-for-coding-highspeed', efforts: [] },
    ])
  })

  it('keeps exact saved K3 aliases selectable without changing their upstream IDs', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'platform', credentialId: 'kimi-key', modelId: 'kimi-k3.1-pro', auxiliaryModelIds: ['kimi-k3.1-pro-highspeed', 'kimi-k3', 'kimi-k2.7-code'] },
      backend: 'kimi_code', catalogReady: true,
      cliModels: [
        { id: 'k3.1-pro', name: 'Kimi K3.1 Pro', vendor: 'kimi', aliases: ['kimi-k3.1-pro'], efforts: ['low', 'high', 'max'] },
        { id: 'k3.1-pro-highspeed', name: 'Kimi K3.1 Pro Highspeed', vendor: 'kimi', aliases: ['kimi-k3.1-pro-highspeed'], efforts: ['low', 'high', 'max'] },
        { id: 'k3', name: 'Kimi K3', vendor: 'kimi', aliases: ['kimi-k3'], efforts: ['low', 'high', 'max'] },
      ],
    })
    expect(choices).toMatchObject([
      { id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro', unavailable: false, efforts: ['low', 'high', 'max'] },
      { id: 'kimi-k3.1-pro-highspeed', name: 'Kimi K3.1 Pro Highspeed', unavailable: false, efforts: ['low', 'high', 'max'] },
      { id: 'kimi-k3', name: 'Kimi K3', unavailable: false, efforts: ['low', 'high', 'max'] },
      { id: 'kimi-k2.7-code', unavailable: true, efforts: [] },
    ])
  })

  it('keeps automatic Kimi Code without efforts and ignores connection metadata for unknown models', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'platform', credentialId: 'kimi-key', auxiliaryModelIds: ['k3', 'k3-unknown'] },
      backend: 'kimi_code', catalogReady: true,
      cliModels: [{ id: 'k3', name: 'Kimi K3', vendor: 'kimi', efforts: ['low', 'high', 'max'] }],
      connectionModels: [
        { id: 'k3', reasoningEfforts: ['ultra'], capabilities: { reasoning: false } },
        { id: 'k3-unknown', reasoningEfforts: ['low', 'high', 'max'] },
      ],
    })
    expect(choices[0]).toMatchObject({ id: '', backend: true })
    expect(choices[0]?.efforts || []).toEqual([])
    expect(choices[1]?.efforts).toEqual(['low', 'high', 'max'])
    expect(choices[2]?.efforts).toEqual([])
  })

  it('offers the OpenCode catalog for Gemini 4 Argon and hides a custom locked level', () => {
    const open = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'google-account', modelId: 'gemini-4-argon' },
      backend: 'opencode', providerId: 'google', catalogReady: true,
    })
    expect(open[0]?.efforts).toEqual(['low', 'medium', 'high'])
    const locked = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'google-account', modelId: 'gemini-4-argon', toolSettings: { modelEfforts: { 'gemini-4-argon': 'turbo' } } },
      backend: 'opencode', providerId: 'google', catalogReady: true,
    })
    expect(locked[0]?.efforts).toEqual([])
  })

  it.each(['opencode', 'cursor'])('does not offer effort controls for an unsupported %s adapter', (backend) => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'account', modelId: 'model' },
      backend, catalogReady: true,
      connectionModels: [{ id: 'model', reasoningEfforts: ['low', 'high'] }],
    })
    expect(choices[0]?.efforts).toEqual([])
  })

  it('does not expose declared levels when the model explicitly disables reasoning', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'account', modelId: 'model' },
      backend: 'codex', catalogReady: true,
      connectionModels: [{ id: 'model', reasoningEfforts: ['low', 'high'], capabilities: { reasoning: false } }],
    })
    expect(choices[0]?.efforts).toEqual([])
  })

  it('keeps an old single model as the only choice', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'c', modelId: 'vendor/main' },
      backend: 'opencode',
      connectionModels: [{ id: 'vendor/main', name: 'Main' }, { id: 'vendor/other' }],
      providerId: 'deepseek',
      catalogReady: true,
    })
    expect(choices.map((choice) => choice.id)).toEqual(['vendor/main'])
    expect(choices[0]).toMatchObject({ name: 'Main', vendor: 'deepseek', backend: false, unavailable: false })
  })

  it('lists automatic first and does not invent a role label', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'platform', credentialId: 'key', auxiliaryModelIds: ['grok-4.7'] },
      backend: 'cursor',
      cliModels: [{ id: 'grok-4.7', name: 'Grok 4.7', vendor: 'xai' }, { id: 'composer-2.5', name: 'Composer', vendor: 'cursor' }],
      catalogReady: true,
    })
    expect(choices.map((choice) => choice.id)).toEqual(['', 'grok-4.7'])
    expect(choices[0]).toMatchObject({ name: '自动', vendor: 'cursor', backend: true, unavailable: false })
    expect(choices[1]).toMatchObject({ name: 'Grok 4.7', vendor: 'xai' })
    expect(JSON.stringify(choices)).not.toContain('主模型')
    expect(JSON.stringify(choices)).not.toContain('辅助模型')
  })

  it('marks a saved model missing from the catalog as unavailable', () => {
    const choices = configuredModelChoices({
      binding: { kind: 'connection', connectionId: 'c', modelId: 'primary', auxiliaryModelIds: ['gone'] },
      backend: 'opencode',
      connectionModels: [{ id: 'primary', name: 'Primary' }],
      providerId: 'openai',
      catalogReady: true,
    })
    expect(choices[1]).toMatchObject({ id: 'gone', unavailable: true })
  })
})

describe('boundModelChoices site catalogs', () => {
  const iOA: ModelConfiguration = { id: 'ioa', name: 'CodeBuddy iOA', backend: 'codebuddy', binding: { kind: 'platform', credentialId: 'k', modelId: 'claude-sonnet-5', toolSettings: { site: 'ioa' } }, state: 'active', revision: 1 }
  const legacy: ModelConfiguration = { id: 'old', name: 'Old', backend: 'codebuddy', binding: { kind: 'platform', credentialId: 'k', modelId: 'deepseek-v4.1-flash' }, state: 'active', revision: 1 }

  it('reads a platform group from its site list and an unsited group from the tool list', () => {
    const choices = boundModelChoices({
      binding: { kind: 'configuration', configurationId: 'ioa', configurationIds: ['ioa', 'old'] },
      configurations: [iOA, legacy],
      connections: [],
      cliModels: {
        'codebuddy@ioa': [{ id: 'claude-sonnet-5', name: 'Claude Sonnet 5', vendor: 'anthropic' }],
        codebuddy: [{ id: 'deepseek-v4.1-flash', name: 'DeepSeek V4.1 Flash', vendor: 'deepseek' }],
      },
      cliReady: true,
    })
    expect(choices.map(choice => [choice.modelId, choice.name, choice.unavailable])).toEqual([
      ['claude-sonnet-5', 'Claude Sonnet 5', false],
      ['deepseek-v4.1-flash', 'DeepSeek V4.1 Flash', false],
    ])
  })

  it('keys catalogs by tool and site', () => {
    expect(configurationCatalog(iOA)).toEqual({ key: 'codebuddy@ioa', backend: 'codebuddy', site: 'ioa' })
    expect(configurationCatalog(legacy)).toEqual({ key: 'codebuddy', backend: 'codebuddy', site: '' })
  })
})
