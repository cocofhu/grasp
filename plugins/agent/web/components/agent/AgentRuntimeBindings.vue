<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ModelBinding, ModelConfiguration } from '@/plugins/api/transport/apiTypes'
import { ACP_BACKENDS, switchBackendRegions, type BackendId } from '@/plugins/api/shared/regionPolicy'
import { defaultConfigRootFor, kvToRec, recToKV } from '../../lib/agent/agentStudioDraft'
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
const { t } = useI18n()

function selectModel(configuration: ModelConfiguration) {
  if (props.disabled || !ACP_BACKENDS.some((row) => row.id === configuration.backend)) return
  const backend = configuration.backend as BackendId
  const oldRoot = defaultConfigRootFor(props.draft.acpBackend)
  if (props.draft.layout?.configRoot === oldRoot) props.draft.layout.configRoot = defaultConfigRootFor(backend)
  if (props.draft.configRoot === oldRoot) props.draft.configRoot = defaultConfigRootFor(backend)
  props.draft.env = recToKV(switchBackendRegions(kvToRec(props.draft.env), backend))
  props.draft.acpBackend = backend
}
</script>

<template>
  <section class="min-w-0 space-y-3" data-testid="agent-runtime-bindings">
    <h3 class="m-0 text-[13px] font-semibold text-txt">{{ t('pages.agentStudio.wizard.steps.apiKey') }}</h3>
    <ModelBindingEditor
      v-model="draft.modelBinding"
      :disabled="disabled"
      @select-configuration="selectModel"
      @validity="emit('modelValidity', $event)"
    />
  </section>
</template>
