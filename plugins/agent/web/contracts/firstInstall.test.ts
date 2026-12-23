// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@plugins/agent/web/contracts/client', () => ({
  api: {
    listAgents: vi.fn(),
  },
}))
vi.mock('@plugins/identity/web/contracts/client', () => ({
  api: {
    getInstallation: vi.fn(),
  },
}))

vi.mock('@plugins/identity/web/contracts/useInstallationContext', () => ({ useInstallationContext: () => ({ ensureLoaded: () => import('@plugins/identity/web/contracts/client').then(({ api }) => api.getInstallation()) }) }))

import { api as agentApi } from '@plugins/agent/web/contracts/client'
import { api as identityApi } from '@plugins/identity/web/contracts/client'
import { suppressOnboarding } from './onboardingWizard'
import {
  closeFirstInstall,
  firstInstallCompletedAt,
  onboardingMode,
  onboardingOpen,
  markFirstInstallCompleted,
  openRetryOnboarding,
  probeFirstInstall,
  resetFirstInstallProbe,
} from './firstInstall'

const mocked = {
  getInstallation: vi.mocked(identityApi.getInstallation),
  listAgents: vi.mocked(agentApi.listAgents),
}

function stubEmptyInstallation() {
  mocked.getInstallation.mockResolvedValue({ name: 'Workspace', description: '', variables: [] } as never)
  mocked.listAgents.mockResolvedValue([] as never)
}

describe('firstInstall', () => {
  beforeEach(() => {
    localStorage.clear()
    vi.clearAllMocks()
    resetFirstInstallProbe()
  })

  it('opens on entry when the workspace is still empty', async () => {
    stubEmptyInstallation()
    await probeFirstInstall()
    expect(onboardingOpen.value).toBe(true)
  })

  it('ignores a previous account probe that completes after reset', async () => {
    stubEmptyInstallation()
    let release!: (value: never[]) => void
    mocked.listAgents.mockReturnValueOnce(new Promise((resolve) => { release = resolve }))
    const oldProbe = probeFirstInstall()
    await vi.waitFor(() => expect(mocked.listAgents).toHaveBeenCalled())
    resetFirstInstallProbe()
    release([])
    await oldProbe
    expect(onboardingOpen.value).toBe(false)
  })

  it('stays closed while suppressed and never calls the API', async () => {
    stubEmptyInstallation()
    suppressOnboarding()
    await probeFirstInstall()
    expect(onboardingOpen.value).toBe(false)
    expect(mocked.listAgents).not.toHaveBeenCalled()
  })

  it('does not reopen setup for an existing workspace', async () => {
    stubEmptyInstallation()
    mocked.listAgents.mockResolvedValue([{ name: 'Coder' }] as never)
    await probeFirstInstall()
    expect(onboardingOpen.value).toBe(false)
  })

  it('probes once per session so route changes do not reopen it', async () => {
    stubEmptyInstallation()
    await probeFirstInstall()
    closeFirstInstall()
    await probeFirstInstall()
    expect(onboardingOpen.value).toBe(false)
    expect(mocked.getInstallation).toHaveBeenCalledTimes(1)
  })

  it('stays closed when listing agents fails', async () => {
    stubEmptyInstallation()
    mocked.listAgents.mockRejectedValue(new Error('network'))
    await expect(probeFirstInstall()).resolves.toBeUndefined()
    expect(onboardingOpen.value).toBe(false)
  })

  it('stays silent when the workspace cannot be loaded', async () => {
    mocked.getInstallation.mockRejectedValue(new Error('404'))
    mocked.listAgents.mockResolvedValue([] as never)
    await expect(probeFirstInstall()).resolves.toBeUndefined()
    expect(onboardingOpen.value).toBe(false)
  })

  it('open/close and completion signal are manual controls', () => {
    openRetryOnboarding()
    expect(onboardingOpen.value).toBe(true)
    expect(onboardingMode.value).toBe('retry')
    closeFirstInstall()

    const before = firstInstallCompletedAt.value
    markFirstInstallCompleted()
    expect(firstInstallCompletedAt.value).toBeGreaterThanOrEqual(before)
    expect(firstInstallCompletedAt.value).toBeGreaterThan(0)
  })

})
