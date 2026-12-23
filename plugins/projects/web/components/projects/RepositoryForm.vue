<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import RepoCredentialSelect from '@plugins/agent/web/contracts/RepoCredentialSelect.vue'
import { api } from '@plugins/projects/web/contracts/client'
import type { Repository } from '@/plugins/api/transport/apiTypes'
import {
  draftFromRepository,
  draftProblems,
  emptyDraft,
  inputFromDraft,
  isRepoUrl,
  repoNameFromUrl,
  type RepositoryDraft,
} from '../../lib/projects/repositoryForm'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'

const props = defineProps<{ repository?: Repository | null }>()
const emit = defineEmits<{ (e: 'saved', repo: Repository): void; (e: 'cancel'): void }>()
const { t, te } = useI18n()

const draft = ref<RepositoryDraft>(emptyDraft())
const saving = ref(false)
const error = ref('')
const touched = ref(false)

watch(
  () => props.repository,
  (repo) => {
    draft.value = repo ? draftFromRepository(repo) : emptyDraft()
    error.value = ''
    touched.value = false
  },
  { immediate: true },
)

const dirPlaceholder = computed(() => repoNameFromUrl(draft.value.repoUrl) || t('pages.repositories.form.repoDirPlaceholder'))
const problems = computed(() => draftProblems(draft.value))
const show = (key: string) => touched.value && problems.value.includes(key)

async function save() {
  touched.value = true
  error.value = ''
  if (problems.value.length) return
  saving.value = true
  try {
    const body = inputFromDraft(draft.value)
    const saved = props.repository ? await api.updateRepository(props.repository.id, body) : await api.createRepository(body)
    emit('saved', saved)
  } catch (e) {
    error.value = conversationErrorText(e, t, te)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="repository-form" data-testid="repository-form" @submit.prevent="save">
    <section class="repository-form__section">
      <h3 class="repository-form__title">{{ t('pages.repositories.form.sectionBasic') }}</h3>
      <label class="block">
        <span class="label">{{ t('pages.repositories.form.name') }}</span>
        <input
          v-model="draft.name"
          class="input w-full"
          :class="{ 'repository-form__bad': show('name') }"
          maxlength="80"
          :placeholder="t('pages.repositories.form.namePlaceholder')"
          data-testid="repository-form-name"
        />
      </label>
      <label class="block">
        <span class="label">{{ t('pages.repositories.form.description') }}</span>
        <input v-model="draft.description" class="input w-full" :placeholder="t('pages.repositories.form.descriptionPlaceholder')" />
      </label>
    </section>

    <section class="repository-form__section">
      <h3 class="repository-form__title">{{ t('pages.repositories.form.sectionRepo') }}</h3>
      <label class="block">
        <span class="label">{{ t('pages.repositories.form.repoUrl') }}</span>
        <input
          v-model="draft.repoUrl"
          class="input w-full font-mono"
          :class="{ 'repository-form__bad': show('repoUrl') }"
          spellcheck="false"
          :placeholder="t('pages.repositories.form.repoUrlPlaceholder')"
          data-testid="repository-form-repo"
        />
        <span v-if="show('repoUrl')" class="repository-form__err">
          {{ draft.repoUrl.trim() && !isRepoUrl(draft.repoUrl) ? t('pages.repositories.form.repoUrlInvalid') : t('pages.repositories.form.repoUrlRequired') }}
        </span>
      </label>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label class="block">
          <span class="label">{{ t('pages.repositories.form.defaultBranch') }}</span>
          <input
            v-model="draft.defaultBranch"
            class="input w-full font-mono"
            :class="{ 'repository-form__bad': show('branch') }"
            spellcheck="false"
            :placeholder="t('pages.repositories.form.defaultBranchPlaceholder')"
          />
        </label>
        <label class="block">
          <span class="label">{{ t('pages.repositories.form.repoDir') }}</span>
          <input
            v-model="draft.repoDirName"
            class="input w-full font-mono"
            :class="{ 'repository-form__bad': show('repoDir') }"
            spellcheck="false"
            :placeholder="dirPlaceholder"
          />
        </label>
      </div>
      <p class="repository-form__hint">
        {{ t('pages.repositories.form.repoDirHint', { dir: draft.repoDirName.trim() || dirPlaceholder }) }}
      </p>
    </section>

    <section class="repository-form__section">
      <h3 class="repository-form__title">{{ t('pages.repositories.form.sectionAccess') }}</h3>
      <div class="block">
        <span class="label">{{ t('pages.repositories.form.credential.label') }}</span>
        <RepoCredentialSelect v-model="draft.credentialId" :repo-url="draft.repoUrl" data-testid="repository-form-credential" />
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label class="block">
          <span class="label">{{ t('pages.repositories.form.commitName') }}</span>
          <input
            v-model="draft.commitName"
            class="input w-full"
            :class="{ 'repository-form__bad': show('commitName') }"
            maxlength="120"
            :placeholder="t('pages.repositories.form.commitNamePlaceholder')"
            data-testid="repository-form-commit-name"
          />
          <span v-if="show('commitName')" class="repository-form__err">{{ t('pages.repositories.form.commitNameInvalid') }}</span>
        </label>
        <label class="block">
          <span class="label">{{ t('pages.repositories.form.commitEmail') }}</span>
          <input
            v-model="draft.commitEmail"
            class="input w-full"
            :class="{ 'repository-form__bad': show('commitEmail') }"
            type="email"
            spellcheck="false"
            :placeholder="t('pages.repositories.form.commitEmailPlaceholder')"
            data-testid="repository-form-commit-email"
          />
          <span v-if="show('commitEmail')" class="repository-form__err">{{ t('pages.repositories.form.commitEmailInvalid') }}</span>
        </label>
      </div>
      <p class="repository-form__hint">{{ t('pages.repositories.form.commitHint') }}</p>
    </section>

    <div v-if="error" class="repository-form__error" role="alert">{{ error }}</div>
    <div class="repository-form__actions">
      <AppButton variant="ghost" type="button" @click="emit('cancel')">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="primary" type="submit" :loading="saving" data-testid="repository-form-save">{{ t('pages.repositories.form.save') }}</AppButton>
    </div>
  </form>
</template>

<style scoped>
.repository-form {
  display: flex;
  flex-direction: column;
  gap: 22px;
}
.repository-form__section {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.repository-form__title {
  color: rgb(var(--c-txt3));
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}
.repository-form__hint {
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
  line-height: 1.55;
}
.repository-form__err {
  display: block;
  margin-top: 4px;
  color: rgb(var(--c-err));
  font-size: 11px;
}
.repository-form__bad {
  border-color: rgb(var(--c-err) / 0.55) !important;
}
.repository-form__error {
  border: 1px solid rgb(var(--c-err) / 0.3);
  border-radius: 8px;
  background: rgb(var(--c-err) / 0.08);
  padding: 8px 10px;
  color: rgb(var(--c-err));
  font-size: 12px;
}
.repository-form__actions {
  position: sticky;
  bottom: 0;
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  border-top: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-surface));
  padding: 12px 0 4px;
}
</style>
