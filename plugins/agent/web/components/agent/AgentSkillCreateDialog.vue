<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { skillNameError } from '../../lib/agent/agentSkills'
import type { DraftFile } from '../../lib/agent/agentStudioDraft'

const props = defineProps<{ files: DraftFile[] }>()
const emit = defineEmits<{ close: []; create: [name: string] }>()
const { t } = useI18n()
const errorId = useId()
const name = ref('')
const slug = computed(() => name.value.trim())
const invalid = computed(() => skillNameError(props.files, slug.value))

function create() {
  if (!invalid.value) emit('create', slug.value)
}

function onEnter(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  create()
}
</script>

<template>
  <AppModal
    open :width="440" close-on-esc trap-focus :close-on-backdrop="false"
    :close-label="t('common.buttons.close')" @close="emit('close')"
  >
    <template #header>
      <span class="mr-2.5 grid size-7 shrink-0 place-items-center rounded-lg bg-accent-dim text-accent-2">
        <Icon name="skills" :size="16" :interactive="false" />
      </span>
      <span class="text-[15px] font-semibold text-txt">{{ t('pages.agentStudio.library.add') }}</span>
    </template>

    <label class="block text-[13px] font-medium text-txt">
      {{ t('pages.agentStudio.library.folderName') }}
      <input
        v-model="name" data-testid="skill-name" autofocus required spellcheck="false" autocomplete="off" autocapitalize="none"
        class="mt-2 block h-11 w-full rounded-lg border bg-surface px-3 text-sm font-normal outline-none focus:ring-[3px]"
        :class="name && invalid ? 'border-err focus:ring-err/10' : 'border-line-strong focus:border-accent focus:ring-accent/10'"
        placeholder="code-review" enterkeyhint="next" :aria-invalid="!!name && !!invalid"
        :aria-describedby="name && invalid ? errorId : undefined" @keydown.enter="onEnter"
      />
    </label>
    <p v-if="name && invalid" :id="errorId" role="alert" class="mt-2 text-xs leading-5 text-err">
      {{ t('pages.agentStudio.library.' + invalid) }}
    </p>

    <template #footer>
      <AppButton variant="ghost" @click="emit('close')">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton data-testid="skill-create" variant="primary" :glow="false" :disabled="!!invalid" @click="create">
        {{ t('pages.agentStudio.library.createEdit') }}<Icon name="arrow-right" :size="15" :interactive="false" />
      </AppButton>
    </template>
  </AppModal>
</template>
