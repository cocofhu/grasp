<script setup lang="ts">
import type { ModelBinding, ModelConfiguration } from '@/plugins/api/transport/apiTypes'
import { ACP_BACKENDS, isManagedRegionKey, switchBackendRegions, type BackendId } from '@/plugins/api/shared/regionPolicy'
import { defaultConfigRootFor, recToKV } from '../../lib/agent/agentStudioDraft'
import ModelBindingEditor from './ModelBindingEditor.vue'

type BindingDraft = {
  acpBackend: BackendId
  modelBinding?: ModelBinding
  env: { k: string; v: string }[]
  layout?: { configRoot: string }
  configRoot?: string
}
const props = defineProps<{ draft: BindingDraft; disabled?: boolean }>()
const emit = defineEmits<{ modelValidity: [value: boolean] }>()

function selectModel(configuration: ModelConfiguration) {
  if (props.disabled || !ACP_BACKENDS.some((row) => row.id === configuration.backend)) return
  const backend = configuration.backend as BackendId
  if (backend === props.draft.acpBackend) return
  const oldRoot = defaultConfigRootFor(props.draft.acpBackend)
  if (props.draft.layout?.configRoot === oldRoot) props.draft.layout.configRoot = defaultConfigRootFor(backend)
  if (props.draft.configRoot === oldRoot) props.draft.configRoot = defaultConfigRootFor(backend)
  // Keep unfinished rows intact while changing only the tool-managed region.
  props.draft.env = [...props.draft.env.filter(row => !isManagedRegionKey(row.k)), ...recToKV(switchBackendRegions({}, backend))]
  props.draft.acpBackend = backend
}
</script>

<template>
  <section class="min-w-0" data-testid="agent-runtime-bindings">
    <ModelBindingEditor
      v-model="draft.modelBinding"
      :disabled="disabled"
      @select-configuration="selectModel"
      @validity="emit('modelValidity', $event)"
    />
  </section>
</template>
