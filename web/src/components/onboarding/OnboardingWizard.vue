<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { api, type CredentialItem, type ModelBinding, type ModelConfiguration } from '@/lib/api/api'
import ModelBindingEditor from '@/components/agent/ModelBindingEditor.vue'
import InstallationCredentialsPanel from '@/components/installation/InstallationCredentialsPanel.vue'
import { bindingProblem, credentialUsable, useRoutingCopy } from '@/lib/agent/modelRouting'
import { setLocale } from '@/lib/shared/locale'
import { setTheme, type ThemeName } from '@/lib/shared/theme'
import type { AppLocale } from '@/lib/shared/loadLocaleMessages'
import { useToast } from '@/lib/composables/useToast'
import {
  ONBOARDING_STEPS,
  DEFAULT_AGENT_NAME,
  assembleBootstrapBody,
  freshOnboardingDraft,
  suppressOnboarding,
  type OnboardingBootstrapResult,
  type OnboardingDraft,
  type OnboardingMode,
  type OnboardingStepId,
} from '@/lib/onboarding/onboardingWizard'

type OnboardingCompletedResult = OnboardingBootstrapResult

const props = withDefaults(
  defineProps<{
    open: boolean
    mode?: OnboardingMode
  }>(),
  {
    mode: 'firstInstall',
  },
)

const emit = defineEmits<{
  close: []
  completed: [result: OnboardingCompletedResult]
}>()

const { t } = useI18n()
const toast = useToast()
const router = useRouter()

const draft = ref<OnboardingDraft>(freshOnboardingDraft())
const creating = ref(false)
const createError = ref('')
const phase = ref<'wizard' | 'success'>('wizard')
const result = ref<OnboardingBootstrapResult | null>(null)
const stepAnimKey = ref(0)
const modelValid = ref(false)
const resourceEditing = ref(false)
const resourcesLoading = ref(false)
const resourcesError = ref('')
const body = ref<HTMLElement | null>(null)
const stepHeading = ref<HTMLElement | null>(null)
let resourceRequest = 0
const resourcesVersion = ref(0)
const models = ref<ModelConfiguration[]>([])
const credentials = ref<CredentialItem[]>([])
const credentialsReady = computed(() => credentials.value.some(item => ['model_api', 'tool_auth'].includes(item.purpose || '') && credentialUsable(item)))
const c = useRoutingCopy()

