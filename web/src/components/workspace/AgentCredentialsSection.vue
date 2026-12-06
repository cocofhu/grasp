<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSwitch from '@/components/ui/AppSwitch.vue'
import Icon from '@/components/ui/Icon.vue'
import CredentialEditorSurface from './CredentialEditorSurface.vue'
import { api, type AgentCredentialKind, type AgentCredentialUse, type CredentialItem } from '@/lib/api/api'
import { fmtTime } from '@/lib/shared/format'
import { useToast } from '@/lib/composables/useToast'
import {
  AGENT_CREDENTIAL_KINDS,
  agentCredentialBody,
  agentCredentialSummary,
  agentDraftReady,
  agentKindSpec,
  agentPublicFields,
  agentSecretFieldsSet,
  type AgentCredentialDraft,
  type AgentCredentialField,
} from '@/lib/workspace/agentCredentials'

const props = defineProps<{ items: CredentialItem[] }>()
const emit = defineEmits<{ saved: [credential: CredentialItem]; removed: [id: string] }>()
const { t, te } = useI18n()
const toast = useToast()
const k = (key: string, params?: Record<string, unknown>) => t(`pages.workspace.credentials.agent.${key}`, params || {})

const sorted = computed(() => [...props.items].sort((a, b) => a.name.localeCompare(b.name)))

const open = ref(false)
const editingItem = ref<CredentialItem | null>(null)
const saving = ref(false)
const formError = ref('')
const errorField = ref('')
const draft = reactive<AgentCredentialDraft>({ kind: 'login', name: '', note: '', scope: 'workspace', values: {}, clear: [] })
const enabled = ref(true)
const revealed = reactive<Record<string, boolean>>({})
const spec = computed(() => agentKindSpec(draft.kind))
const storedSecrets = computed(() => (editingItem.value ? agentSecretFieldsSet(editingItem.value) : []))
const ready = computed(() => agentDraftReady(draft, editingItem.value || undefined))

function resetDraft(kind: AgentCredentialKind) {
  Object.assign(draft, { kind, name: '', note: '', scope: 'workspace', values: {}, clear: [] })
  enabled.value = true
  formError.value = ''
  errorField.value = ''
  for (const key of Object.keys(revealed)) delete revealed[key]
}

function openCreate(kind: AgentCredentialKind = 'login') {
  editingItem.value = null
  resetDraft(kind)
  open.value = true
}

function openEdit(item: CredentialItem) {
  const kind = agentKindSpec(item.secretKind)?.id
  if (!kind) return
  editingItem.value = item
  resetDraft(kind)
  Object.assign(draft, { name: item.name, note: item.note || '', scope: item.scope || 'workspace', values: { ...agentPublicFields(item) } })
  enabled.value = item.enabled !== false
  open.value = true
}

function close() {
  if (saving.value) return
  open.value = false
}

function chooseKind(kind: AgentCredentialKind) {
  if (editingItem.value || draft.kind === kind) return
  const keep = { name: draft.name, note: draft.note, scope: draft.scope }
  resetDraft(kind)
  Object.assign(draft, keep)
}

function fieldLabel(field: AgentCredentialField) { return k(`fields.${field.name}.label`) }
function optionalCopy(key: string) {
  const path = `pages.workspace.credentials.agent.${key}`
  return te(path) ? t(path) : ''
}
function fieldHint(field: AgentCredentialField) { return optionalCopy(`fields.${field.name}.hint`) }
function fieldPlaceholder(field: AgentCredentialField) {
  if (field.secret && storedSecrets.value.includes(field.name)) return k('secretKept')
  return optionalCopy(`fields.${field.name}.placeholder`)
}
function toggleClear(name: string, on: boolean) {
  draft.clear = on ? [...draft.clear, name] : draft.clear.filter((n) => n !== name)
  if (on) draft.values[name] = ''
}

async function save() {
  if (!ready.value || saving.value) return
  saving.value = true
  formError.value = ''
  errorField.value = ''
  try {
    const body = agentCredentialBody(draft, editingItem.value || undefined)
    const saved = editingItem.value
      ? await api.putCredential(editingItem.value.id, { ...body, enabled: enabled.value })
      : await api.createCredential(body)
    emit('saved', saved)
    toast.success(k('saved'))
    open.value = false
  } catch (e: unknown) {
    const err = e as { message?: string; field?: string; code?: string; alias?: string }
    formError.value = err.code === 'alias_taken' ? k('nameTaken', { name: err.alias || draft.name }) : String(err.message || e)
    errorField.value = err.field || (err.code === 'alias_taken' ? 'name' : '')
  } finally {
    saving.value = false
  }
}

