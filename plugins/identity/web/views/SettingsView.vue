<script setup lang="ts">
     import LangSelect from '@/components/ui/LangSelect.vue'
     import { locale, setLocale } from '@/plugins/api/shared/locale'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api as identityApi } from '@plugins/identity/web/contracts/client'
import { api as sandboxApi } from '@plugins/sandbox/web/contracts/client'
import type { BrandSettings, SandboxCapacity, SettingItem } from '@/plugins/api/transport/apiTypes'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { useInstallationContext } from '../contracts/useInstallationContext'
import { createListRequestSeq, httpStatusOf } from '@/plugins/api/shared/listRequestSeq'
import { normalizeUnknownModelDisplayNameInput } from '@plugins/conversation/web/contracts/tokenUsage'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import SettingsSection from '@/components/ui/settings/SettingsSection.vue'
import SettingsPageHeader from '@/components/ui/settings/SettingsPageHeader.vue'
import { setBrandSettings } from '../contracts/useBrandSettings'

const { t } = useI18n()
const { user } = useAuth()
const { installation, loading: installationLoading, error: installationError, ensureLoaded } = useInstallationContext()

const isAdmin = computed(() => !!user.value?.isAdmin)

const resourceKeys = ['max_sandboxes', 'sandbox_memory_mb', 'sandbox_idle_ttl_minutes', 'agent_idle_timeout_minutes']

const SETTING_UNITS: Record<string, string> = {
  sandbox_idle_ttl_minutes: 'common.minutes',
  sandbox_memory_mb: 'pages.settings.units.mib',
  agent_idle_timeout_minutes: 'common.minutes',
}

function settingLabel(key: string): string {
  return t(`pages.settings.labels.${key}`)
}

function settingUnit(key: string): string {
  const unitKey = SETTING_UNITS[key]
  return unitKey ? t(unitKey) : ''
}

function memoryLockLabel(item: SettingItem): string {
  return item.key === 'sandbox_memory_mb' && item.locked && item.lockReason
    ? t(`pages.settings.memoryStatus.${item.lockReason}`)
    : ''
}

function resourceDescriptionIds(item: SettingItem): string | undefined {
  const ids: string[] = []
  if (SETTING_UNITS[item.key]) ids.push(`unit-${item.key}`)
  if (item.key === 'sandbox_memory_mb' && !item.locked) ids.push(`hint-${item.key}`)
  if (item.locked) ids.push(`lock-${item.key}`)
  return ids.join(' ') || undefined
}

const items = ref<SettingItem[]>([])
const resourceItems = computed(() => resourceKeys.map(itemOf).filter(item => item !== undefined))
const form = reactive<Record<string, number>>({})
const brandForm = reactive<BrandSettings>({ product_name: '', home_subtitle: '' })
const savedBrand = reactive<BrandSettings>({ product_name: '', home_subtitle: '' })
const installationForm = reactive({ name: '', description: '', unknownModelDisplayName: '' })
const installationSaved = reactive({ name: '', description: '', unknownModelDisplayName: '' })
const nameError = ref('')
const nameInput = ref<HTMLInputElement | null>(null)
const displayNameError = ref('')
const displayNameInput = ref<HTMLInputElement | null>(null)
let formEpoch = 0
const capacity = ref<SandboxCapacity | null>(null)
const loading = ref(true)
const hasInitialLoaded = ref(false)
const loadFailed = ref(false)
const loadDenied = ref(false)
const saving = ref(false)
const error = ref('')
const usageError = ref('')
const savedAt = ref(0)
const settingsSeq = createListRequestSeq()
const usageSeq = createListRequestSeq()
const showRefreshProgress = computed(
  () => loading.value && hasInitialLoaded.value && items.value.length > 0,
)
const installationUnavailable = computed(
  () => !installation.value && !installationLoading.value && !!installationError.value && !loadDenied.value,
)
const showSkeleton = computed(() => {
  if (loadFailed.value || loadDenied.value || installationUnavailable.value) return false
  if (loading.value && items.value.length === 0) return true
  return !installation.value
})

