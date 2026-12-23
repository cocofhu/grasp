<script setup lang="ts">
import { useInstallationContext } from '../contracts/useInstallationContext'
import InstallationPage from '@/components/ui/InstallationPage.vue'
import InstallationAuditPanel from '../components/audit/InstallationAuditPanel.vue'

const { installation } = useInstallationContext()
</script>

<template>
  <InstallationPage title-key="nav.audit" class="mx-auto w-full max-w-[1200px]" icon="history" description-key="pages.settingsOverview.desc.audit">
    <div v-if="installation" class="flex min-h-0 min-w-0 flex-1 flex-col" data-testid="installation-tool-audit">
      <InstallationAuditPanel />
    </div>
  </InstallationPage>
</template>