const removing = reactive<Record<string, boolean>>({})
async function remove(item: CredentialItem) {
  if (removing[item.id] || !window.confirm(k('deleteConfirm', { name: item.name }))) return
  removing[item.id] = true
  try {
    await api.removeCredential(item.id)
    emit('removed', item.id)
    toast.success(k('deleted'))
  } catch (e: unknown) {
    toast.error(String((e as Error).message || e))
  } finally {
    delete removing[item.id]
  }
}

const usesFor = ref<CredentialItem | null>(null)
const uses = ref<AgentCredentialUse[]>([])
const usesLoading = ref(false)
async function showUses(item: CredentialItem) {
  usesFor.value = item
  uses.value = []
  usesLoading.value = true
  try {
    uses.value = (await api.listCredentialUses(item.id)).items
  } catch (e: unknown) {
    toast.error(String((e as Error).message || e))
  } finally {
    usesLoading.value = false
  }
}

defineExpose({ openCreate })
</script>

<template>
  <section class="agent-credentials" aria-labelledby="agent-credentials-heading" data-testid="workspace-credential-section-agent">
    <div class="agent-credentials-heading">
      <div class="flex min-w-0 items-center gap-2.5">
        <Icon name="lock" :size="16" class="shrink-0 text-txt3" aria-hidden="true" />
        <h3 id="agent-credentials-heading" class="m-0 text-[14px] font-semibold text-txt">{{ k('section') }}</h3>
        <span class="agent-credentials-count">{{ items.length }}</span>
      </div>
      <AppButton size="sm" variant="outline" icon="plus" data-testid="agent-credential-create" data-editor-trigger @click="openCreate()">{{ k('create') }}</AppButton>
    </div>
    <p class="agent-credentials-hint">{{ k('sectionHint') }}</p>
    <p v-if="!items.length" class="agent-credentials-empty" data-testid="agent-credential-empty">{{ k('empty') }}</p>
    <div v-else class="agent-credentials-list">
      <article v-for="item in sorted" :key="item.id" class="agent-credential-row" data-testid="agent-credential-row" :data-kind="item.secretKind">
        <span class="agent-credential-icon" aria-hidden="true"><Icon :name="agentKindSpec(item.secretKind)?.icon || 'key'" :size="16" :interactive="false" /></span>
        <div class="min-w-0 flex-1">
          <div class="flex min-w-0 flex-wrap items-center gap-1.5">
            <h4 class="m-0 truncate text-[13px] font-semibold leading-5 text-txt" data-testid="agent-credential-name">{{ item.name }}</h4>
            <span class="agent-credential-tag">{{ k(`kinds.${item.secretKind}.label`) }}</span>
            <span v-if="item.scope === 'personal'" class="agent-credential-tag agent-credential-tag--personal" data-testid="agent-credential-personal">{{ k('personalTag') }}</span>
            <span v-if="item.enabled === false || item.revokedAt" class="agent-credential-tag agent-credential-tag--off">{{ k('disabled') }}</span>
            <span v-if="!item.configured" class="agent-credential-tag agent-credential-tag--off">{{ t('pages.workspace.credentials.noValue') }}</span>
          </div>
          <p v-if="agentCredentialSummary(item)" class="m-0 mt-0.5 truncate font-mono text-[11px] text-txt3" data-testid="agent-credential-summary">{{ agentCredentialSummary(item) }}</p>
          <p v-if="item.note" class="m-0 mt-0.5 truncate text-[11px] text-txt2" :title="item.note">{{ item.note }}</p>
        </div>
        <div class="flex shrink-0 items-center gap-1">
          <AppButton size="sm" variant="ghost" :aria-label="k('uses')" :title="k('uses')" :data-testid="`agent-credential-uses-${item.id}`" @click="showUses(item)"><Icon name="history" :size="15" /></AppButton>
          <AppButton size="sm" variant="outline" :aria-label="t('pages.workspace.credentials.edit')" :title="t('pages.workspace.credentials.edit')" :data-testid="`agent-credential-edit-${item.id}`" data-editor-trigger @click="openEdit(item)"><Icon name="edit" :size="15" /></AppButton>
          <AppButton size="sm" variant="ghost" :disabled="!!removing[item.id]" :loading="!!removing[item.id]" :aria-label="t('pages.workspace.credentials.delete')" :title="t('pages.workspace.credentials.delete')" :data-testid="`agent-credential-delete-${item.id}`" @click="remove(item)"><Icon name="trash" :size="14" /></AppButton>
        </div>
      </article>
    </div>

    <CredentialEditorSurface :open="open" :title="editingItem ? k('editTitle', { name: editingItem.name }) : k('createTitle')" :width="600" :close-on-esc="!saving" trap-focus :close-label="t('common.buttons.close')" @close="close">
      <form class="flex min-w-0 flex-col gap-4" data-testid="agent-credential-form" @submit.prevent="save">
        <fieldset v-if="!editingItem" class="m-0 min-w-0 border-0 p-0">
          <legend class="label">{{ k('kindLabel') }}</legend>
          <div class="agent-kind-grid" role="radiogroup" :aria-label="k('kindLabel')">
            <button
              v-for="kind in AGENT_CREDENTIAL_KINDS"
              :key="kind.id"
              type="button"
              role="radio"
              class="agent-kind-option"
              :class="{ 'is-active': draft.kind === kind.id }"
              :aria-checked="draft.kind === kind.id"
              :tabindex="draft.kind === kind.id ? 0 : -1"
              :data-testid="`agent-credential-kind-${kind.id}`"
              @click="chooseKind(kind.id)"
            >
              <Icon :name="kind.icon" :size="16" :interactive="false" aria-hidden="true" />
              <span class="min-w-0"><span class="block text-[13px] font-semibold text-txt">{{ k(`kinds.${kind.id}.label`) }}</span><span class="block text-[11px] leading-4 text-txt3">{{ k(`kinds.${kind.id}.desc`) }}</span></span>
            </button>
          </div>
        </fieldset>
        <label class="block">
          <span class="label">{{ k('name') }}</span>
          <input v-model="draft.name" class="input w-full" maxlength="100" :placeholder="k('namePlaceholder')" :aria-invalid="errorField === 'name'" data-testid="agent-credential-name-input" />
        </label>
        <div v-if="!editingItem" class="block">
          <span class="label">{{ k('scope') }}</span>
          <div class="agent-scope" role="radiogroup" :aria-label="k('scope')">
            <button v-for="scope in (['workspace', 'personal'] as const)" :key="scope" type="button" role="radio" class="agent-scope-option" :class="{ 'is-active': draft.scope === scope }" :aria-checked="draft.scope === scope" :data-testid="`agent-credential-scope-${scope}`" @click="draft.scope = scope">{{ k(scope === 'workspace' ? 'scopeWorkspace' : 'scopePersonal') }}</button>
          </div>
          <p class="mb-0 mt-1 text-[11px] leading-4 text-txt3">{{ k('scopeHint') }}</p>
        </div>
        <p v-else class="m-0 text-[11px] text-txt3">{{ k('scopeFixed', { scope: k(draft.scope === 'personal' ? 'scopePersonal' : 'scopeWorkspace') }) }}</p>

        <template v-for="field in spec?.fields || []" :key="field.name">
          <div class="block">
            <label class="label" :for="`agent-credential-${field.name}`">{{ fieldLabel(field) }}<span v-if="!field.required" class="ml-1 font-normal text-txt3">{{ k('optional') }}</span></label>
            <div class="relative">
              <textarea
                v-if="field.multiline"
                :id="`agent-credential-${field.name}`"
                v-model="draft.values[field.name]"
                :rows="field.name === 'content' ? 8 : 4"
                class="agent-textarea"
                :class="{ 'font-mono': field.mono, 'agent-textarea--masked': field.secret && !revealed[field.name] }"
                :placeholder="fieldPlaceholder(field)"
                :disabled="draft.clear.includes(field.name)"
                :aria-invalid="errorField === field.name"
                spellcheck="false"
                autocomplete="off"
                :data-testid="`agent-credential-field-${field.name}`"
              />
              <input
                v-else
                :id="`agent-credential-${field.name}`"
                v-model="draft.values[field.name]"
                class="input w-full"
                :class="{ 'font-mono': field.mono, 'pr-10': field.secret }"
                :type="field.secret && !revealed[field.name] ? 'password' : 'text'"
                :placeholder="fieldPlaceholder(field)"
                :disabled="draft.clear.includes(field.name)"
                :aria-invalid="errorField === field.name"
                spellcheck="false"
                autocomplete="off"
                :data-testid="`agent-credential-field-${field.name}`"
              />
              <button v-if="field.secret" type="button" class="agent-reveal" :class="{ 'agent-reveal--area': field.multiline }" :aria-label="t(revealed[field.name] ? 'pages.workspace.credentials.hideSecret' : 'pages.workspace.credentials.showSecret')" @click="revealed[field.name] = !revealed[field.name]"><Icon :name="revealed[field.name] ? 'eye-off' : 'eye'" :size="14" /></button>
            </div>
            <p v-if="fieldHint(field)" class="mb-0 mt-1 text-[11px] leading-4 text-txt3">{{ fieldHint(field) }}</p>
            <label v-if="editingItem && field.secret && !field.required && storedSecrets.includes(field.name)" class="mt-1 flex items-center gap-1.5 text-[11px] text-txt2">
              <input type="checkbox" :checked="draft.clear.includes(field.name)" :data-testid="`agent-credential-clear-${field.name}`" @change="toggleClear(field.name, ($event.target as HTMLInputElement).checked)" />{{ k('clearSecret') }}
            </label>
          </div>
        </template>

        <label class="block">
          <span class="label">{{ k('note') }}<span class="ml-1 font-normal text-txt3">{{ k('optional') }}</span></span>
          <textarea v-model="draft.note" rows="2" maxlength="2000" class="agent-textarea" :placeholder="k('notePlaceholder')" data-testid="agent-credential-note" />
          <span class="mt-1 block text-[11px] leading-4 text-txt3">{{ k('noteHint') }}</span>
        </label>
        <label v-if="editingItem" class="flex items-center gap-2 text-[12px] text-txt2">
          <AppSwitch v-model="enabled" :aria-label="k('enabled')" data-testid="agent-credential-enabled" />{{ k('enabled') }}
        </label>
        <p class="agent-safety" data-testid="agent-credential-safety"><Icon name="lock" :size="13" class="mt-0.5 shrink-0" aria-hidden="true" />{{ k('safety') }}</p>
        <p v-if="formError" class="m-0 text-[12px] text-err" role="alert" data-testid="agent-credential-error">{{ formError }}</p>
        <button type="submit" class="hidden" tabindex="-1" aria-hidden="true" />
      </form>
      <template #footer>
        <AppButton variant="ghost" :disabled="saving" @click="close">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton variant="primary" :disabled="!ready || saving" :loading="saving" data-testid="agent-credential-save" @click="save">{{ k('save') }}</AppButton>
      </template>
    </CredentialEditorSurface>

    <AppModal :open="!!usesFor" :title="k('usesTitle', { name: usesFor?.name || '' })" :width="520" close-on-esc :close-label="t('common.buttons.close')" @close="usesFor = null">
      <p v-if="usesLoading" class="m-0 text-[13px] text-txt3">{{ t('common.loading.inProgress') }}</p>
      <p v-else-if="!uses.length" class="m-0 text-[13px] text-txt3" data-testid="agent-credential-uses-empty">{{ k('usesEmpty') }}</p>
      <ul v-else class="m-0 flex list-none flex-col gap-2 p-0" data-testid="agent-credential-uses">
        <li v-for="(use, i) in uses" :key="i" class="agent-use">
          <span class="text-[12px] text-txt">{{ fmtTime(use.at) }}</span>
          <span class="text-[12px] text-txt2">{{ use.actor || k('usesSystem') }} · {{ k(`usesTool.${use.tool === 'get_totp' ? 'totp' : 'use'}`) }}</span>
          <span v-if="use.runId" class="truncate font-mono text-[11px] text-txt3" :title="use.runId">{{ use.runId }}<template v-if="use.nodeId"> · {{ use.nodeId }}</template></span>
        </li>
      </ul>
      <template #footer>
        <AppButton variant="ghost" @click="usesFor = null">{{ t('common.buttons.close') }}</AppButton>
      </template>
    </AppModal>
  </section>