let poll: number | undefined

function itemOf(key: string): SettingItem | undefined {
  return items.value.find((it) => it.key === key)
}

function hydrate(list: SettingItem[]) {
  items.value = list
  for (const it of list) form[it.key] = it.value
}

function hydrateBrand(brand: BrandSettings) {
  brandForm.product_name = brand?.product_name || ''
  brandForm.home_subtitle = brand?.home_subtitle || ''
  savedBrand.product_name = brandForm.product_name
  savedBrand.home_subtitle = brandForm.home_subtitle
  setBrandSettings(brand)
}

function hydrateInstallation(source: { name?: string; description?: string; unknownModelDisplayName?: string }) {
  installationForm.name = source.name || ''
  installationForm.description = source.description || ''
  installationForm.unknownModelDisplayName = source.unknownModelDisplayName || ''
  installationSaved.name = installationForm.name
  installationSaved.description = installationForm.description
  installationSaved.unknownModelDisplayName = installationForm.unknownModelDisplayName
  nameError.value = ''
  displayNameError.value = ''
}

function clearInstallationDraft() {
  formEpoch++
  installationForm.name = ''
  installationForm.description = ''
  installationForm.unknownModelDisplayName = ''
  installationSaved.name = ''
  installationSaved.description = ''
  installationSaved.unknownModelDisplayName = ''
  nameError.value = ''
  displayNameError.value = ''
}

const capacityRatio = computed(() => capacity.value ? capacity.value.used / Math.max(1, capacity.value.limit) : 0)

function usageBarClass(ratio: number): string {
  if (ratio >= 1) return 'bg-err'
  if (ratio >= 0.8) return 'bg-warn'
  return 'bg-accent-2'
}

function barWidth(ratio: number): string {
  return `${Math.min(100, ratio * 100)}%`
}

async function loadSettings() {
  const localSeq = settingsSeq.beginListRequest()
  loading.value = true
  error.value = ''
  loadFailed.value = false
  loadDenied.value = false
  try {
    const res = await identityApi.getSettings()
    if (!settingsSeq.isCurrentSeq(localSeq)) return
    hydrate(res.items)
    hydrateBrand(res.brand)
  } catch (e: any) {
    if (!settingsSeq.isCurrentSeq(localSeq)) return
    if (items.value.length > 0) {
      error.value = e?.message || t('pages.settings.loadFailed')
      return
    }
    const status = httpStatusOf(e)
    loadDenied.value = status === 403
    loadFailed.value = status !== 403
    error.value = e?.message || t('pages.settings.loadFailed')
  } finally {
    if (!settingsSeq.isCurrentSeq(localSeq)) return
    loading.value = false
    hasInitialLoaded.value = true
  }
}

async function pollUsage() {
  const seq = usageSeq.beginListRequest()
  try {
    const next = await sandboxApi.sandboxCapacity()
    if (!usageSeq.isCurrentSeq(seq)) return
    capacity.value = next
    usageError.value = ''
  } catch (cause) {
    if (!usageSeq.isCurrentSeq(seq)) return
    usageError.value = failureText(cause, t('pages.settings.usageRefreshFailed'))
  }
}

function failureText(cause: unknown, fallback: string): string {
  const message = cause instanceof Error ? cause.message : String((cause as { message?: string })?.message || cause || '')
  return message && message !== '[object Object]' ? message : fallback
}

function platformPatch(): Record<string, number | string> {
  const patch: Record<string, number | string> = {}
  for (const it of items.value) {
    if (it.locked) continue
    const next = Number(form[it.key])
    if (next !== it.value) patch[it.key] = next
  }
  if (
    isAdmin.value &&
    (brandForm.product_name !== savedBrand.product_name || brandForm.home_subtitle !== savedBrand.home_subtitle)
  ) {
    patch.brand_product_name = brandForm.product_name
    patch.brand_home_subtitle = brandForm.home_subtitle
  }
  return patch
}