const steps = ONBOARDING_STEPS
const activeIndex = computed(() => (phase.value === 'success' ? steps.length - 1 : draft.value.step))
const currentStep = computed(() => steps[activeIndex.value] || steps[0]!)
const languageOptions: { id: AppLocale; label: string; hint: string }[] = [
  { id: 'zh-CN', label: '简体中文', hint: 'Chinese (Simplified)' },
  { id: 'en', label: 'English', hint: '英语' },
]
const themeOptions: { id: ThemeName; labelKey: string }[] = [
  { id: 'light', labelKey: 'pages.onboarding.language.themeLight' },
  { id: 'dark', labelKey: 'pages.onboarding.language.themeDark' },
]
const selectedModel = computed(() => models.value.find((row) => row.id === draft.value.modelConfigurationId))
const backendSummary = computed(() => selectedModel.value?.name || draft.value.modelConfigurationId)
const modelBinding = computed<ModelBinding>({ get: () => ({ kind: 'configuration' as const, configurationId: draft.value.modelConfigurationId }), set: (value) => { draft.value.modelConfigurationId = value.configurationId } })
async function refreshResources() {
  const request = ++resourceRequest
  resourcesLoading.value = true
  resourcesError.value = ''
  modelValid.value = false
  try {
    const [configs, keys, services, caps] = await Promise.all([
      api.listModelConfigurations(), api.listCredentials(), api.listModelConnections(), api.listToolCapabilities(),
    ])
    if (request !== resourceRequest || !props.open) return
    models.value = configs.items || []
    credentials.value = keys.items || []
    const configurationId = draft.value.modelConfigurationId
    if (configurationId) {
      const configuration = models.value.find(model => model.id === configurationId)
      modelValid.value = !bindingProblem({ kind: 'configuration', configurationId }, configuration?.backend || '', services.items || [], keys.items || [], caps.items || [], models.value)
      if (!modelValid.value && draft.value.step > steps.findIndex(step => step.id === 'model')) goToStep('model')
    }
    resourcesVersion.value++
  } catch (error) {
    if (request !== resourceRequest || !props.open) return
    resourcesError.value = String((error as Error).message || error)
    modelValid.value = false
    if (draft.value.modelConfigurationId && draft.value.step > steps.findIndex(step => step.id === 'model')) goToStep('model')
  } finally {
    if (request === resourceRequest) resourcesLoading.value = false
  }
}
function selectSavedModel(model: ModelConfiguration) {
  models.value = [...models.value.filter(row => row.id !== model.id), model]
  modelBinding.value = { kind: 'configuration', configurationId: model.id }
  resourceEditing.value = false
  if (props.open && currentStep.value.id === 'model') goToStep('summary')
  void refreshResources()
}
function completeCredentialStep(credential: CredentialItem) {
  if (credentialUsable(credential) && ['model_api', 'tool_auth'].includes(credential.purpose || '')) {
    credentials.value = [...credentials.value.filter(item => item.id !== credential.id), credential]
    resourceEditing.value = false
    goToStep('model')
  }
  void refreshResources()
}
watch([activeIndex, () => props.open], async () => {
  await nextTick()
  if (!props.open) return
  if (body.value) body.value.scrollTop = 0
  stepHeading.value?.focus({ preventScroll: true })
}, { immediate: true })
const summaryItems = computed(() => [
  { id: 'backend', label: t('pages.onboarding.summary.model'), value: backendSummary.value },
  { id: 'agents', label: t('pages.onboarding.summary.agent'), value: DEFAULT_AGENT_NAME },
])
const wizardTitle = computed(() => {
  if ((props.mode || 'firstInstall') === 'retry') return t('pages.onboarding.titleRetry')
  return t('pages.onboarding.title')
})

watch(
  () => props.open,
  (open) => {
    if (!open) { resourceRequest++; return }
    draft.value = freshOnboardingDraft()
    void setLocale(draft.value.language)
    creating.value = false
    createError.value = ''
    phase.value = 'wizard'
    result.value = null
    modelValid.value = false
    resourceEditing.value = false
    stepAnimKey.value++
    void refreshResources()
  },
  { immediate: true },
)

function closeWizard() {
  if (creating.value || resourceEditing.value) return
  if (phase.value === 'wizard') {
    suppressOnboarding()
    toast.show(t('pages.onboarding.dismissedHint'))
  }
  emit('close')
}

function selectLanguage(language: AppLocale) {
  if (draft.value.language === language) return
  draft.value.language = language
  void setLocale(language)
}

/** Theme applies immediately (like language) so the wizard previews the choice. */
function selectTheme(name: ThemeName) {
  if (draft.value.theme === name) return
  draft.value.theme = name
  setTheme(name)
}


function validateCredentials(): boolean {
  if (!resourcesLoading.value && !resourcesError.value && credentialsReady.value) return true
  toast.error(t('pages.onboarding.credentialsSetup.required'))
  return false
}

function validateModel(): boolean {
  if (!resourcesLoading.value && !resourcesError.value && modelValid.value && draft.value.modelConfigurationId) return true
  toast.error(c.value.selectConfiguration)
  return false
}

function goToStep(id: OnboardingStepId) {
  draft.value.step = steps.findIndex((s) => s.id === id)
  stepAnimKey.value++
}

function goPrev() {
  if (draft.value.step === 0 || creating.value || resourceEditing.value || phase.value === 'success') return
  draft.value.step--
  stepAnimKey.value++
}

function goNext() {
  if (creating.value || resourceEditing.value) return
  const id = currentStep.value.id
  if (id === 'credentials' && !validateCredentials()) return
  if (id === 'model' && !validateModel()) return
  if (id === 'summary') {
    void submitBootstrap()
    return
  }
  draft.value.step++
  stepAnimKey.value++
}