</template>

<style scoped>
.agent-credentials { overflow: hidden; margin-top: 24px; border: 1px solid rgb(var(--c-line)); border-radius: 12px; background: rgb(var(--c-surface)); }
.agent-credentials-heading { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 12px 20px; border-bottom: 1px solid rgb(var(--c-line) / .8); }
.agent-credentials-count { border-radius: 999px; padding: 0 7px; background: rgb(var(--c-elevated)); color: rgb(var(--c-txt3)); font-size: 11px; line-height: 18px; font-variant-numeric: tabular-nums; }
.agent-credentials-hint { margin: 0; padding: 10px 20px 0; color: rgb(var(--c-txt3)); font-size: 12px; line-height: 18px; }
.agent-credentials-empty { margin: 0; padding: 14px 20px 18px; color: rgb(var(--c-txt3)); font-size: 13px; }
.agent-credentials-list { padding: 6px 0; }
.agent-credential-row { display: flex; align-items: center; gap: 12px; padding: 12px 20px; }
.agent-credential-row + .agent-credential-row { border-top: 1px solid rgb(var(--c-line) / .6); }
.agent-credential-icon { display: flex; width: 32px; height: 32px; flex: none; align-items: center; justify-content: center; border-radius: 9px; background: rgb(var(--c-accent) / .08); color: rgb(var(--c-accent-2)); }
.agent-credential-tag { border-radius: 999px; padding: 0 7px; background: rgb(var(--c-elevated)); color: rgb(var(--c-txt2)); font-size: 11px; line-height: 18px; }
.agent-credential-tag--personal { background: rgb(var(--c-accent) / .1); color: rgb(var(--c-accent-2)); }
.agent-credential-tag--off { color: rgb(var(--c-txt3)); }
.agent-kind-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.agent-kind-option { display: flex; align-items: flex-start; gap: 10px; border: 1px solid rgb(var(--c-line)); border-radius: 10px; padding: 10px 12px; background: rgb(var(--c-base)); color: rgb(var(--c-txt2)); text-align: left; transition: border-color .15s, background .15s; }
.agent-kind-option:hover { border-color: rgb(var(--c-accent) / .4); }
.agent-kind-option.is-active { border-color: rgb(var(--c-accent)); background: rgb(var(--c-accent) / .06); color: rgb(var(--c-accent-2)); }
.agent-scope { display: inline-flex; gap: 2px; border: 1px solid rgb(var(--c-line)); border-radius: 9px; padding: 2px; background: rgb(var(--c-base)); }
.agent-scope-option { border-radius: 7px; padding: 4px 12px; color: rgb(var(--c-txt2)); font-size: 12px; }
.agent-scope-option.is-active { background: rgb(var(--c-accent) / .1); color: rgb(var(--c-accent-2)); font-weight: 600; }
.agent-textarea { display: block; width: 100%; min-width: 0; resize: vertical; border: 1px solid rgb(var(--c-line)); border-radius: 8px; padding: 8px 12px; background: rgb(var(--c-base)); color: rgb(var(--c-txt)); font-size: 12px; outline: none; }
.agent-textarea:focus { border-color: rgb(var(--c-accent)); box-shadow: 0 0 0 2px rgb(var(--c-accent) / .15); }
.agent-textarea--masked { -webkit-text-security: disc; }
.agent-reveal { position: absolute; top: 50%; right: 8px; transform: translateY(-50%); color: rgb(var(--c-txt3)); }
.agent-reveal--area { top: 8px; transform: none; }
.agent-safety { display: flex; gap: 6px; margin: 0; border-radius: 8px; padding: 8px 10px; background: rgb(var(--c-elevated)); color: rgb(var(--c-txt2)); font-size: 11px; line-height: 17px; }
.agent-use { display: flex; flex-direction: column; gap: 2px; border: 1px solid rgb(var(--c-line) / .8); border-radius: 8px; padding: 8px 10px; }
@media (max-width: 560px) { .agent-kind-grid { grid-template-columns: minmax(0, 1fr); } }
</style>
