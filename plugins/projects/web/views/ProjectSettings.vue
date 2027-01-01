<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import { getFeatures } from '@/plugins/api/features'
import { selectedPlugins } from '@/plugins/api/product'
import { useProjects } from '../contracts/useProjects'
import ProjectLifecycleDialog from './ProjectLifecycleDialog.vue'
import ProjectNameSetting from './ProjectNameSetting.vue'
import ProjectPreviewSettings from './ProjectPreviewSettings.vue'
import { useProjectLifecycle } from './useProjectLifecycle'

const props = defineProps<{ projectId: string; owner?: boolean }>()
const { projects } = useProjects()
const project = computed(() => projects.value.find(row => row.id === props.projectId && !row.shared))
const settings = getFeatures().widgets('projects.settings')
const { t } = useI18n()
const { target, busy, finish } = useProjectLifecycle()
const actions = ['archive', 'delete'] as const
</script>

<template>
  <section v-if="owner" class="flex flex-col gap-5 [overflow-wrap:anywhere]">
    <div class="divide-y divide-line overflow-hidden rounded-lg border border-line empty:hidden">
      <ProjectNameSetting v-if="project" :key="project.id" :project="project" />
      <component v-for="widget in settings" :key="widget.id" :is="widget.component" :project-id="projectId" />
      <ProjectPreviewSettings v-if="selectedPlugins.has('preview')" :project-id="projectId" />
    </div>
    <div class="divide-y divide-line overflow-hidden rounded-lg border border-line">
      <section v-for="action in actions" :key="action" class="flex items-center gap-3 px-4 py-4 sm:gap-4 sm:p-5">
        <span class="hidden size-10 shrink-0 place-items-center rounded-lg sm:grid"
          :class="action === 'delete' ? 'bg-err/10 text-err' : 'bg-accent/10 text-accent-2'">
          <Icon :name="action === 'delete' ? 'trash' : 'folder'" :size="20" :interactive="false" />
        </span>
        <div class="min-w-0 flex-1">
          <h2>{{ t('projects.life.' + action) }}</h2>
          <p>{{ t('projects.life.' + action + 'Note') }}</p>
        </div>
        <AppButton class="shrink-0" :variant="action === 'delete' ? 'danger' : 'outline'" :disabled="busy"
          @click="target = { id: projectId, action }">{{ t('projects.life.' + action) }}</AppButton>
      </section>
    </div>
    <ProjectLifecycleDialog v-if="target" v-bind="target" @close="target = undefined" @submitted="finish" />
  </section>
</template>

<style scoped>
h2 { font-size:15px; font-weight:600; }
p { font-size:13px; color:var(--muted); line-height:1.6; margin-top:5px; }
</style>
