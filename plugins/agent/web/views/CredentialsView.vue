<script setup lang="ts">
import { useInstallationContext } from '@plugins/identity/web/contracts/useInstallationContext'
import InstallationPage from '@plugins/identity/web/contracts/InstallationPage.vue'
import InstallationCredentialsPanel from '../components/installation/InstallationCredentialsPanel.vue'

const { installation } = useInstallationContext()
</script>

<template>
  <InstallationPage title-key="nav.credentials" hide-header>
    <div v-if="installation" class="flex min-h-0 min-w-0 flex-1 flex-col" data-testid="installation-tool-credentials">
      <InstallationCredentialsPanel />
    </div>
  </InstallationPage>
</template>
