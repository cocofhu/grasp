<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import CredentialProviderLogo from '@/components/workspace/CredentialProviderLogo.vue'
import type { AgentCapabilities, ModelConfiguration } from '@/lib/api/apiTypes'
import { summarizeCapabilities } from '@/lib/workflow/agentCapabilities'
import { type OnboardingTeamMember, type TeamNameIssue } from '@/lib/onboarding/onboardingWizard'

const props = defineProps<{
  member: OnboardingTeamMember
  capabilities?: AgentCapabilities | null
  /** Server summary, shown when the locale has no copy for this template. */
  summary?: string
  namePlaceholder?: string
  /** Wizard default model group. An empty card selection displays and follows this id. */
  defaultModelId?: string
  /** Backend of the wizard default group, used when that group is not in the list. */
  defaultModelBackend?: string
  modelConfigurations: ModelConfiguration[]
  issue?: TeamNameIssue
  /** Position in the workflow, 0-based. */
  index: number
}>()

const emit = defineEmits<{
  'update:model': [value: string]
}>()

const { t, te } = useI18n()

const caps = computed(() => summarizeCapabilities(props.capabilities))
const keyBase = computed(() => `pages.onboarding.team.templates.${props.member.templateId}`)
const title = computed(() => t(`${keyBase.value}.title`))
const requiredWrites = computed(() => caps.value?.writes.filter((w) => w.required) ?? [])
const optionalWrites = computed(() => caps.value?.writes.filter((w) => !w.required) ?? [])
const desc = computed(() => (te(`${keyBase.value}.desc`) ? t(`${keyBase.value}.desc`) : props.summary || ''))
const activeModelGroups = computed(() => props.modelConfigurations.filter((row) => row.state === 'active'))
/** Shown selection. An unset card still points at the wizard default without storing that id. */
const effectiveModelId = computed(() => props.member.modelConfigurationId || props.defaultModelId || '')
const effectiveModelName = computed(() => props.modelConfigurations.find((row) => row.id === effectiveModelId.value)?.name || '')
const modelOptions = computed(() => activeModelGroups.value.map((row) => ({ value: row.id, label: row.name })))

function backendOf(id: string) {
  return props.modelConfigurations.find((row) => row.id === id)?.backend || (id && id === props.defaultModelId ? props.defaultModelBackend : undefined)
}

function onModel(value: string) {
  emit('update:model', value === props.defaultModelId ? '' : value)
}

function schemaLabel(schema: string, fallback: string) {
  const key = `pages.onboarding.team.schemaNames.${schema}`
  return te(key) ? t(key) : fallback
}
</script>

<template>
  <article class="team-card" :class="{ 'is-off': !member.enabled }" :data-testid="`onboarding-team-card-${member.templateId}`">
    <header class="flex items-center gap-3">
      <span class="team-avatar">{{ title.slice(0, 1) }}</span>
      <div class="min-w-0 flex-1">
        <div class="truncate text-size-14-5 font-semibold leading-5 text-txt" :title="title">{{ title }}</div>
        <div class="mt-0.5 flex items-center gap-1.5 text-caption leading-4 text-txt3">
          {{ t('pages.onboarding.team.stage', { n: index + 1 }) }}
          <span class="team-badge">{{ t('pages.onboarding.team.required') }}</span>
        </div>
      </div>
    </header>

    <p class="mt-3 text-size-12-5 leading-ratio-1-65 text-txt2">{{ desc }}</p>

    <ul v-if="caps" class="team-caps" :data-testid="`onboarding-team-caps-${member.templateId}`">
      <li>
        <Icon :name="caps.interaction === 'clarify' ? 'chat' : 'play'" :size="13" />
        {{ caps.interaction === 'clarify' ? t('pages.onboarding.team.interactionClarify') : t('pages.onboarding.team.interactionAuto') }}
      </li>
      <li v-if="caps.review"><Icon name="user" :size="13" />{{ t('pages.onboarding.team.review') }}</li>
      <li :class="{ 'is-muted': !caps.preview }">
        <Icon name="monitor" :size="13" />
        <span :data-testid="`onboarding-team-preview-${member.templateId}`">{{
          caps.preview ? t('pages.onboarding.team.preview') : t('pages.onboarding.team.noPreview')
        }}</span>
      </li>
      <li v-if="requiredWrites.length">
        <Icon name="artifact" :size="13" />
        <span>
          {{ requiredWrites.map((w) => schemaLabel(w.name, w.label)).join(t('pages.onboarding.team.listSep')) }}
          <span
            v-if="optionalWrites.length"
            class="text-txt3"
            :title="optionalWrites.map((w) => schemaLabel(w.name, w.label)).join(t('pages.onboarding.team.listSep'))"
            >{{ t('pages.onboarding.team.moreWrites', { n: optionalWrites.length }) }}</span
          >
        </span>
      </li>
    </ul>

    <div v-if="member.enabled" class="team-fields">
      <label class="team-field" :class="{ 'is-invalid': issue }">
        <span class="team-field-label">{{ t('pages.onboarding.team.nameLabel') }}</span>
        <input
          :value="member.name"
          type="text"
          readonly
          autocomplete="off"
          :placeholder="namePlaceholder"
          :aria-readonly="true"
          :data-testid="`onboarding-team-name-${member.templateId}`"
        />
      </label>
      <p v-if="issue" class="-mt-1 text-caption text-err" :data-testid="`onboarding-team-name-error-${member.templateId}`">
        {{ t(`pages.onboarding.team.nameIssues.${issue}`) }}
      </p>
      <label class="team-field">
        <span class="team-field-label">{{ t('pages.onboarding.team.modelLabel') }}</span>
        <AppSelect
          class="team-select"
          :title="effectiveModelName"
          :model-value="effectiveModelId"
          :options="modelOptions"
          :aria-label="t('pages.onboarding.team.modelLabel')"
          searchable
          variant="ghost"
          size="sm"
          :menu-min-width="240"
          :data-testid="`onboarding-team-model-${member.templateId}`"
          @update:model-value="onModel"
        >
          <template #leading>
            <CredentialProviderLogo v-if="backendOf(effectiveModelId)" :provider="backendOf(effectiveModelId)" match="provider" class="!h-4 !w-4 !rounded !border-0 !bg-transparent [&>img]:!h-4 [&>img]:!w-4" aria-hidden="true" />
          </template>
          <template #option-leading="{ option }">
            <CredentialProviderLogo v-if="backendOf(option.value)" :provider="backendOf(option.value)" match="provider" class="!h-5 !w-5 !rounded !border-0 !bg-transparent" aria-hidden="true" />
          </template>
        </AppSelect>
      </label>
    </div>
    <p v-else class="team-off">{{ t('pages.onboarding.team.offNote') }}</p>
  </article>
