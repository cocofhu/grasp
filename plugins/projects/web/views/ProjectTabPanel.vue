<script setup lang="ts">
import { onErrorCaptured, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ProjectTab, ProjectTabProps } from '../contracts/projectTabs'
import AppButton from '@/components/ui/AppButton.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'

defineProps<ProjectTabProps & { tab: ProjectTab }>()
defineEmits<{ home: [] }>()
const { t } = useI18n()
const failed = ref(false)
onErrorCaptured(() => {
  failed.value = true
  return false
})
</script>
<template>
  <div v-if="failed" role="alert">
    <p>{{ t('projects.hub.failed') }}</p>
    <AppButton @click="failed = false">{{ t('projects.hub.retry') }}</AppButton>
    <AppButton @click="$emit('home')">{{ t('projects.hub.overview') }}</AppButton>
  </div>
  <Suspense v-else>
    <component :is="tab.component" :project-id="projectId" :owner="owner" :can-execute="canExecute" />
    <template #fallback><AppSkeleton /></template>
  </Suspense>
</template>
