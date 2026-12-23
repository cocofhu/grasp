// @vitest-environment happy-dom
import { ref } from 'vue'
import { vi } from 'vitest'
import { testInstallationTool } from '@/test/installationTool'
import CredentialsView from './CredentialsView.vue'

const installation = ref<{ name: string } | null>(null)
vi.mock('@plugins/identity/web/contracts/useInstallationContext', () => ({
  useInstallationContext: () => ({ installation }),
}))

testInstallationTool('/settings/credentials', CredentialsView, 'InstallationCredentialsPanel', installation)
