import { ref } from 'vue'
import { api } from '@plugins/agent/web/contracts/client'
import { useInstallationContext } from '@plugins/identity/web/contracts/useInstallationContext'
import {
  shouldAutoOpenOnboarding,
  isOnboardingSuppressed,
  type OnboardingMode,
} from './onboardingWizard'

/**
 * First install and retry share one App-level wizard mount.
 */
export const onboardingOpen = ref(false)
export const onboardingMode = ref<OnboardingMode>('firstInstall')

export const firstInstallCompletedAt = ref(0)

export function openRetryOnboarding(): void {
  onboardingMode.value = 'retry'
  onboardingOpen.value = true
}

export function closeFirstInstall(): void {
  onboardingOpen.value = false
}

export function markFirstInstallCompleted(): void {
  firstInstallCompletedAt.value = Date.now()
}

let probe: Promise<void> | null = null
let probeGeneration = 0

/** Probes once per session; later route changes must not re-open the wizard. */
export function probeFirstInstall(): Promise<void> {
  if (!probe) probe = runProbe(probeGeneration)
  return probe
}

export function resetFirstInstallProbe(): void {
  probeGeneration++
  probe = null
  onboardingOpen.value = false
  onboardingMode.value = 'firstInstall'
}

async function runProbe(generation: number): Promise<void> {
  try {
    const installation = await useInstallationContext().ensureLoaded()
    if (generation !== probeGeneration || !installation || isOnboardingSuppressed()) return
    const agents = await api.listAgents()
    if (generation !== probeGeneration) return
    if (shouldAutoOpenOnboarding(agents)) {
      onboardingMode.value = 'firstInstall'
      onboardingOpen.value = true
    }
  } catch { /* Optional first-install prompt stays closed while offline. */ }
}