async function runBootstrap(body: ReturnType<typeof assembleBootstrapBody>) {
  const res = await api.bootstrapOnboarding(body)
  result.value = res
  phase.value = 'success'
  toast.success(t('pages.onboarding.toastOk'))
  emit('completed', res)
}

async function submitBootstrap() {
  const checks: [OnboardingStepId, () => boolean][] = [
    ['credentials', validateCredentials],
    ['model', validateModel],
  ]
  const failed = checks.find(([, ok]) => !ok())
  if (failed) {
    goToStep(failed[0])
    return
  }
  creating.value = true
  createError.value = ''
  try {
    await runBootstrap(assembleBootstrapBody(draft.value))
  } catch (e: any) {
    createError.value = e?.message || String(e)
    toast.error(createError.value || t('pages.onboarding.toastErr'))
  } finally {
    creating.value = false
  }
}

function finish() {
  void router.push('/dashboard')
  emit('close')
}
function editAgents() {
  void router.push('/agents')
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="fixed inset-0 z-50 flex items-center justify-center p-4" data-testid="onboarding-wizard">
      <div class="onb-backdrop absolute inset-0" data-testid="onboarding-backdrop" @click="closeWizard" />
      <div class="onb-dialog relative z-10 flex w-full overflow-hidden" role="dialog" aria-modal="true" aria-labelledby="onb-title">
        <aside class="onb-rail hidden w-[248px] shrink-0 flex-col md:flex" data-testid="onboarding-rail">
          <div class="px-6 pt-6">
            <div class="onb-brand grid h-10 w-10 place-items-center rounded-xl">
              <Icon name="sparkles" :size="20" />
            </div>
            <h2 id="onb-title" class="mt-4 text-[17px] font-semibold leading-6 text-txt" data-testid="onboarding-title">
              {{ wizardTitle }}
            </h2>
            <p class="mt-1 text-[12px] leading-5 text-txt3">
              {{ t('pages.onboarding.railSub') }}
            </p>
          </div>
          <ol class="mt-7 flex-1 px-4" :aria-label="t('pages.onboarding.railCap')">
            <li
              v-for="(s, i) in steps"
              :key="s.id"
              class="onb-step"
              :class="{
                'is-done': i < activeIndex,
                'is-active': i === activeIndex,
              }"
              :data-testid="`onboarding-rail-${s.id}`"
              :data-active="i === activeIndex ? '1' : undefined"
              :aria-current="i === activeIndex ? 'step' : undefined"
            >
              <div class="onb-step-mark">
                <Icon v-if="i < activeIndex" name="check" :size="13" />
                <span v-else>{{ i + 1 }}</span>
              </div>
              <div class="min-w-0 pb-6">
                <div class="onb-step-title">{{ t(s.labelKey) }}</div>
                <div class="onb-step-desc">
                  {{ t(`pages.onboarding.railDesc.${s.id}`) }}
                </div>
              </div>
            </li>
          </ol>
          <p class="px-6 pb-5 text-[11px] leading-5 text-txt3">
            {{ t('pages.onboarding.railFoot') }}
          </p>
        </aside>

        <div class="relative flex min-w-0 flex-1 flex-col bg-surface">
          <button
            type="button"
            class="onb-close absolute right-4 top-4 z-10"
            :aria-label="t('pages.onboarding.close')"
            :disabled="creating || resourceEditing"
            data-testid="onboarding-close"
            @click="closeWizard"
          >
            <Icon name="close" :size="17" />
          </button>

          <template v-if="phase === 'success'">
            <div class="min-h-0 flex-1 overflow-y-auto px-5 pb-8 pt-10 sm:px-10" data-testid="onboarding-success">
              <div class="onb-success-mark grid h-12 w-12 place-items-center rounded-full">
                <Icon name="check" :size="24" />
              </div>
              <h3 ref="stepHeading" tabindex="-1" class="mt-5 text-[22px] font-semibold text-txt outline-none">
                {{ t('pages.onboarding.success.title') }}
              </h3>
              <p class="mt-1.5 max-w-[60ch] text-[13px] leading-6 text-txt2">
                {{ t('pages.onboarding.success.desc') }}
              </p>

              <div class="mt-6 grid gap-4 lg:grid-cols-[1fr_1.25fr]">
                <section class="onb-card">
                  <div class="onb-card-title">
                    {{ t('pages.onboarding.success.created') }}
                  </div>
                  <ul class="mt-3 space-y-2" data-testid="onboarding-success-agents">
                    <li class="flex items-center gap-2.5 text-[13px] text-txt">
                      <span class="onb-avatar" aria-hidden="true">A</span>
                      {{ result?.defaultAgentId }}
                    </li>
                  </ul>
                </section>
                <section class="onb-card">
                  <div class="onb-card-title">
                    {{ t('pages.onboarding.success.written') }}
                  </div>
                  <ul class="mt-3 space-y-2.5 text-[12.5px] leading-5">
                    <li v-if="result?.defaultAgentLanguageKept" class="onb-status is-warn" data-testid="onboarding-success-default-agent-language">
                      <Icon name="alert" :size="14" />
                      <span>{{ t('pages.onboarding.defaultAgent.languageKept') }}</span>
                    </li>
                    <li class="onb-status is-ok" data-testid="onboarding-success-preview">
                      <Icon name="check" :size="14" />
                      <span>{{ t('pages.onboarding.success.preview') }}</span>
                    </li>
                  </ul>
                </section>
              </div>

              <div class="mt-6 grid gap-3 sm:grid-cols-2">
                <button type="button" class="onb-action is-primary" data-testid="onboarding-start-chat" @click="finish">
                  <span class="onb-action-icon"><Icon name="play" :size="16" /></span>
                  <span class="min-w-0 flex-1">
                    <strong class="block text-[14px]">{{ t('pages.onboarding.success.startChat') }}</strong>
                    <span class="mt-0.5 block text-[12px] leading-5 opacity-80">{{ t('pages.onboarding.success.startChatHint') }}</span>
                  </span>
                  <Icon name="chevron-right" :size="16" class="opacity-70" />
                </button>
                <button type="button" class="onb-action" data-testid="onboarding-edit-agents" @click="editAgents">
                  <span class="onb-action-icon"><Icon name="edit" :size="16" /></span>
                  <span class="min-w-0 flex-1">
                    <strong class="block text-[14px] text-txt">{{ t('pages.onboarding.success.editAgents') }}</strong>
                    <span class="mt-0.5 block text-[12px] leading-5 text-txt3">{{ t('pages.onboarding.success.editAgentsHint') }}</span>
                  </span>
                  <Icon name="chevron-right" :size="16" class="text-txt3" />
                </button>
              </div>
            </div>
            <footer class="onb-footer max-sm:flex-wrap max-sm:!px-3">
              <div class="flex-1" />
              <AppButton variant="ghost" data-testid="onboarding-success-close" @click="finish">
                {{ t('pages.onboarding.close') }}
              </AppButton>
            </footer>
          </template>

          <template v-else>
            <div ref="body" class="min-h-0 flex-1 overflow-y-auto px-5 pb-8 pt-8 sm:px-10" data-testid="onboarding-body">
              <div :key="stepAnimKey">
                <div class="text-[11.5px] font-medium text-accent-2">
                  {{
                    t('pages.onboarding.stepOf', {
                      n: activeIndex + 1,
                      total: steps.length,
                    })
                  }}
                </div>
                <h3 ref="stepHeading" tabindex="-1" class="mt-1.5 text-[22px] font-semibold leading-8 text-txt outline-none">
                  {{ t(currentStep.labelKey) }}
                </h3>
                <p v-if="resourcesError" role="alert" class="onb-note is-err mt-3">{{ resourcesError }} <AppButton size="sm" @click="refreshResources">{{ c.retry }}</AppButton></p>

                <template v-if="currentStep.id === 'prefs'">
                  <p class="onb-lede">
                    {{ t('pages.onboarding.prefsMeta') }}
                  </p>
                  <div class="mt-7 space-y-7">
                    <section data-testid="onboarding-section-language">
                      <div class="mt-4 grid gap-4 sm:grid-cols-2">
                        <div>
                          <div class="onb-label">
                            {{ t('pages.onboarding.language.languageLabel') }}
                          </div>
                          <div class="onb-seg" role="radiogroup" :aria-label="t('pages.onboarding.language.languageLabel')">
                            <button
                              v-for="option in languageOptions"
                              :key="option.id"
                              type="button"
                              role="radio"
                              class="onb-seg-item"
                              :aria-checked="draft.language === option.id"
                              :title="option.hint"
                              :data-testid="`onboarding-language-${option.id}`"
                              @click="selectLanguage(option.id)"
                            >
                              {{ option.label }}
                            </button>
                          </div>
                        </div>
                        <div>
                          <div class="onb-label">
                            {{ t('pages.onboarding.language.themeLabel') }}
                          </div>
                          <div class="onb-seg" role="radiogroup" :aria-label="t('pages.onboarding.language.themeLabel')">
                            <button
                              v-for="option in themeOptions"
                              :key="option.id"
                              type="button"
                              role="radio"
                              class="onb-seg-item"
                              :aria-checked="draft.theme === option.id"
                              :data-testid="`onboarding-theme-${option.id}`"
                              @click="selectTheme(option.id)"
                            >
                              <Icon :name="option.id === 'dark' ? 'moon' : 'sun'" :size="14" />
                              {{ t(option.labelKey) }}
                            </button>
                          </div>
                        </div>
                      </div>
                      <p class="onb-hint">
                        {{ t('pages.onboarding.language.detected') }}
                      </p>
                    </section>
                  </div>
                </template>

                <template v-else-if="currentStep.id === 'credentials'">
                  <p class="onb-lede">{{ t('pages.onboarding.credentialsSetup.description') }}</p>
                  <InstallationCredentialsPanel class="mt-6" inline scope="model" view="credentials" @credential-saved="completeCredentialStep" @editing="resourceEditing = $event" />
                </template>

                <template v-else-if="currentStep.id === 'model'">
                  <p class="onb-lede">{{ t('pages.onboarding.toolSetup.description') }}</p>
                  <InstallationCredentialsPanel class="mt-6" inline scope="model" view="models" setup :configuration-id="draft.modelConfigurationId" @model-saved="selectSavedModel" @editing="resourceEditing = $event" />
                  <section v-if="!resourceEditing && models.length" class="onb-card mt-4" data-testid="onboarding-section-model">
                    <div class="onb-label">{{ t('pages.onboarding.toolSetup.existing') }}</div>
                    <ModelBindingEditor :key="resourcesVersion" v-model="modelBinding" :allow-all-configurations="false" @validity="modelValid = $event" />
                  </section>
                </template>

                <template v-else-if="currentStep.id === 'summary'">
                  <p class="onb-lede">
                    {{ t('pages.onboarding.summary.meta') }}
                  </p>
                  <section class="onb-card mt-4">
                    <div class="onb-card-title">
                      {{ t('pages.onboarding.summary.summary') }}
                    </div>
                    <dl class="onb-summary mt-3">
                      <div
                        v-for="item in summaryItems"
                        :key="item.id"
                        :data-testid="`onboarding-review-${item.id}`"
                      >
                        <dt>{{ item.label }}</dt>
                        <dd :title="item.value">
                          <span class="truncate">{{ item.value }}</span>
                        </dd>
                      </div>
                    </dl>
                  </section>
                  <p v-if="createError" class="onb-note is-err mt-3" data-testid="onboarding-create-error">
                    {{ createError }}
                  </p>
                </template>
              </div>
            </div>

            <footer v-show="!resourceEditing" class="onb-footer max-sm:flex-wrap max-sm:!px-3">
              <AppButton v-show="!resourceEditing" variant="ghost" data-testid="onboarding-later" :disabled="creating || resourceEditing" @click="closeWizard">
                {{ t('pages.onboarding.later') }}
              </AppButton>
              <div class="flex-1" />
              <AppButton v-if="draft.step > 0" v-show="!resourceEditing" variant="outline" :disabled="creating || resourceEditing" data-testid="onboarding-prev" @click="goPrev">
                <Icon name="chevron-left" :size="14" />{{ t('pages.onboarding.prev') }}
              </AppButton>
              <AppButton v-show="!resourceEditing" variant="primary" :disabled="creating || resourceEditing || resourcesLoading" data-testid="onboarding-next" @click="goNext">
                <Icon v-if="creating" name="spinner" :size="14" />
                {{
                  creating
                    ? t('pages.onboarding.generating')
                    : currentStep.id === 'summary'
                      ? t('pages.onboarding.generate')
                      : t('pages.onboarding.next')
                }}
                <Icon v-if="!creating" :name="currentStep.id === 'summary' ? 'sparkles' : 'chevron-right'" :size="14" />
              </AppButton>
            </footer>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.onb-backdrop {
  background: rgb(10 10 14 / 0.56);
  backdrop-filter: blur(2px);
}
.onb-dialog {
  width: min(1040px, 100%);
  height: min(800px, 92vh);
  border-radius: 18px;
  border: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-surface));
  box-shadow:
    0 24px 64px -12px rgb(0 0 0 / 0.35),
    0 2px 6px rgb(0 0 0 / 0.08);
}
.onb-rail {
  border-right: 1px solid rgb(var(--c-line));
  background: radial-gradient(120% 60% at 0% 0%, rgb(var(--c-accent) / 0.1), transparent 60%), rgb(var(--c-elevated));
}
.onb-brand {
  color: rgb(var(--c-accent-2));
  background: rgb(var(--c-accent) / 0.12);
  box-shadow: inset 0 0 0 1px rgb(var(--c-accent) / 0.28);
}
.onb-step {
  position: relative;
  display: flex;
  gap: 12px;
  padding: 0 8px;
  color: rgb(var(--c-txt3));
}
.onb-step:not(:last-child)::before {
  content: '';
  position: absolute;
  left: 21px;
  top: 30px;
  bottom: 4px;
  width: 1px;
  background: rgb(var(--c-line-strong));
}
.onb-step.is-done:not(:last-child)::before {
  background: rgb(var(--c-ok) / 0.55);
}
.onb-step-mark {
  display: grid;
  place-items: center;
  flex-shrink: 0;
  width: 26px;
  height: 26px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
  border: 1px solid rgb(var(--c-line-strong));
  background: rgb(var(--c-surface));
}
.onb-step.is-done .onb-step-mark {
  color: rgb(var(--c-ok));
  border-color: rgb(var(--c-ok) / 0.5);
  background: rgb(var(--c-ok) / 0.12);
}
.onb-step.is-active .onb-step-mark {
  color: #fff;
  border-color: rgb(var(--c-accent));
  background: rgb(var(--c-accent));
  box-shadow: 0 0 0 4px rgb(var(--c-accent) / 0.16);
}
.onb-step-title {
  margin-top: 3px;
  font-size: 13px;
  font-weight: 600;
}
.onb-step.is-done .onb-step-title {
  color: rgb(var(--c-txt2));
}
.onb-step.is-active .onb-step-title {
  color: rgb(var(--c-txt));
}
.onb-step-desc {
  margin-top: 2px;
  font-size: 11.5px;
  line-height: 1.45;
  color: rgb(var(--c-txt3));
}
.onb-close {
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  border-radius: 8px;
  color: rgb(var(--c-txt3));
}
.onb-close:hover {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-elevated));
}
.onb-lede {
  margin-top: 6px;
  max-width: 64ch;
  font-size: 13px;
  line-height: 1.7;
  color: rgb(var(--c-txt2));
}
.onb-card {
  border: 1px solid rgb(var(--c-line));
  border-radius: 14px;
  background: rgb(var(--c-base));
  padding: 18px 20px;
}
.onb-card-title {
  font-size: 14px;
  font-weight: 600;
  color: rgb(var(--c-txt));
}
.onb-label {
  display: block;
  margin-bottom: 6px;
  font-size: 12px;
  font-weight: 500;
  color: rgb(var(--c-txt2));
}
.onb-hint {
  margin-top: 6px;
  font-size: 11.5px;
  line-height: 1.6;
  color: rgb(var(--c-txt3));
}
.onb-seg {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 2px;
  padding: 3px;
  border-radius: 10px;
  border: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-elevated));
}
.onb-seg-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 14px;
  border-radius: 7px;
  font-size: 12.5px;
  font-weight: 500;
  color: rgb(var(--c-txt2));
  transition:
    background 0.15s,
    color 0.15s;
}
.onb-seg-item:hover {
  color: rgb(var(--c-txt));
}
.onb-seg-item[aria-checked='true'] {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-surface));
  box-shadow:
    0 1px 2px rgb(0 0 0 / 0.12),
    inset 0 0 0 1px rgb(var(--c-line));
}
.onb-note {
  padding: 10px 12px;
  border-radius: 10px;
  font-size: 12px;
  line-height: 1.6;
  color: rgb(var(--c-txt2));
  background: rgb(var(--c-elevated));
}
.onb-note.is-err {
  color: rgb(var(--c-err));
  background: rgb(var(--c-err) / 0.1);
}
.onb-summary {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
  gap: 12px 20px;
}
.onb-summary > div {
  min-width: 0;
}
.onb-summary dt {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  line-height: 16px;
  color: rgb(var(--c-txt3));
}
.onb-summary dd {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  margin-top: 2px;
  font-size: 12.5px;
  line-height: 18px;
  white-space: nowrap;
  color: rgb(var(--c-txt));
  font-weight: 500;
}
.onb-footer {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  gap: 8px;
  padding: 14px 24px;
  border-top: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-surface));
}
.onb-success-mark {
  color: rgb(var(--c-ok));
  background: rgb(var(--c-ok) / 0.12);
  box-shadow: 0 0 0 6px rgb(var(--c-ok) / 0.06);
}
.onb-avatar {
  display: grid;
  place-items: center;
  flex-shrink: 0;
  width: 24px;
  height: 24px;
  border-radius: 7px;
  font-size: 11.5px;
  font-weight: 600;
  color: rgb(var(--c-accent-2));
  background: rgb(var(--c-accent) / 0.12);
}
.onb-status {
  display: flex;
  gap: 8px;
  color: rgb(var(--c-txt2));
}
.onb-status > :first-child {
  flex-shrink: 0;
  margin-top: 3px;
}
.onb-status.is-ok > :first-child {
  color: rgb(var(--c-ok));
}
.onb-status.is-warn > :first-child {
  color: rgb(var(--c-warn));
}
.onb-action {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px 18px;
  border-radius: 14px;
  border: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-base));
  text-align: left;
  transition:
    border-color 0.15s,
    transform 0.15s;
}
.onb-action:hover {
  border-color: rgb(var(--c-line-strong));
  transform: translateY(-1px);
}
.onb-action.is-primary {
  color: #fff;
  border-color: rgb(var(--c-accent));
  background: rgb(var(--c-accent));
}
.onb-action.is-primary:hover {
  background: rgb(var(--c-accent-hover));
}
.onb-action:disabled {
  opacity: 0.6;
  transform: none;
}
.onb-action-icon {
  display: grid;
  place-items: center;
  flex-shrink: 0;
  width: 36px;
  height: 36px;
  border-radius: 10px;
  color: rgb(var(--c-txt2));
  background: rgb(var(--c-elevated));
}
.onb-action.is-primary .onb-action-icon {
  color: #fff;
  background: rgb(255 255 255 / 0.16);
}
@media (prefers-reduced-motion: reduce) {
  .onb-action,
  .onb-switch,
  .onb-switch::after {
    transition: none;
  }
}
</style>
