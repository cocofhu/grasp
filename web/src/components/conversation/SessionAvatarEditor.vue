<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import type { Conversation, SessionAvatar } from '@/lib/api/apiTypes'
import { colors, palette, shapes, shuffleAvatar } from '@/lib/conversation/sessionAvatar'
import { CONVERSATION_TITLE_MAX, useConversations } from '@/lib/conversation/useConversations'
import { useAvatarPreview } from '@/lib/conversation/useAvatarPreview'
import SessionAvatarIcon from './SessionAvatarIcon.vue'

const { session, avatar } = defineProps<{ session: Conversation; avatar: SessionAvatar }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const store = useConversations()
const title = ref(session.title)
const draft = ref({ ...avatar })
const { stage, outline, look } = useAvatarPreview(() => draft.value.shape)
const saving = ref(false)
const failed = ref(false)
const renamed = computed(() => title.value.trim() !== session.title.trim())
const changed = computed(() => draft.value.shape !== avatar.shape || draft.value.color !== avatar.color)
const canSave = computed(() =>
  renamed.value ? !!title.value.trim() && [...title.value.trim()].length <= CONVERSATION_TITLE_MAX : changed.value,
)

async function save() {
  if (!canSave.value || saving.value) return
  saving.value = true
  failed.value = false
  try {
    await store.updatePresentation(session.id, {
      ...(renamed.value && { title: title.value.trim() }),
      ...(changed.value && { avatar: draft.value }),
    })
    emit('close')
  } catch {
    failed.value = true
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <AppModal
    open
    :width="440"
    :title="t('projects.avatar.edit')"
    :close-label="t('common.buttons.close')"
    close-on-esc
    trap-focus
    @close="!saving && emit('close')"
  >
    <form
      data-testid="avatar-editor"
      @submit.prevent="save"
      @pointermove="look"
      @pointerdown="look"
      @pointerleave="look()"
      @pointercancel="look()"
    >
      <fieldset :disabled="saving" class="min-w-0">
        <div ref="stage" class="mb-5 mt-1 flex justify-center">
          <SessionAvatarIcon :avatar="draft" :size="88" :preview-path="outline" data-testid="avatar-preview" />
        </div>
        <label class="block text-[13px] text-txt2">
          {{ t('projects.avatar.title') }}
          <input
            v-model="title"
            class="input mt-1.5 w-full"
            :maxlength="CONVERSATION_TITLE_MAX"
            :placeholder="t('pages.conversation.untitled')"
          />
        </label>
        <div class="mb-2 mt-4 flex items-center justify-between text-[13px] text-txt2">
          {{ t('projects.avatar.shape') }}
          <button
            class="flex items-center gap-1.5 rounded px-1 py-1 hover:bg-elevated hover:text-txt"
            type="button"
            data-testid="avatar-shuffle"
            @click="draft = shuffleAvatar(draft)"
          >
            <Icon name="refresh" :size="14" :interactive="false" />{{ t('projects.avatar.shuffle') }}
          </button>
        </div>
        <div class="choices" role="group" :aria-label="t('projects.avatar.shape')">
          <button
            v-for="shape in shapes"
            :key="shape"
            type="button"
            :aria-label="t('projects.avatar.' + shape)"
            :title="t('projects.avatar.' + shape)"
            :aria-pressed="draft.shape === shape"
            :data-testid="'shape-' + shape"
            @click="draft.shape = shape"
          >
            <SessionAvatarIcon :avatar="{ shape, color: draft.color }" :size="38" />
          </button>
        </div>
        <div
          class="choices colors mt-3 border-t border-line pt-4"
          role="group"
          :aria-label="t('projects.avatar.color')"
        >
          <button
            v-for="color in colors"
            :key="color"
            type="button"
            :style="{ '--swatch': palette[color] }"
            :aria-label="t('projects.avatar.' + color)"
            :title="t('projects.avatar.' + color)"
            :aria-pressed="draft.color === color"
            :data-testid="'color-' + color"
            @click="draft.color = color"
          >
            <span />
          </button>
        </div>
      </fieldset>
      <p v-if="failed" role="alert" class="mt-2 text-sm text-danger">{{ t('projects.avatar.error') }}</p>
    </form>
    <template #footer>
      <AppButton variant="ghost" :disabled="saving" @click="emit('close')">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="primary" data-testid="avatar-save" :disabled="!canSave" :loading="saving" @click="save">{{
        t('common.buttons.save')
      }}</AppButton>
    </template>
  </AppModal>
</template>

<style scoped>
.choices {
  display: flex;
  justify-content: center;
  flex-wrap: wrap;
}
.choices button {
  width: calc(100% / 7);
  aspect-ratio: 1;
  display: grid;
  place-items: center;
  position: relative;
  border-radius: 50%;
  transition: background 0.15s;
}
.choices button::before {
  content: '';
  position: absolute;
  inset: 4%;
  border-radius: inherit;
}
.choices button[aria-pressed='true']::before {
  box-shadow: inset 0 0 0 1.5px rgb(var(--c-txt2) / 0.6);
}
.choices svg {
  width: 70%;
  height: auto;
}
.colors button {
  width: calc(100% / 11);
}
.colors span {
  width: 67%;
  aspect-ratio: 1;
  border-radius: inherit;
  background: var(--swatch);
  box-shadow: inset 0 0 0 1px rgb(var(--c-txt) / 0.12);
}
@media (hover: hover) {
  .choices button:hover {
    background: rgb(var(--c-txt) / 0.06);
  }
}
</style>