const installationDirty = computed(
  () =>
    installationForm.name !== installationSaved.name ||
    installationForm.description !== installationSaved.description ||
    installationForm.unknownModelDisplayName !== installationSaved.unknownModelDisplayName,
)
const platformDirty = computed(() => Object.keys(platformPatch()).length > 0)
const dirty = computed(() => installationDirty.value || platformDirty.value)

function validateBeforeSave(): boolean {
  nameError.value = ''
  displayNameError.value = ''
  error.value = ''
  if (!installationForm.name.trim()) nameError.value = t('pages.installation.nameRequired')
  if (normalizeUnknownModelDisplayNameInput(installationForm.unknownModelDisplayName).error) {
    displayNameError.value = t('pages.installation.unknownModelDisplayNameTooLong')
  }
  for (const key of ['max_sandboxes', 'sandbox_idle_ttl_minutes']) {
    const item = itemOf(key)
    if (!item || item.locked) continue
    const n = Number(form[key])
    if (!Number.isInteger(n) || n < 1) {
      error.value = t('pages.settings.positiveInteger', { setting: settingLabel(key) })
      break
    }
  }
  if (nameError.value) nameInput.value?.focus()
  else if (displayNameError.value) displayNameInput.value?.focus()
  return !nameError.value && !displayNameError.value && !error.value
}

function clearUnknownModelDisplayName() {
  installationForm.unknownModelDisplayName = ''
  displayNameError.value = ''
  savedAt.value = 0
  displayNameInput.value?.focus()
}

function restoreSavedDrafts() {
  installationForm.name = installationSaved.name
  installationForm.description = installationSaved.description
  installationForm.unknownModelDisplayName = installationSaved.unknownModelDisplayName
  nameError.value = ''
  displayNameError.value = ''
  for (const it of items.value) form[it.key] = it.value
  brandForm.product_name = savedBrand.product_name
  brandForm.home_subtitle = savedBrand.home_subtitle
  error.value = ''
  savedAt.value = 0
}

function resetDrafts() {
  restoreSavedDrafts()
  void loadSettings()
}

function retryLoad() {
  void loadSettings()
  void ensureLoaded()
}

async function save() {
  if (!installation.value || !validateBeforeSave()) {
    savedAt.value = 0
    return
  }
  const saveInstallation = installationDirty.value
  const savePlatform = platformDirty.value
  if (!saveInstallation && !savePlatform) return
  const epoch = formEpoch
  saving.value = true
  error.value = ''
  savedAt.value = 0
  let installationFailure = ''
  let platformFailure = ''
  try {
    if (saveInstallation) {
      const normalized = normalizeUnknownModelDisplayNameInput(installationForm.unknownModelDisplayName)
      try {
        const saved = await identityApi.updateInstallation({
          name: installationForm.name.trim(),
          description: installationForm.description,
          unknownModelDisplayName: normalized.value,
        })
        if (epoch === formEpoch) {
          installation.value = saved
          hydrateInstallation(saved)
        }
      } catch (cause) {
        if (epoch === formEpoch) installationFailure = failureText(cause, t('pages.settings.saveFailed'))
      }
    }
    if (savePlatform && epoch === formEpoch) {
      try {
        const res = await identityApi.updateSettings(platformPatch())
        if (epoch === formEpoch) {
          hydrate(res.items)
          hydrateBrand(res.brand)
        }
      } catch (cause) {
        if (epoch === formEpoch) platformFailure = failureText(cause, t('pages.settings.saveFailed'))
      }
    }
    if (epoch !== formEpoch) return
    const parts: string[] = []
    if (installationFailure) parts.push(t('pages.settings.installationSaveFailed', { reason: installationFailure }))
    if (platformFailure) parts.push(t('pages.settings.platformSaveFailed', { reason: platformFailure }))
    error.value = parts.join(' ')
    if (!error.value) savedAt.value = Date.now()
  } finally {
    if (epoch === formEpoch) saving.value = false
  }
}

