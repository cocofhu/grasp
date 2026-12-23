// @vitest-environment happy-dom
import { ref } from 'vue'
import { vi } from 'vitest'
import { testInstallationTool } from '@/test/installationTool'
import AuditView from './AuditView.vue'

const installation = ref<{ name: string } | null>(null)
vi.mock('@plugins/identity/web/contracts/useInstallationContext', () => ({
  useInstallationContext: () => ({ installation }),
}))

testInstallationTool('/settings/audit', AuditView, 'InstallationAuditPanel', installation)
