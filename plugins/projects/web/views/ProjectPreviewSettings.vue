<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import ProjectSettingSwitch from '../contracts/ProjectSettingSwitch.vue'
import { api } from '../contracts/client'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const enabled = ref<boolean>()
const failed = ref(false)
const saving = ref(false)
let controller: AbortController

async function load() {
  const { signal } = controller
  failed.value = false
  enabled.value = undefined
  try {
    const { auto } = await api.projectPreviews(props.projectId, signal)
    if (signal.aborted) return
    if (typeof auto === 'boolean') enabled.value = auto
    else failed.value = true
  } catch {
    if (!signal.aborted) failed.value = true
  }
}

async function save(value: boolean) {
  if (saving.value || enabled.value === undefined) return
  const { signal } = controller
  saving.value = true
  try {
    const { ok } = await api.setPreviewPolicy(props.projectId, { enabled: value }, signal)
    if (signal.aborted) return
    if (ok) enabled.value = value
    else failed.value = true
  } catch {
    if (!signal.aborted) failed.value = true
  } finally {
    if (!signal.aborted) saving.value = false
  }
}

watch(() => props.projectId, (_, __, cleanup) => {
  controller = new AbortController()
  cleanup(() => controller.abort())
  saving.value = false
  void load()
}, { immediate: true })
</script>

<template>
  <ProjectSettingSwitch icon="image" test-id="project-auto-screenshots" :label="t('projects.shots.auto')"
    :description="t('projects.shots.autoHint')" :error="failed ? t('projects.shots.autoError') : undefined"
    :loading="enabled === undefined && !failed" :disabled="saving" :model-value="enabled" @retry="load" @update:model-value="save" />
</template>