watch(installation, (next, prev) => {
  if (!next) {
    clearInstallationDraft()
    return
  }
  if (saving.value) return
  if (prev && installationDirty.value) return
  hydrateInstallation(next)
}, { immediate: true })

onMounted(() => {
  void loadSettings()
  void ensureLoaded()
  void pollUsage()
  poll = window.setInterval(pollUsage, 5000)
})

onBeforeUnmount(() => {
  formEpoch++
  usageSeq.beginListRequest()
  if (poll) clearInterval(poll)
})
</script>

<template>
  <div
    class="settings-page"
    data-testid="settings-panel"
    :aria-busy="loading || saving ? 'true' : 'false'"
  >
    <SettingsPageHeader class="mb-5" icon="settings" :title="t('pages.settings.title')" />
      <section class="interface-language" data-testid="interface-language">
        <div class="flex min-w-0 items-center gap-2.5">
          <Icon name="globe" :size="17" class="text-txt3" />
          <h2>{{ t('projects.interfaceLanguage') }}</h2>
        </div>
        <LangSelect :model-value="locale" @update:model-value="setLocale"/>
      </section>


    <div
      v-if="showRefreshProgress"
      class="mb-3 h-[2px] overflow-hidden bg-line"
      data-testid="settings-thin-progress"
      aria-hidden="true"
    ><i class="admin-list-thin-bar bg-accent" /></div>

    <div
      v-if="showSkeleton"
      class="settings-card px-5 py-4"
      data-testid="settings-form-skeleton"
      aria-hidden="true"
    >
      <div class="mb-4 h-5 w-24 animate-pulse rounded bg-elevated" />
      <div v-for="n in 3" :key="n" class="mt-3">
        <div class="mb-1.5 h-3 w-16 animate-pulse rounded bg-elevated" />
        <div class="h-9 animate-pulse rounded-md bg-elevated" />
      </div>
    </div>

    <div
      v-else-if="loadDenied"
      role="status"
      data-testid="settings-denied"
      class="settings-card px-5 py-10 text-center"
    >
      <Icon name="lock" :size="22" class="mx-auto mb-3 text-txt3" />
      <h2 class="text-sm font-semibold text-txt">{{ t('common.asyncState.permissionDeniedTitle') }}</h2>
      <p class="mt-1 text-xs text-txt3">{{ t('common.asyncState.permissionDeniedDesc') }}</p>
      <AppButton class="mt-4" variant="outline" data-testid="settings-retry" @click="loadSettings">{{ t('common.buttons.retry') }}</AppButton>
    </div>

    <div
      v-else-if="loadFailed || installationUnavailable"
      role="status"
      data-testid="settings-failed"
      class="settings-card px-5 py-10 text-center"
    >
      <h2 class="text-sm font-semibold text-txt">{{ t('common.asyncState.loadFailedTitle') }}</h2>
      <p class="mt-1 text-xs text-txt3">{{ t('common.asyncState.loadFailedDesc') }}</p>
      <AppButton class="mt-4" variant="outline" data-testid="settings-retry" @click="retryLoad">{{ t('common.buttons.retry') }}</AppButton>
    </div>

    <template v-else>
      <div class="settings-layout" :class="{ 'opacity-[0.55]': showRefreshProgress }">
        <SettingsSection icon="flag" :title="t('pages.installation.metaTitle')" data-testid="installation-info-section">
          <div class="settings-fields">
            <div>
              <label class="label" for="installation-meta-name">{{ t('pages.installation.nameLabel') }}</label>
              <input
                id="installation-meta-name"
                ref="nameInput"
                v-model="installationForm.name"
                class="input"
                autocomplete="off"
                aria-required="true"
                :disabled="saving"
                :aria-invalid="!!nameError"
                :aria-describedby="nameError ? 'installation-name-error' : undefined"
                @input="nameError = ''"
              />
              <p v-if="nameError" id="installation-name-error" role="alert" class="mt-1 text-xs text-err" data-testid="installation-meta-name-error">{{ nameError }}</p>
            </div>
            <div>
              <label class="label" for="installation-meta-desc">{{ t('pages.installation.descLabel') }}</label>
              <textarea
                id="installation-meta-desc"
                v-model="installationForm.description"
                rows="2"
                class="input block resize-y"
                :disabled="saving"
              />
            </div>
            <div>
              <div class="mb-1.5 flex flex-wrap items-baseline gap-x-2">
                <label class="label mb-0" for="installation-meta-unknown-display">{{ t('pages.installation.unknownModelDisplayNameLabel') }}</label>
                <span id="installation-display-hint" class="text-xs text-txt3">{{ t('pages.installation.unknownModelDisplayNameHelp') }}</span>
              </div>
              <div class="relative">
                <input
                  id="installation-meta-unknown-display"
                  ref="displayNameInput"
                  v-model="installationForm.unknownModelDisplayName"
                  class="input pr-11"
                  maxlength="80"
                  autocomplete="off"
                  data-testid="installation-meta-unknown-display"
                  :placeholder="t('pages.installation.unknownModelDisplayNamePlaceholder')"
                  :disabled="saving"
                  :aria-invalid="!!displayNameError"
                  :aria-describedby="displayNameError ? 'installation-display-error installation-display-hint' : 'installation-display-hint'"
                  @input="displayNameError = ''"
                />
                <button
                  v-if="installationForm.unknownModelDisplayName"
                  type="button"
                  class="settings-clear"
                  data-testid="installation-meta-unknown-display-clear"
                  :aria-label="t('pages.installation.unknownModelDisplayNameClear')"
                  :title="t('pages.installation.unknownModelDisplayNameClear')"
                  :disabled="saving"
                  @click="clearUnknownModelDisplayName"
                ><Icon name="close" :size="14" /></button>
              </div>
              <p v-if="displayNameError" id="installation-display-error" role="alert" class="mt-1 text-xs text-err" data-testid="installation-meta-unknown-display-error">{{ displayNameError }}</p>
            </div>
          </div>
        </SettingsSection>

        <SettingsSection
          icon="sparkles"
          :title="t('pages.settings.brand.title')"
          :description="isAdmin ? t('pages.settings.brand.scope') : t('pages.settings.brand.readOnly')"
          data-testid="brand-settings-group"
        >
          <div class="settings-fields">
            <div>
              <label class="label" for="setting-brand-product-name">{{ t('pages.settings.brand.productName') }}</label>
              <input
                id="setting-brand-product-name"
                v-model="brandForm.product_name"
                class="input"
                data-testid="brand-product-name"
                maxlength="40"
                :placeholder="t('pages.settings.brand.productNamePlaceholder')"
                :disabled="!isAdmin || saving"
              />
            </div>
            <div>
              <label class="label" for="setting-brand-home-subtitle">{{ t('pages.settings.brand.homeSubtitle') }}</label>
              <input
                id="setting-brand-home-subtitle"
                v-model="brandForm.home_subtitle"
                class="input"
                data-testid="brand-home-subtitle"
                maxlength="80"
                :placeholder="t('pages.settings.brand.homeSubtitlePlaceholder')"
                :disabled="!isAdmin || saving"
              />
            </div>
          </div>
        </SettingsSection>

        <SettingsSection icon="server" :title="t('pages.settings.resourcesTitle')" data-testid="sandbox-settings-group">
          <div class="settings-capacity" data-testid="settings-capacity-usage">
            <div class="mb-2 flex items-baseline gap-2">
              <span id="capacity-label" class="text-sm font-medium text-txt2">{{ t('pages.settings.capacity.activeSandboxes') }}</span>
              <span class="text-base font-semibold tabular-nums text-txt" data-testid="sandbox-capacity-total">{{ capacity ? `${capacity.used} / ${capacity.limit}` : '—' }}</span>
            </div>
            <div
              class="h-1.5 overflow-hidden rounded-full bg-line"
              role="progressbar"
              aria-labelledby="capacity-label"
              :aria-valuenow="capacity ? Math.min(capacity.used, capacity.limit) : undefined"
              :aria-valuemax="capacity?.limit"
              :aria-valuetext="capacity ? `${capacity.used} / ${capacity.limit}` : undefined"
              :aria-valuemin="0"
            >
              <div class="h-full rounded-full transition-[width] duration-300 ease-out" :class="usageBarClass(capacityRatio)" :style="{ width: barWidth(capacityRatio) }" />
            </div>
            <p v-if="usageError" role="status" class="mt-2 text-xs text-err">{{ usageError }}</p>
          </div>

          <div v-if="resourceItems.length" class="settings-fields">
            <div v-for="item in resourceItems" :key="item.key">
              <div class="mb-1.5 flex flex-wrap items-baseline gap-x-2">
                <label class="label mb-0" :for="`setting-${item.key}`">{{ settingLabel(item.key) }}</label>
                <span v-if="item.locked && !memoryLockLabel(item)" :id="`lock-${item.key}`" class="inline-flex items-center gap-1 text-xs text-txt3">
                  <Icon name="lock" :size="12" />{{ t('pages.settings.envLocked') }}
                </span>
                <span v-if="item.key === 'sandbox_memory_mb' && !item.locked" :id="`hint-${item.key}`" class="text-xs text-txt3">{{ t('pages.settings.memoryHint') }}</span>
              </div>
              <div v-if="memoryLockLabel(item)" class="settings-managed-control">
                <input
                  :id="`setting-${item.key}`"
                  class="input settings-managed-input"
                  type="text"
                  :value="memoryLockLabel(item)"
                  disabled
                />
                <span class="settings-unit" aria-hidden="true"><Icon name="lock" :size="14" /></span>
              </div>
              <div v-else class="settings-number-control">
                <input
                  :id="`setting-${item.key}`"
                  v-model.number="form[item.key]"
                  class="input settings-number-input"
                  :class="{ 'pr-12': settingUnit(item.key) }"
                  type="number"
                  :min="item.min"
                  :max="item.max"
                  :disabled="item.locked || saving"
                  :aria-describedby="resourceDescriptionIds(item)"
                />
                <span v-if="settingUnit(item.key)" :id="`unit-${item.key}`" class="settings-unit">{{ settingUnit(item.key) }}</span>
              </div>
            </div>
          </div>

          <template v-if="resourceItems.length" #footer>
            <details class="resource-help">
              <summary class="flex cursor-pointer items-center gap-2 rounded-sm py-1 font-medium text-txt2 hover:text-txt">
                {{ t('pages.settings.resourceHelp') }}
                <Icon name="chevron-down" :size="14" :interactive="false" />
              </summary>
              <dl class="mt-3 grid gap-3">
                <div v-for="item in resourceItems" :key="item.key">
                  <dt class="flex flex-wrap items-baseline gap-x-2 font-medium text-txt">
                    {{ settingLabel(item.key) }}
                    <span class="font-normal text-txt3">{{ memoryLockLabel(item) || t(`pages.settings.sourceLabels.${item.source}`) }}</span>
                  </dt>
                  <dd class="mt-0.5">{{ t(`pages.settings.settings.${item.key}`) }}</dd>
                </div>
              </dl>
              <p class="mt-3 border-t border-line pt-3">{{ t('pages.settings.priorityNote') }}</p>
            </details>
          </template>
        </SettingsSection>
      </div>
      <footer class="settings-actions" data-testid="settings-save-actions">
        <p v-if="error" role="alert" class="w-full break-words text-sm text-err">{{ error }}</p>
        <span v-if="savedAt && !dirty" role="status" class="text-xs text-ok">{{ t('pages.settings.saved') }}</span>
        <AppButton variant="ghost" :disabled="loading || saving" @click="resetDrafts">{{ t('common.buttons.reset') }}</AppButton>
        <AppButton variant="primary" icon="check" :glow="false" :disabled="loading || saving || !dirty" @click="save">{{ saving ? t('common.buttons.saving') : t('common.buttons.save') }}</AppButton>
      </footer>
    </template>
  </div>
