<script setup lang="ts">
import { watch } from 'vue'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { loadBrandSettings } from '../../contracts/useBrandSettings'

const auth = useAuth()
watch(
  () => auth.user.value,
  (user) => {
    if (user) void loadBrandSettings()
  },
  { immediate: true },
)
</script>

<template>
  <slot />
</template>
