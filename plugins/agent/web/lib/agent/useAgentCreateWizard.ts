import { ensureModelCatalogEvents, modelCatalogRevision } from '@/plugins/api/transport/modelCatalogEvents'
/** Agent creation binds one saved model configuration. */
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/agent/web/contracts/client'
import type { Agent, ModelConfiguration } from '@/plugins/api/transport/apiTypes'
import { WIZARD_STEPS, applyAcpBackend, assembleCreatePayload, buildReviewSummary, freshDraft, hasPathDeps, validateBasics, type WizardBackendId, type WizardDraft, type WizardStepId } from './agentCreateWizard'
import { useRoutingCopy } from '../../contracts/modelRouting'
export interface AgentCreateWizardProps { open: boolean; existingNames: string[] }
export type AgentCreateWizardEmit = { (e: 'close'): void; (e: 'created', agent: Agent): void }
export function useAgentCreateWizard(props: AgentCreateWizardProps, emit: AgentCreateWizardEmit) {
  const { t } = useI18n()
  const c = useRoutingCopy()
  const draft = ref<WizardDraft>(freshDraft())
  const nameError = ref(''); const creating = ref(false); const createError = ref('')
  const pendingAcp = ref<WizardBackendId | null>(null); const showAcpConfirm = ref(false); const stepAnimKey = ref(0)
  const modelConfigurations = ref<ModelConfiguration[]>([])
  const currentStep = computed(() => WIZARD_STEPS[draft.value.step]!)
  const progressPct = computed(() => ((draft.value.step + 1) / WIZARD_STEPS.length) * 100)
  const authConfigured = computed(() => !!draft.value.modelBinding?.configurationId)
  const showAuthReminder = computed(() => !authConfigured.value)
  const headSub = computed(() => t(`pages.agentStudio.wizard.head.${currentStep.value.id === 'review' ? 'review' : currentStep.value.id === 'basics' ? 'basics' : 'optional'}`))
  const reviewItems = computed(() => {
    const configuration = modelConfigurations.value.find((row) => row.id === draft.value.modelBinding?.configurationId)
    return buildReviewSummary(draft.value, { model: configuration?.name || draft.value.modelBinding?.configurationId })
  })
  async function loadOptions() {
    try { modelConfigurations.value = (await api.listModelConfigurations()).items }
    catch { modelConfigurations.value = [] }
  }
  onMounted(loadOptions)
  ensureModelCatalogEvents()
  watch(modelCatalogRevision, loadOptions)
  watch(() => props.open, (open) => { if (open) { draft.value = freshDraft(); nameError.value = ''; createError.value = ''; creating.value = false; pendingAcp.value = null; showAcpConfirm.value = false; stepAnimKey.value++; void loadOptions(); void nextTick(() => document.getElementById('wiz-name-input')?.focus()) } })
  function close() { if (!creating.value) emit('close') }
  function markConfigured(step: WizardStepId) { delete draft.value.skipped[step] }
  function selectAcp(id: WizardBackendId) {
    if (id === draft.value.acpBackend) return
    if (hasPathDeps(draft.value)) { pendingAcp.value = id; showAcpConfirm.value = true; return }
    applyAcpBackend(draft.value, id); markConfigured('acp')
  }
  function confirmAcpSwitch() { if (pendingAcp.value) applyAcpBackend(draft.value, pendingAcp.value); pendingAcp.value = null; showAcpConfirm.value = false; markConfigured('acp') }
  function cancelAcpSwitch() { pendingAcp.value = null; showAcpConfirm.value = false }
  function goPrev() { if (draft.value.step && !creating.value) { draft.value.step--; stepAnimKey.value++ } }
  function validateName() {
    const error = validateBasics(draft.value, props.existingNames)
    nameError.value = error ? t(`pages.agentStudio.dialogs.${error === 'required' ? 'nameRequired' : error === 'invalid' ? 'nameInvalid' : 'nameExists'}`) : ''
    return !error
  }
  function validModel() {
    const selected = modelConfigurations.value.find((row) => row.id === draft.value.modelBinding?.configurationId && row.state === 'active')
    if (!selected) { createError.value = c.value.missingConfiguration; return false }
    if (selected.backend !== draft.value.acpBackend) { createError.value = c.value.configurationBackendMismatch; return false }
    createError.value = ''; return true
  }
  async function submitCreate() {
    if (!validateName()) { draft.value.step = 0; stepAnimKey.value++; return }
    if (!validModel()) { draft.value.step = 1; stepAnimKey.value++; return }
    creating.value = true; createError.value = ''
    try { const created = await api.createAgent(assembleCreatePayload(draft.value)); emit('created', created); emit('close') }
    catch (cause) { createError.value = String((cause as Error).message || cause) }
    finally { creating.value = false }
  }
  function goNext() { if (creating.value || (currentStep.value.id === 'basics' && !validateName()) || (currentStep.value.id === 'acp' && !validModel())) return; if (currentStep.value.id === 'review') { void submitCreate(); return }; markConfigured(currentStep.value.id); draft.value.step++; stepAnimKey.value++ }
  function chipClass(kind: string) { return kind === 'ok' ? 'border-ok/35 bg-ok/10 text-ok' : 'border-line bg-elevated text-txt3' }
  return { t, draft, nameError, creating, createError, showAcpConfirm, stepAnimKey, currentStep, progressPct, reviewItems, showAuthReminder, headSub, close, selectAcp, confirmAcpSwitch, cancelAcpSwitch, goPrev, goNext, submitCreate, chipClass, WIZARD_STEPS }
}