</template>

<style scoped>
.team-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  padding: 16px;
  border-radius: var(--radius-14);
  border: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-base));
  transition:
    border-color 0.15s,
    opacity 0.15s;
}
.team-card.is-off {
  border-style: dashed;
  background: transparent;
}
.team-card.is-off > :not(header) {
  opacity: 0.5;
}
.team-avatar {
  display: grid;
  place-items: center;
  flex-shrink: 0;
  width: 34px;
  height: 34px;
  border-radius: var(--radius-10);
  font-size: var(--font-size-14);
  font-weight: 600;
  color: rgb(var(--c-accent-2));
  background: rgb(var(--c-accent) / 0.12);
  box-shadow: inset 0 0 0 1px rgb(var(--c-accent) / 0.18);
}
.team-card.is-off .team-avatar {
  color: rgb(var(--c-txt3));
  background: rgb(var(--c-elevated));
  box-shadow: none;
}
.team-badge {
  flex-shrink: 0;
  padding: 0 6px;
  border-radius: var(--radius-pill);
  font-size: var(--font-size-10-5);
  line-height: var(--line-height-px-16);
  color: rgb(var(--c-txt3));
  background: rgb(var(--c-elevated));
}
.team-switch {
  position: relative;
  flex-shrink: 0;
  cursor: pointer;
}
.team-native {
  position: absolute;
  inset: 0;
  z-index: 1;
  margin: 0;
  opacity: 0;
  cursor: inherit;
}
.team-switch-track {
  display: block;
  position: relative;
  width: 26px;
  height: 14px;
  border-radius: var(--radius-pill);
  background: rgb(var(--c-line-strong));
  transition: background 0.15s;
}
.team-switch-track::after {
  content: '';
  position: absolute;
  top: 2px;
  left: 2px;
  width: 10px;
  height: 10px;
  border-radius: var(--radius-pill);
  background: rgb(var(--c-white));
  box-shadow: 0 1px 2px rgb(var(--c-black) / 0.25);
  transition: transform 0.15s;
}
.team-native:checked + .team-switch-track {
  background: rgb(var(--c-accent));
}
.team-native:checked + .team-switch-track::after {
  transform: translateX(12px);
}
.team-native:focus-visible + .team-switch-track {
  box-shadow: 0 0 0 3px rgb(var(--c-accent) / 0.25);
}
.team-caps {
  display: grid;
  gap: 7px;
  margin-top: 14px;
  padding-top: 14px;
  border-top: 1px solid rgb(var(--c-line));
  font-size: var(--font-size-control);
  color: rgb(var(--c-txt2));
}
.team-caps li {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  line-height: var(--line-height-px-18);
}
.team-caps li > :first-child {
  flex-shrink: 0;
  margin-top: 2.5px;
  color: rgb(var(--c-txt3));
}
.team-caps li.is-muted {
  color: rgb(var(--c-txt3));
}
.team-fields {
  display: grid;
  gap: 8px;
  margin-top: auto;
  padding-top: 16px;
}
.team-field {
  display: flex;
  min-width: 0;
  align-items: center;
  height: 34px;
  border-radius: var(--radius-9);
  border: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-surface));
  transition:
    border-color 0.15s,
    box-shadow 0.15s;
}
.team-field:focus-within {
  border-color: rgb(var(--c-accent));
  box-shadow: 0 0 0 3px rgb(var(--c-accent) / 0.16);
}
.team-field.is-invalid {
  border-color: rgb(var(--c-err));
}
.team-field-label {
  flex-shrink: 0;
  padding: 0 10px;
  font-size: var(--font-size-11-5);
  color: rgb(var(--c-txt3));
  border-right: 1px solid rgb(var(--c-line));
}
.team-field input {
  width: 0;
  min-width: 0;
  flex: 1;
  height: 100%;
  padding: 0 10px;
  background: transparent;
  font-size: var(--font-size-12-5);
  color: rgb(var(--c-txt));
  outline: none;
}
.team-select {
  flex: 1;
  min-width: 0;
  align-self: stretch;
}
.team-field .team-select :deep(.app-select-trigger),
.team-field .team-select :deep(.app-select-trigger:focus-visible) {
  height: 100%;
  min-height: 0;
  gap: 6px;
  padding-inline: 8px;
  border: 0;
  border-radius: 0 var(--radius-control) var(--radius-control) 0;
  background: transparent;
  box-shadow: none;
  font-size: var(--font-size-12-5);
  color: rgb(var(--c-txt));
}
.team-field input::placeholder {
  font-family: theme('fontFamily.sans');
  color: rgb(var(--c-txt3));
}
.team-off {
  margin-top: auto;
  padding-top: 16px;
  font-size: var(--font-size-control);
  color: rgb(var(--c-txt3));
}
</style>
