<script setup lang="ts">
import { computed, nextTick, ref, useId, watch, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import VendorMark from '@plugins/agent/web/contracts/VendorMark.vue'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import { defaultReasoningEffort, FAST_SERVICE_TIER, listedEfforts, type ConfiguredModelChoice } from '../../lib/conversation/configuredModels'

defineOptions({ inheritAttrs: false })

const props = withDefaults(
  defineProps<{ models: ConfiguredModelChoice[]; modelValue: string; reasoningEffort?: string; serviceTier?: string; disabled?: boolean; emptyAsLabel?: boolean; flat?: boolean }>(),
  { reasoningEffort: '', serviceTier: '', disabled: false, emptyAsLabel: false, flat: false },
)
const emit = defineEmits<{
  (e: 'update:modelValue', v: string): void
  (e: 'update:reasoningEffort', v: string): void
  (e: 'update:serviceTier', v: string): void
}>()
const { t, te } = useI18n()
const view = ref<'models' | 'effort'>('models')
const effortSlider = ref<HTMLInputElement | null>(null)
const effortEntry = ref<HTMLButtonElement | null>(null)
const fastButton = ref<HTMLButtonElement | null>(null)
const fastTooltip = ref(false)
const fastTooltipId = `conversation-fast-${useId().replace(/:/g, '')}`
const fastTooltipStyle = ref<Record<string, string>>({})
const boltPath = 'M13.5 2.55c.48-.6 1.43-.16 1.28.6L13.5 9.2h6.22c.78 0 1.18.89.68 1.49l-9.57 11.05c-.5.6-1.4.14-1.26-.61l1.31-6.05H4.6c-.77 0-1.17-.9-.67-1.49Z'

const current = computed(() => props.models.find((model) => model.id === props.modelValue) ?? (!props.modelValue ? props.models[0] : null) ?? null)
const multipleGroups = computed(() => new Set(props.models.map(model => model.configurationId).filter(Boolean)).size > 1)
function optionNote(model: ConfiguredModelChoice) { return model.source || model.hint || '' }
const label = computed(() => {
  if (!props.models.length && props.emptyAsLabel) return t('pages.conversation.modelSelect.empty')
  return current.value?.name || t('pages.conversation.modelSelect.placeholder')
})
const efforts = computed(() => listedEfforts(current.value?.efforts))
const effortMax = computed(() => Math.max(0, efforts.value.length - 1))
const defaultEffort = computed(() => defaultReasoningEffort(efforts.value, current.value?.defaultEffort))
const restoreCount = ref(0)
const resolvedEffort = computed(() => efforts.value.includes(props.reasoningEffort) ? props.reasoningEffort : defaultEffort.value)
const effortIndex = computed(() => Math.max(0, efforts.value.indexOf(resolvedEffort.value)))
const effortLabel = computed(() => levelLabel(resolvedEffort.value))
const effortBlocked = computed(() => props.disabled || !!current.value?.unavailable)
const fastModeSupported = computed(() => current.value?.serviceTiers?.includes(FAST_SERVICE_TIER) === true)
const fastMode = computed(() => fastModeSupported.value && props.serviceTier === FAST_SERVICE_TIER)
const dragging = ref(false)
const position = ref(0)
const effortPanel = ref<HTMLElement | null>(null)
const announced = ref(props.reasoningEffort || '')
watch(effortIndex, (value) => { if (!dragging.value) position.value = value }, { immediate: true })
watch(() => props.reasoningEffort, (value) => { announced.value = value || '' })
watchEffect(() => {
  const el = effortSlider.value
  if (!el || dragging.value) return
  const next = String(position.value)
  if (el.value !== next) el.value = next
})
const ratio = computed(() => effortMax.value ? Math.min(1, Math.max(0, position.value / effortMax.value)) : 0)
const previewLabel = computed(() => levelLabel(efforts.value[Math.min(effortMax.value, Math.max(0, Math.round(position.value)))] || ''))
const shownLabel = computed(() => dragging.value ? previewLabel.value : effortLabel.value)
const effortColor = computed(() => (dragging.value ? efforts.value[Math.min(effortMax.value, Math.max(0, Math.round(position.value)))] : resolvedEffort.value) === 'ultra' ? '#9b4dff' : '#3b82f6')

function tickPosition(index: number) {
  const stepRatio = effortMax.value ? index / effortMax.value : 0
  return `calc(14px + ${stepRatio} * (100% - 28px))`
}

function levelLabel(value: string) {
  if (!value) return ''
  const key = `pages.conversation.modelSelect.effortLevels.${value}`
  return te(key) ? t(key) : value
}
function groups(q: string) {
  const query = q.trim().toLowerCase()
  return props.models.filter((model) => !query || [model.name, model.hint, model.id, model.configurationName, model.tool, model.source].some(value => value?.toLowerCase().includes(query)))
}
function choose(model: ConfiguredModelChoice, close: () => void) {
  if (model.unavailable) return
  const primary = props.models[0]
  emit('update:modelValue', primary && model.id === primary.id ? '' : model.id)
  close()
}
function selected(model: ConfiguredModelChoice) {
  if (!props.modelValue) return model.id === (props.models[0]?.id || '')
  return model.id === props.modelValue
}
function setEffort(value: string) {
  if (effortBlocked.value || !efforts.value.includes(value) || value === announced.value) return
  announced.value = value
  emit('update:reasoningEffort', value)
}
function restoreEffort() {
  restoreCount.value++
  setEffort(defaultEffort.value)
}
function toggleFastMode() {
  if (effortBlocked.value || !fastModeSupported.value) return
  emit('update:serviceTier', fastMode.value ? '' : FAST_SERVICE_TIER)
}
function showFastTooltip() {
  const box = fastButton.value?.getBoundingClientRect()
  if (!box) return
  fastTooltipStyle.value = {
    left: `${Math.max(8, Math.min(box.left, window.innerWidth - 200))}px`,
    top: `${Math.max(8, box.top - 60)}px`,
  }
  fastTooltip.value = true
}
function paintEffort(raw: number) {
  const max = effortMax.value
  if (!efforts.value.length || effortBlocked.value || !Number.isFinite(raw)) return
  const clamped = Math.min(max, Math.max(0, raw))
  position.value = clamped
  effortPanel.value?.style.setProperty('--effort-ratio', String(max ? clamped / max : 0))
  const next = efforts.value[Math.round(clamped)]
  if (next !== undefined) setEffort(next)
}
function beginEffort() {
  if (!effortBlocked.value) dragging.value = true
}
function moveEffort(event: Event) {
  paintEffort(Number((event.target as HTMLInputElement).value))
}
function settleEffort(event: Event) {
  const raw = Number((event.target as HTMLInputElement).value)
  const max = effortMax.value
  const clamped = Math.min(max, Math.max(0, Math.round(Number.isFinite(raw) ? raw : position.value)))
  const glide = Math.abs(position.value - clamped) > 0.001
  dragging.value = false
  const apply = () => {
    position.value = clamped
    const next = efforts.value[clamped]
    if (next !== undefined) setEffort(next)
  }
  if (glide) requestAnimationFrame(apply)
  else apply()
}
async function showEffort() {
  if ((!efforts.value.length && !fastModeSupported.value) || effortBlocked.value) return
  view.value = 'effort'
  await nextTick()
  const control = effortSlider.value || fastButton.value
  control?.focus()
}
async function showModels() {
  view.value = 'models'
  await nextTick()
  effortEntry.value?.focus()
}
async function onOpen() {
  view.value = 'models'
  fastTooltip.value = false
  if (props.models.length === 1 && (efforts.value.length || fastModeSupported.value) && !effortBlocked.value) await showEffort()
}
watch([efforts, fastModeSupported], ([values, supportsFast]) => {
  if (!supportsFast) fastTooltip.value = false
  if (!values.length && !supportsFast) view.value = 'models'
})
</script>

<template>
  <ConversationPickerShell
    v-bind="$attrs"
    :label="label"
    :placeholder="!current"
    :disabled="disabled || !models.length"
    :search-placeholder="view === 'models' && models.length > 0 ? t('pages.conversation.modelSelect.search') : ''"
    :content-role="view === 'effort' ? 'group' : 'listbox'"
    :panel-width="view === 'effort' ? 250 : multipleGroups ? 320 : 280"
    :flat="flat"
    compact
    test-id="conversation-model-select"
    @open="onOpen"
    @close="fastTooltip = false"
  >
    <template #trigger>
      <VendorMark v-if="current" :vendor="current.vendor" :backend="current.backend" :auto="current.backend && !(current.modelId ?? current.id)" :size="20" :flat="flat" />
      <Icon v-else name="sparkles" :size="14" class="shrink-0 text-accent" />
    </template>
    <template #label>
      <span class="conversation-model-name" :title="label">{{ label }}</span>
      <span v-if="efforts.length" class="conversation-model-effort" data-testid="conversation-model-effort-label">{{ effortLabel }}</span>
      <span v-if="fastMode" class="conversation-model-fast-label" data-testid="conversation-model-fast-label">Fast</span>
    </template>
    <template v-if="view === 'models'" #header>
      <div class="conversation-model-menu-title">{{ t('pages.conversation.modelSelect.placeholder') }}</div>
    </template>
    <template #default="{ query, close }">
      <section v-if="view === 'effort'" ref="effortPanel" class="conversation-effort" :class="{ 'conversation-effort--dragging': dragging }" :style="{ '--effort-color': effortColor, '--effort-ratio': String(ratio) }" data-testid="conversation-effort-panel" :aria-label="t('pages.conversation.modelSelect.reasoningEffort')">
        <header class="conversation-effort-heading">
          <button v-if="fastModeSupported" ref="fastButton" type="button" class="conversation-effort-fast" :class="{ 'conversation-effort-fast--active': fastMode }" :disabled="effortBlocked" :aria-label="t('pages.conversation.modelSelect.fastMode')" :aria-pressed="fastMode" :aria-describedby="fastTooltip ? fastTooltipId : undefined" data-testid="conversation-fast-toggle" @click="toggleFastMode" @pointerenter="showFastTooltip" @pointerleave="fastTooltip = false" @focus="showFastTooltip" @blur="fastTooltip = false">
            <svg class="conversation-effort-bolt" width="15" height="15" viewBox="0 0 24 24" aria-hidden="true">
              <path :d="boltPath" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" />
              <path :d="boltPath" class="conversation-effort-bolt-fill" fill="currentColor" />
              <path :d="boltPath" class="conversation-effort-bolt-charge" fill="currentColor" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" />
            </svg>
          </button>
          <span v-else class="conversation-effort-glyph">
            <Icon v-if="current?.bindingKind !== 'connection'" name="priority-bolt" :size="28" :interactive="false" />
          </span>
          <strong class="conversation-effort-current" data-testid="conversation-effort-current">{{ shownLabel }}</strong>
          <button type="button" class="conversation-effort-reset" :disabled="effortBlocked || resolvedEffort === defaultEffort" :aria-label="t('pages.conversation.modelSelect.effortReset')" :title="t('pages.conversation.modelSelect.effortReset')" data-testid="conversation-effort-reset" @click="restoreEffort">
            <Icon name="refresh" :size="14" :interactive="false" class="conversation-effort-reset-icon" :style="{ '--restore-count': restoreCount }" />
          </button>
        </header>
        <button type="button" class="conversation-effort-back" :aria-label="t('pages.conversation.modelSelect.backToModels')" data-testid="conversation-effort-back" @click="showModels">
          <span class="truncate">{{ label }}</span>
          <Icon name="chevron-right" :size="11" :interactive="false" />
        </button>
        <div v-if="efforts.length" class="conversation-effort-control" :class="{ 'conversation-effort-control--disabled': effortBlocked }">
          <div class="conversation-effort-track" aria-hidden="true">
            <span class="conversation-effort-fill" />
            <span v-for="(value, index) in efforts" :key="value" class="conversation-effort-tick" :class="{ 'conversation-effort-tick--filled': index <= position + 0.02 }" :style="{ left: tickPosition(index) }" />
          </div>
          <span class="conversation-effort-thumb" />
          <input ref="effortSlider" class="conversation-effort-slider" type="range" min="0" :max="effortMax" step="any" :disabled="effortBlocked" :aria-label="t('pages.conversation.modelSelect.reasoningEffort')" :aria-valuetext="shownLabel" :aria-valuenow="effortIndex" data-testid="conversation-effort-slider" @pointerdown="beginEffort" @input="moveEffort" @change="settleEffort" @pointerup="settleEffort" @pointercancel="settleEffort" />
        </div>
      </section>
      <template v-else>
        <div v-if="!models.length" class="conversation-picker-empty">{{ t('pages.conversation.modelSelect.empty') }}</div>
        <template v-else>
          <template v-for="(model, index) in groups(query)" :key="model.id || 'auto'">
          <div v-if="multipleGroups && (index === 0 || groups(query)[index - 1]?.configurationId !== model.configurationId)" class="conversation-model-menu-title">{{ model.configurationName }}</div>
          <button type="button" role="option" class="conversation-model-option" data-picker-opt :disabled="model.unavailable" :aria-selected="selected(model)" :data-testid="`conversation-model-option-${model.id || 'auto'}`" @click="choose(model, close)">
            <VendorMark :vendor="model.vendor" :backend="model.backend" :auto="model.backend && !(model.modelId ?? model.id)" :size="18" :unknown="model.unavailable" flat />
            <span class="conversation-model-option-text">
              <span class="conversation-model-option-name" :title="model.name">{{ model.name }}</span>
              <span class="conversation-model-option-note" :title="optionNote(model) || undefined">{{ optionNote(model) }}</span>
            </span>
            <span v-if="model.unavailable" class="shrink-0 text-[11px] text-txt3">{{ t('pages.conversation.modelSelect.unavailable') }}</span>
            <Icon v-else-if="selected(model)" name="check" :size="14" class="shrink-0 text-accent" />
          </button>
          </template>
          <div v-if="!groups(query).length" class="conversation-picker-empty">{{ t('pages.conversation.modelSelect.noMatch') }}</div>
        </template>
      </template>
    </template>
    <template v-if="view === 'models' && (efforts.length || fastModeSupported)" #footer>
      <button ref="effortEntry" type="button" data-picker-opt :disabled="effortBlocked" data-testid="conversation-effort-open" @click="showEffort">
        <span class="conversation-effort-entry-glyph"><Icon name="priority-bolt" :size="24" :interactive="false" /></span>
        <span class="conversation-effort-entry-label">{{ t('pages.conversation.modelSelect.reasoningEffort') }}</span>
        <span class="conversation-model-effort">{{ effortLabel }}</span>
        <Icon name="chevron-right" :size="14" :interactive="false" />
      </button>
    </template>
  </ConversationPickerShell>
  <Teleport to="body">
    <div v-if="fastTooltip" :id="fastTooltipId" role="tooltip" class="conversation-fast-tooltip" :style="fastTooltipStyle">
      <strong>{{ t('pages.conversation.modelSelect.fastMode') }}</strong>
      <span>{{ t('pages.conversation.modelSelect.fastModeHint') }}</span>
    </div>
  </Teleport>
</template>

<style scoped>
.conversation-model-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.conversation-model-option-text { min-width: 0; flex: 1 1 auto; }
.conversation-model-option-name,
.conversation-model-option-note { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.conversation-model-option-name { font-size: 13px; line-height: 18px; }
.conversation-model-option-note { min-height: 14px; color: rgb(var(--c-txt3)); font-size: 10px; line-height: 14px; }
.conversation-model-effort { flex-shrink: 0; color: rgb(var(--c-accent-2)); font-size: 12px; font-weight: 500; }
.conversation-model-fast-label { flex-shrink: 0; padding: 1px 5px; border-radius: 5px; background: rgb(var(--c-accent) / 0.12); color: rgb(var(--c-accent-2)); font-size: 10px; font-weight: 600; }
.conversation-model-menu-title { padding: 4px 8px 5px; color: rgb(var(--c-txt3)); font-size: 11px; font-weight: 500; line-height: 16px; }
.conversation-effort { padding: 1px 6px 6px; transition: --effort-ratio 200ms cubic-bezier(0.22, 1, 0.36, 1); }
.conversation-effort--dragging { transition: none; }
.conversation-effort-heading { display: grid; grid-template-columns: 36px minmax(0, 1fr) 36px; min-height: 36px; align-items: center; gap: 5px; }
.conversation-effort-glyph { display: grid; width: 36px; height: 36px; place-items: center; color: var(--effort-color); }
.conversation-effort-entry-glyph { display: grid; width: 24px; height: 24px; flex-shrink: 0; place-items: center; color: rgb(var(--c-txt2)); }
.conversation-effort-entry-label { min-width: 0; flex: 1 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.conversation-effort-fast { display: grid; width: 36px; height: 36px; place-items: center; border: 0; border-radius: 9px; background: transparent; }
.conversation-effort-fast:disabled { opacity: 0.45; }
.conversation-effort-bolt { --hover-ink: light-dark(#525357, #d5d5d8); color: light-dark(#8d8e8f, #aeafb2); }
.conversation-effort-fast--active .conversation-effort-bolt { --hover-ink: light-dark(#303034, #dddde0); color: light-dark(#000, #f7f7f8); }
.conversation-effort-bolt-fill { clip-path: inset(0 0 156% 0) fill-box; }
.conversation-effort-fast--active .conversation-effort-bolt-fill { clip-path: inset(0) fill-box; }
.conversation-effort-bolt-charge { display: none; }
.conversation-fast-tooltip { position: fixed; z-index: 10000; display: grid; gap: 2px; max-width: 192px; padding: 9px 12px; border-radius: 10px; background: rgb(var(--c-txt)); color: rgb(var(--c-surface)); box-shadow: 0 6px 22px rgb(0 0 0 / 0.18); font-size: 12px; line-height: 17px; pointer-events: none; }
.conversation-fast-tooltip strong { font-weight: 600; }
.conversation-fast-tooltip span { opacity: 0.75; }
.conversation-effort-current { min-width: 0; overflow: hidden; color: var(--effort-color); font-size: 13px; font-weight: 500; line-height: 20px; text-align: center; text-overflow: ellipsis; white-space: nowrap; }
.conversation-effort-back { display: flex; max-width: 100%; min-width: 0; align-items: center; justify-content: center; gap: 2px; margin: -1px auto 10px; padding: 0 3px; border-radius: 4px; color: rgb(var(--c-txt3)); font-size: 11px; line-height: 17px; }
.conversation-effort-back:hover { color: rgb(var(--c-txt)); }
.conversation-effort-reset { display: grid; height: 26px; width: 26px; place-items: center; border-radius: 6px; color: rgb(var(--c-txt3)); }
.conversation-effort-reset:hover:not(:disabled) { background: rgb(var(--c-txt) / 0.05); color: rgb(var(--c-txt)); }
.conversation-effort-reset:disabled .conversation-effort-reset-icon { opacity: 0.4; }
.conversation-effort-fast:enabled:focus-visible .conversation-effort-bolt { color: var(--hover-ink); }
@media (hover: hover) {
  .conversation-effort-fast:enabled:hover .conversation-effort-bolt { color: var(--hover-ink); }
}
.conversation-effort-fast:enabled:active .conversation-effort-bolt,
.conversation-effort-reset:enabled:active .conversation-effort-reset-icon { opacity: 0.7; }
@media (prefers-reduced-motion: no-preference) {
  .conversation-effort-bolt {
    transition: color var(--dur-ui) ease-in-out, opacity var(--dur-press) ease;
  }
  .conversation-effort-bolt-fill, .conversation-effort-bolt-charge { transition: clip-path 460ms ease-in-out; }
  .conversation-effort-bolt-charge {
    display: inline;
    /* A transparent gap separates the leading band from the solid fill. */
    clip-path: inset(-38% -10% 110% -10%) stroke-box;
  }
  .conversation-effort-fast--active .conversation-effort-bolt-charge { clip-path: inset(110% -10% -38% -10%) stroke-box; }
  .conversation-effort-reset-icon { transition: opacity var(--dur-ui) ease; }
  .conversation-effort-reset:disabled .conversation-effort-reset-icon { transition: opacity 520ms ease-in; }
  .conversation-effort-reset-icon :deep(.motion-target) {
    transform-box: view-box;
    transform-origin: center;
    transform: rotate(calc(var(--restore-count) * 1turn));
    transition: transform 520ms ease-in-out;
  }
  .conversation-effort-reset { transition: background-color var(--dur-ui) ease, color var(--dur-ui) ease; }
}
.conversation-effort-control { position: relative; height: 28px; }
.conversation-effort-control--disabled { opacity: 0.45; }
.conversation-effort-track { position: absolute; inset: 2px 0; overflow: hidden; border-radius: 999px; background: rgb(var(--c-txt) / 0.08); box-shadow: inset 0 0 0 1px rgb(var(--c-line) / 0.5); pointer-events: none; }
.conversation-effort-fill { position: absolute; inset: 0 auto 0 0; width: calc(14px + var(--effort-ratio) * (100% - 28px)); border-radius: inherit; background: linear-gradient(110deg, #3b82f6, var(--effort-color)); }
.conversation-effort-tick { position: absolute; top: 50%; width: 3px; height: 3px; border-radius: 50%; background: rgb(var(--c-txt3) / 0.38); transform: translate(-50%, -50%); }
.conversation-effort-tick--filled { background: rgb(255 255 255 / 0.6); }
.conversation-effort-thumb { position: absolute; z-index: 1; top: 0; left: calc(var(--effort-ratio) * (100% - 28px)); width: 28px; height: 28px; border: 1px solid rgb(0 0 0 / 0.09); border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgb(0 0 0 / 0.12); pointer-events: none; }
.conversation-effort-slider { position: relative; z-index: 2; display: block; width: 100%; height: 28px; margin: 0; padding: 0; appearance: none; border-radius: 999px; background: transparent; cursor: grab; touch-action: none; }
.conversation-effort--dragging .conversation-effort-slider { cursor: grabbing; }
.conversation-effort-slider::-webkit-slider-runnable-track { height: 28px; border-radius: 999px; background: transparent; }
.conversation-effort-slider::-webkit-slider-thumb { width: 28px; height: 28px; appearance: none; border: 0; border-radius: 50%; background: transparent; box-shadow: none; }
.conversation-effort-slider::-moz-range-track { height: 28px; border: 0; border-radius: 999px; background: transparent; }
.conversation-effort-slider::-moz-range-thumb { width: 28px; height: 28px; border: 0; border-radius: 50%; background: transparent; box-shadow: none; }
.conversation-effort-slider:disabled { cursor: default; }
.conversation-effort-slider:focus-visible, .conversation-effort-back:focus-visible, .conversation-effort-reset:focus-visible, .conversation-effort-fast:focus-visible { outline: 2px solid rgb(var(--c-accent) / 0.65); outline-offset: 3px; }
</style>

<style>
@property --effort-ratio {
  syntax: '<number>';
  inherits: true;
  initial-value: 0;
}
</style>