</template>

<style scoped>
.settings-page { width: 100%; max-width: 640px; margin-inline: auto; padding-block: 32px 24px; }
.settings-page :deep(.settings-page-header-main) { align-items: center; }
.settings-card { border: 1px solid rgb(var(--c-line)); border-radius: 12px; background: rgb(var(--c-surface)); }
.settings-layout .settings-section + .settings-section { margin-top: 16px; }
.settings-fields { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; padding-block: 16px; }
.settings-fields .input:disabled { cursor: not-allowed; opacity: .55; }
.settings-clear {
  position: absolute;
  inset: 0 0 0 auto;
  display: grid;
  place-items: center;
  width: 36px;
  border-radius: 8px;
  color: rgb(var(--c-txt3));
}
.settings-clear:hover { color: rgb(var(--c-txt)); }
.settings-clear:focus-visible, .resource-help summary:focus-visible { outline: 2px solid rgb(var(--c-accent-2)); outline-offset: -2px; }
.settings-capacity { padding-block: 16px 20px; border-bottom: 1px solid rgb(var(--c-line) / .6); }
.settings-number-control { position: relative; width: min(100%, 10rem); }
.settings-managed-control { position: relative; width: min(100%, 13rem); }
.settings-fields .settings-managed-input:disabled {
  padding-right: 36px;
  background: rgb(var(--c-elevated));
  color: rgb(var(--c-txt3));
  opacity: 1;
}
.settings-number-input { font-variant-numeric: tabular-nums; appearance: textfield; }
.settings-number-input::-webkit-outer-spin-button,
.settings-number-input::-webkit-inner-spin-button { -webkit-appearance: none; margin: 0; }
.settings-unit {
  position: absolute;
  inset: 0 12px 0 auto;
  display: flex;
  align-items: center;
  color: rgb(var(--c-txt3));
  font-size: 12px;
  pointer-events: none;
}
.resource-help summary { list-style: none; }
.resource-help summary::-webkit-details-marker { display: none; }
.resource-help[open] summary :deep(svg) { transform: rotate(180deg); }
.settings-actions {
  position: sticky;
  z-index: 1;
  bottom: 0;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 16px;
  padding-block: 12px;
  border-top: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-base));
}
@media (max-width: 767px) {
  .settings-page { padding-block: 20px 8px; }
  .settings-fields .input, .settings-actions :deep(button), .resource-help summary { min-height: 44px; }
  .settings-clear { width: 44px; }
}
</style>

<style>
.interface-language{margin-bottom:20px;display:flex;align-items:center;justify-content:space-between;gap:10px;padding:13px 20px;background:rgb(var(--c-surface));border:1px solid rgb(var(--c-line));border-radius:12px}
.interface-language h2{font-size:14px;line-height:22px;font-weight:600}
.interface-language [data-testid=lang-select-trigger]{min-width:114px;justify-content:space-between}
.interface-language [data-testid=lang-select-trigger] .app-icon:first-child{display:none}
@media(max-width:767px){.interface-language{padding:12px 15px;flex-wrap:wrap}.interface-language [data-testid=lang-select-trigger]{min-width:96px}}
</style>
