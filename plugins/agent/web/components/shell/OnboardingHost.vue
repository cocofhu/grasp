<script setup lang="ts">
import { watch } from 'vue'
import { useAuth } from '@/plugins/api/composables/useAuth'
import OnboardingWizard from '../../contracts/OnboardingWizard.vue'
import {
  closeFirstInstall,
  markFirstInstallCompleted,
  onboardingOpen,
  probeFirstInstall,
} from '../../contracts/firstInstall'

const auth = useAuth()
watch(
  () => !!auth.ready.value && !!auth.user.value,
  (signedIn) => {
    if (signedIn) void probeFirstInstall()
  },
  { immediate: true },
)
</script>

<template>
  <OnboardingWizard
    :open="onboardingOpen"
    @close="closeFirstInstall"
    @completed="markFirstInstallCompleted"
  />
</template>
