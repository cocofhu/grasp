<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useInstallationContext } from '@/lib/composables/useInstallationContext'
import InstallationPage from '@/components/shell/InstallationPage.vue'
import InstallationCredentialsPanel from '@/components/installation/InstallationCredentialsPanel.vue'
import InstallationAuditPanel from '@/components/installation/InstallationAuditPanel.vue'

const route = useRoute()
const { installation } = useInstallationContext()
const tool = computed(() => String(route.meta.installationTool || 'credentials'))
const title = computed(() => String(route.meta.installationTitle || 'nav.credentials'))
const SETTINGS_HEADERS: Record<string, { icon: string; descriptionKey: string }> = {
  audit: { icon: 'history', descriptionKey: 'pages.settingsOverview.desc.audit' },
}
const settingsHeader = computed(() => SETTINGS_HEADERS[tool.value])
</script>

<template>
  <InstallationPage :class="{ 'mx-auto w-full max-w-[1200px]': tool === 'audit' }" :title-key="title" :icon="settingsHeader?.icon" :description-key="settingsHeader?.descriptionKey" :hide-header="tool === 'credentials'">
    <div v-if="installation" :key="tool" class="flex min-h-0 min-w-0 flex-1 flex-col" :data-testid="`installation-tool-${tool}`">
      <InstallationCredentialsPanel v-if="tool === 'credentials'" />
      <InstallationAuditPanel v-else-if="tool === 'audit'" />
    </div>
  </InstallationPage>
</template>
