import { describe, expect, it } from 'vitest'
import {
  ACP_BACKENDS,
  configurationSites,
  defaultConfigurationSite,
  getRegionPolicy,
  isManagedRegionKey,
  normalizeRegions,
  regionSummary,
  setRegion,
  switchBackendRegions,
} from './regionPolicy'

describe('region policy', () => {
  it('lists product backends including OpenCode and Codex', () => {
    expect(ACP_BACKENDS.map((b) => b.id)).toEqual([
      'cursor',
      'claude_code',
      'codebuddy',
      'trae',
      'opencode',
      'codex',
      'deepseek_harness',
      'kimi_code',
    ])
  })

  it('defines the four canonical mappings and international defaults', () => {
    expect(getRegionPolicy('codebuddy')).toMatchObject({
      regionEnvKey: 'GRASP_CODEBUDDY_REGION',
      defaultRegion: 'public',
    })
    expect(getRegionPolicy('codebuddy')?.options.map((item) => item.id)).toEqual([
      'internal',
      'public',
    ])
    expect(getRegionPolicy('trae')).toMatchObject({
      regionEnvKey: 'GRASP_TRAE_REGION',
      defaultRegion: 'intl',
    })
    expect(getRegionPolicy('trae')?.options.map((item) => item.id)).toEqual(['cn', 'intl'])
    expect(getRegionPolicy('kimi_code')).toMatchObject({
      regionEnvKey: 'GRASP_KIMI_CODE_REGION',
      defaultRegion: 'intl',
    })
    expect(getRegionPolicy('kimi_code')?.options.map((item) => item.id)).toEqual(['cn', 'intl'])
    expect(getRegionPolicy('cursor')).toBeUndefined()
    expect(getRegionPolicy('opencode')).toBeUndefined()
    expect(getRegionPolicy('codex')).toBeUndefined()
  })

  it('switches backend by clearing all managed keys and writing the target default', () => {
    const env = {
      KEEP: 'yes',
      GRASP_CODEBUDDY_REGION: 'internal',
      GRASP_TRAE_REGION: 'cn',
      GRASP_KIMI_CODE_REGION: 'cn',
    }
    expect(switchBackendRegions(env, 'trae')).toEqual({
      KEEP: 'yes',
      GRASP_TRAE_REGION: 'intl',
    })
    expect(switchBackendRegions(env, 'kimi_code')).toEqual({
      KEEP: 'yes',
      GRASP_KIMI_CODE_REGION: 'intl',
    })
    expect(switchBackendRegions(env, 'cursor')).toEqual({ KEEP: 'yes' })
  })

  it('strict mode removes conflicts and replaces missing or unknown values', () => {
    expect(
      normalizeRegions(
        { GRASP_CODEBUDDY_REGION: 'ioa', GRASP_TRAE_REGION: 'cn' },
        'codebuddy',
        'strict',
      ),
    ).toEqual({
      env: { GRASP_CODEBUDDY_REGION: 'public' },
      region: 'public',
      special: false,
    })
  })

  it('preserve-special keeps non-empty CodeBuddy legacy and unknown values', () => {
    for (const value of ['ioa', 'staging', 'private-edge']) {
      expect(
        normalizeRegions({ GRASP_CODEBUDDY_REGION: value }, 'codebuddy', 'preserve-special'),
      ).toEqual({
        env: { GRASP_CODEBUDDY_REGION: value },
        region: value,
        special: true,
      })
    }
    expect(
      normalizeRegions({}, 'codebuddy', 'preserve-special').env.GRASP_CODEBUDDY_REGION,
    ).toBe('public')
  })

  it('active selection overwrites a special value with a canonical site', () => {
    const next = setRegion({ GRASP_CODEBUDDY_REGION: 'ioa' }, 'codebuddy', 'internal')
    expect(regionSummary(next, 'codebuddy', 'preserve-special')).toMatchObject({
      region: 'internal',
      site: 'domestic',
      special: false,
    })
  })

  it('lists model group sites, with iOA only for CodeBuddy', () => {
    expect(configurationSites('codebuddy').map((item) => item.id)).toEqual(['internal', 'public', 'ioa'])
    expect(configurationSites('trae').map((item) => item.id)).toEqual(['cn', 'intl'])
    expect(configurationSites('kimi_code').map((item) => item.id)).toEqual(['cn', 'intl'])
    expect(configurationSites('cursor')).toEqual([])
    expect(defaultConfigurationSite('codebuddy')).toBe('public')
    expect(defaultConfigurationSite('opencode')).toBe('')
    expect(getRegionPolicy('codebuddy')?.options.map((item) => item.id)).not.toContain('ioa')
  })

  it('recognizes managed keys only', () => {
    expect(isManagedRegionKey(' GRASP_TRAE_REGION ')).toBe(true)
    expect(isManagedRegionKey('APPROVING_CODEBUDDY_REGION')).toBe(false)
    expect(isManagedRegionKey('OTHER')).toBe(false)
  })
})
