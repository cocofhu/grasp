/**
 * Agent Studio view: Agent tree / draft / selection / panel orchestration.
 */
import { ref, computed, watch, nextTick, onMounted, onBeforeUnmount, toValue, type MaybeRefOrGetter } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { studioTabFromQuery, type StudioTab } from './agentStudioTabs'
import { api } from '@plugins/agent/web/contracts/client'
import type { Agent, InstallationAgentsImportResult } from '@/plugins/api/transport/apiTypes'
import { createListRequestSeq, httpStatusOf } from '@/plugins/api/shared/listRequestSeq'
import { useBreakpoint } from '@/plugins/api/composables/useBreakpoint'
import { useInstallationContext } from '@plugins/identity/web/contracts/useInstallationContext'
import { downloadZip } from '@/plugins/api/shared/downloadZip'
import { validateAgentName, normalizeAgentName } from './agentIO'
import { fitsAgentFiles } from './skillUploads'
import { useAgentImport } from './useAgentImport'
import { hydrateStudioDraft, type AgentStudioDraft as Draft } from './agentStudioDraft'
import { useStudioPersistence } from './useStudioPersistence'
import { capabilityIssueKey, validateCapabilities } from '../../contracts/agentCapabilities'

export function useAgentStudio(opts?: {
  embedded?: boolean | MaybeRefOrGetter<boolean>
}) {
const { t } = useI18n()
const { isMobile } = useBreakpoint()
const route = useRoute()
const router = useRouter()

const { ensureLoaded: loadInstallation } = useInstallationContext()
const embedded = computed(() => toValue(opts?.embedded) === true)
function filterAgentsByScope(list: Agent[] | null | undefined): Agent[] { return list || [] }

const agentNameEl = ref<HTMLElement | null>(null)
const agentNameTruncated = ref(false)
const showFullNameTip = ref(false)
const fullNameTipStyle = ref<Record<string, string>>({})
function closeFullNameTip() {
  showFullNameTip.value = false
}

/** Narrow-screen Agent tree bottom sheet (≈70vh). */
const showSidebarSheet = ref(false)

type LeaveConfirmCfg = {
  title: string
  message: string
  saveText: string
  discardText: string
  /** Return true only when leave may proceed (e.g. save succeeded). */
  onSave: () => boolean | Promise<boolean>
  onDiscard: () => void
  onCancel?: () => void
}
const leaveConfirmCfg = ref<LeaveConfirmCfg | null>(null)

const agents = ref<Agent[]>([])
const activeName = ref('')
const draft = ref<Draft | null>(null)
const {
  dirty, changed, saving, justSaved, autoError, retrySettings, invalidJson, envError,
  waitForWrites, saveAll, saveMcp: persistMcp,
} = useStudioPersistence(draft, agents)
const tab = ref<StudioTab>('instructions')
/** Skip one URL write while applying deep-link query on load. */
let applyingStudioQuery = false

function syncStudioQuery() {
  if (applyingStudioQuery) return
  const useStudioTabKey = embedded.value
  const next: Record<string, unknown> = useStudioTabKey ? { ...route.query } : {}
  if (activeName.value) next.agent = activeName.value
  else if (useStudioTabKey) delete next.agent

  // Never overwrite the host page's `tab` query.
  if (tab.value !== 'instructions') next.studioTab = tab.value
  else delete next.studioTab

  const curAgent = typeof route.query.agent === 'string' ? route.query.agent : ''
  const curTab = typeof route.query.studioTab === 'string' ? route.query.studioTab : ''
  const nextTab = typeof next.studioTab === 'string' ? next.studioTab : ''
  if (
    curAgent === (typeof next.agent === 'string' ? next.agent : '') &&
    curTab === nextTab
  ) {
    return
  }
  void router.replace({ query: next as typeof route.query })
}

const loading = ref(true)
const hasInitialLoaded = ref(false)
const loadFailed = ref(false)
const loadDenied = ref(false)
const studioSeq = createListRequestSeq()
const error = ref('')
const initialLoading = computed(() => loading.value && !hasInitialLoaded.value)
const showRefreshProgress = computed(
  () => loading.value && hasInitialLoaded.value && agents.value.length > 0,
)

const toastMsg = ref('')
let toastTimer: ReturnType<typeof setTimeout> | null = null

// generic dialogs
type PromptCfg = {
  title: string
  label: string
  placeholder?: string
  /** Soft info line (e.g. rename cascade hint); not a warning. */
  hint?: string
  /** When true, show green "valid" feedback after write-rule checks pass. */
  showValidHint?: boolean
  validate: (v: string) => string
  submit: (v: string) => void | Promise<void>
}
const promptCfg = ref<PromptCfg | null>(null)
const promptValue = ref('')
const promptError = ref('')
const promptOkMsg = ref('')
const promptCanSubmit = computed(() => {
  if (!promptCfg.value) return false
  const v = promptValue.value
  if (!v.trim()) return false
  return !promptCfg.value.validate(v)
})

function refreshPromptFeedback() {
  const c = promptCfg.value
  if (!c) {
    promptError.value = ''
    promptOkMsg.value = ''
    return
  }
  const v = promptValue.value
  if (!v.trim()) {
    promptError.value = ''
    promptOkMsg.value = ''
    return
  }
  const err = c.validate(v)
  if (err) {
    promptError.value = err
    promptOkMsg.value = ''
  } else {
    promptError.value = ''
    promptOkMsg.value = c.showValidHint ? t('pages.agentStudio.dialogs.nameValid') : ''
  }
}
type ConfirmCfg = { title: string; message: string; confirmText?: string; danger?: boolean; ok: () => void | Promise<void> }
const confirmCfg = ref<ConfirmCfg | null>(null)

const showUnsavedExport = ref(false)
const exporting = ref(false)
const showBundleSecrets = ref(false)
const pendingBundleExport = ref(false)


async function onBundleImported(_result: InstallationAgentsImportResult) {
  try {
    const list = await api.listAgents()
    agents.value = filterAgentsByScope(list)
    agents.value.sort((a, b) => a.name.localeCompare(b.name))
    const a = agents.value.find((x) => x.name === activeName.value)
    if (a) {
      const loaded = hydrateStudioDraft(a)
      draft.value = loaded
    } else {
      selectFirstAgent()
    }
  } catch (e: any) {
    error.value = String(e?.message || e)
  }
}

const agentImport = useAgentImport({
  dirty: () => dirty.value,
  agentNames: () => agents.value.map((a) => a.name),
  onImported: (agent) => {
    const i = agents.value.findIndex((a) => a.name === agent.name)
    if (i >= 0) agents.value[i] = agent
    else {
      agents.value.push(agent)
      agents.value.sort((a, b) => a.name.localeCompare(b.name))
    }
    select(agent.name)
  },
  onBundleImported,
})
const {
  fileInput: importFileInput,
  showDiscardConfirm: showImportDiscardConfirm,
  showConflict: showImportConflict,
  showImportError: showImportErrorModal,
  importError: importErrorMessage,
  conflictName: importConflictName,
  conflictAction: importConflictAction,
  renameValue: importRenameValue,
  renameError: importRenameError,
  showBatchConflict,
  batchConflictNames,
  triggerImport,
  onDiscardCancel: onImportDiscardCancel,
  onDiscardConfirm: onImportDiscardConfirm,
  handleFileChange: onImportFileChange,
  selectConflict: selectImportConflict,
  closeConflict: closeImportConflict,
  confirmConflict: confirmImportConflict,
  closeBatchConflict,
  confirmBatchRename,
  confirmBatchOverwrite,
} = agentImport

watch(isMobile, (mobile) => {
  if (!mobile) {
    showSidebarSheet.value = false
    closeFullNameTip()
  }
  nextTick(measureAgentNameTruncation)
})

const treeNodes = computed(() => agents.value.map(({ name, icon }) => ({ id: name, label: name, agentIcon: icon })))
const activeTreeKey = activeName
function onTreeSelect(key: string) { chooseAgent(key) }
function onSheetTreeSelect(key: string) { chooseAgentFromSheet(key) }

function selectFirstAgent(opts?: { tab?: StudioTab; skipQuerySync?: boolean }) {
  const first = treeNodes.value[0]
  if (first) select(first.id, opts)
}

function openSidebarSheet() {
  closeFullNameTip()
  showSidebarSheet.value = true
}

function closeSidebarSheet() {
  showSidebarSheet.value = false
}

const studioTabLabel = computed(() => t('pages.agentStudio.tabs.' + tab.value))
function showToast(msg: string) {
  toastMsg.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => {
    toastMsg.value = ''
  }, 2800)
}

function discardUnsavedChanges() {
  const a = agents.value.find((x) => x.name === activeName.value)
  if (!a) return
  const loaded = hydrateStudioDraft(a)
  draft.value = loaded
  error.value = ''
}

function requestStudioTab(next: StudioTab) {
  if (next === tab.value) return
  tab.value = next
  syncStudioQuery()
}

async function leaveConfirmSave() {
  const c = leaveConfirmCfg.value
  if (!c) return
  try {
    const ok = await c.onSave()
    if (!ok) return
  } catch (e: any) {
    error.value = String(e?.message || e)
    return
  }
  // onSave/onDiscard may chain a follow-up prompt; only close the one that was answered.
  if (leaveConfirmCfg.value === c) leaveConfirmCfg.value = null
}

function leaveConfirmDiscard() {
  const c = leaveConfirmCfg.value
  if (!c || saving.value) return
  c.onDiscard()
  if (leaveConfirmCfg.value === c) leaveConfirmCfg.value = null
}

function leaveConfirmCancel() {
  if (saving.value) return
  leaveConfirmCfg.value?.onCancel?.()
  leaveConfirmCfg.value = null
}
async function load() {
  const localSeq = studioSeq.beginListRequest()
  const keepStale = agents.value.length > 0
  loading.value = true
  error.value = ''
  loadFailed.value = false
  loadDenied.value = false
  try {
    const [list] = await Promise.all([api.listAgents(), loadInstallation()])
    if (!studioSeq.isCurrentSeq(localSeq)) return
    agents.value = filterAgentsByScope(list)
    applyingStudioQuery = true
    try {
      const qAgent = typeof route.query.agent === 'string' ? route.query.agent.trim() : ''
      const qTab = studioTabFromQuery(route.query.studioTab)
      if (qAgent && agents.value.some((a) => a.name === qAgent)) {
        select(qAgent, { tab: qTab, skipQuerySync: true })
      } else if (!activeName.value) {
        selectFirstAgent({ tab: qTab, skipQuerySync: true })
      }
    } finally {
      applyingStudioQuery = false
    }
    syncStudioQuery()
  } catch (e: any) {
    if (!studioSeq.isCurrentSeq(localSeq)) return
    if (keepStale) return
    error.value = String(e?.message || e)
    agents.value = []
    const status = httpStatusOf(e)
    loadDenied.value = status === 403
    loadFailed.value = status !== 403
  } finally {
    if (!studioSeq.isCurrentSeq(localSeq)) return
    loading.value = false
    hasInitialLoaded.value = true
  }
}

function select(
  name: string,
  opts?: { tab?: StudioTab; skipQuerySync?: boolean },
) {
  const a = agents.value.find((x) => x.name === name)
  if (!a) return
  activeName.value = name
  error.value = ''
  const loaded = hydrateStudioDraft(a)
  draft.value = loaded
  tab.value = opts?.tab ?? 'instructions'
  leaveConfirmCfg.value = null
  if (!opts?.skipQuerySync) syncStudioQuery()
}

/** User-initiated switch: the next Agent opens on the same tab. */
function selectKeepingTab(name: string) {
  select(name, { tab: tab.value })
}

function confirmLeave(next: () => void, switching = false, cancel?: () => void) {
  leaveConfirmCfg.value = {
    title: t('pages.agentStudio.dialogs.leaveUnsavedTitle'),
    message: t(switching ? 'pages.agentStudio.dialogs.leaveUnsavedSwitchMessage' : 'pages.agentStudio.dialogs.leaveMessage', { name: activeName.value }),
    saveText: t(switching ? 'pages.agentStudio.dialogs.saveAndSwitch' : 'pages.agentStudio.dialogs.saveContinue'),
    discardText: t(switching ? 'pages.agentStudio.dialogs.discardAndSwitch' : 'pages.agentStudio.dialogs.discardContinue'),
    onSave: async () => {
      if (!await save() || dirty.value) return false
      next()
      return true
    },
    onDiscard: next,
    onCancel: cancel,
  }
}

async function chooseAgent(name: string) {
  if (name === activeName.value) return closeSidebarSheet()
  if (saving.value) await waitForWrites()
  const proceed = () => {
    selectKeepingTab(name)
    closeSidebarSheet()
  }
  if (dirty.value) confirmLeave(proceed, true)
  else proceed()
}

const chooseAgentFromSheet = chooseAgent

// Tab query changes keep the same draft. A different settings page unmounts it.
const removeLeaveGuard = router.beforeEach(async (to, from) => {
  if (to.path === from.path) return
  if (saving.value) await waitForWrites()
  if (!dirty.value) return
  if (leaveConfirmCfg.value) return false
  return new Promise<boolean>(resolve => confirmLeave(() => resolve(true), false, () => resolve(false)))
})

function beforeUnload(event: BeforeUnloadEvent) {
  event.preventDefault()
  event.returnValue = true
}
watch(() => dirty.value || saving.value, (guard, _, onCleanup) => {
  if (!guard) return
  window.addEventListener('beforeunload', beforeUnload)
  onCleanup(() => window.removeEventListener('beforeunload', beforeUnload))
}, { flush: 'sync' })

const inputProblem = computed(() => {
  const invalid = invalidJson.value.mcp !== undefined ? 'mcp' : invalidJson.value.env !== undefined ? 'env' : null
  if (invalid) return {
    tab: invalid,
    message: t('pages.agentStudio.invalidJson', { tab: t('pages.agentStudio.tabs.' + invalid) }),
  } as const
  return envError.value ? { tab: 'env', message: t(envError.value) } as const : null
})
watch(inputProblem, (_, previous) => {
  if (previous?.message === error.value) error.value = ''
})

async function save() {
  // Validate and capture this edit now. The persistence queue orders the PUTs.
  if (!dirty.value) return false
  if (inputProblem.value) {
    requestStudioTab(inputProblem.value.tab)
    error.value = inputProblem.value.message
    return false
  }
  if (draft.value && !fitsAgentFiles(draft.value.files)) {
    error.value = t('pages.agentStudio.library.uploadLimit')
    return false
  }
  const capsIssue = draft.value?.capabilities ? validateCapabilities(draft.value.capabilities) : null
  if (capsIssue) {
    error.value = t('pages.agentStudio.capabilities.invalid', {
      reason: t(capabilityIssueKey(capsIssue), { value: capsIssue.value ?? '' }),
    })
    tab.value = 'capabilities'
    syncStudioQuery()
    return false
  }
  error.value = ''
  try {
    return await saveAll()
  } catch (e: any) {
    error.value = String(e?.message || e)
    return false
  }
}

async function saveMcp(services: Draft['mcp']) {
  const saved = await persistMcp(services)
  if (saved && dirty.value) showToast(t('pages.agentStudio.mcp.saved'))
  return saved
}

async function reloadAgentFromServer(name: string) {
  try {
    const fresh = await api.getAgent(name)
    const i = agents.value.findIndex((x) => x.name === name)
    if (i >= 0) agents.value[i] = fresh
    if (activeName.value === name) {
      const loaded = hydrateStudioDraft(fresh)
      draft.value = loaded
    }
  } catch (e: any) {
    error.value = String(e?.message || e)
  }
}

async function doExport(name: string) {
  exporting.value = true
  error.value = ''
  try {
    const blob = await api.exportAgent(name)
    downloadZip(blob, `${name}.zip`)
    showToast(t('pages.agentStudio.exportImport.exportSuccess', { name }))
  } catch (e: any) {
    error.value = String(e?.message || e)
  } finally {
    exporting.value = false
  }
}

function triggerExport() {
  if (!activeName.value || exporting.value) return
  pendingBundleExport.value = false
  if (dirty.value) {
    showUnsavedExport.value = true
    return
  }
  void doExport(activeName.value)
}

function cancelUnsavedExport() {
  showUnsavedExport.value = false
  pendingBundleExport.value = false
}

async function discardAndExport() {
  showUnsavedExport.value = false
  if (pendingBundleExport.value) {
    showBundleSecrets.value = true
    return
  }
  if (!activeName.value) return
  await doExport(activeName.value)
}

async function saveThenExport() {
  const ok = await save()
  if (!ok) return
  showUnsavedExport.value = false
  if (pendingBundleExport.value) {
    showBundleSecrets.value = true
    return
  }
  if (activeName.value) await doExport(activeName.value)
}

function onExportInstallation() {
  if (exporting.value) return
  pendingBundleExport.value = true
  if (dirty.value) {
    showUnsavedExport.value = true
    return
  }
  showBundleSecrets.value = true
}

function cancelBundleSecrets() {
  showBundleSecrets.value = false
  pendingBundleExport.value = false
}

async function confirmBundleSecrets() {
  const pending = pendingBundleExport.value
  showBundleSecrets.value = false
  pendingBundleExport.value = false
  if (!pending || exporting.value) return
  exporting.value = true
  error.value = ''
  try {
    const { blob, filename } = await api.exportInstallationAgents()
    downloadZip(blob, filename)
    const base = filename.replace(/\.zip$/i, '')
    showToast(t('pages.agentStudio.exportImport.bundleExportSuccess', { name: base }))
  } catch (e: any) {
    error.value = String(e?.message || e)
  } finally {
    exporting.value = false
  }
}

function onImportInstallation() {
  triggerImport()
}

const showCreateWizard = ref(false)
async function openCreateAgent() {
  if (saving.value) await waitForWrites()
  if (!dirty.value) {
    showCreateWizard.value = true
    return
  }
  confirmLeave(() => { showCreateWizard.value = true })
}

function onWizardCreated(created: Agent) {
  agents.value.push(created)
  agents.value.sort((a, b) => a.name.localeCompare(b.name))
  select(created.name)
  showToast(t('pages.agentStudio.wizard.createdToast', { name: created.name }))
}

function openRenameAgent(name: string) {
  promptValue.value = name
  promptError.value = ''
  promptOkMsg.value = ''
  promptCfg.value = {
    title: t('pages.agentStudio.dialogs.renameTitle'),
    label: t('pages.agentStudio.dialogs.renameLabel'),
    hint: t('pages.agentStudio.dialogs.renameCascadeHint'),
    showValidHint: true,
    validate: (v) => {
      const code = validateAgentName(v)
      if (code === 'required') return t('pages.agentStudio.dialogs.nameRequired')
      if (code === 'invalid') return t('pages.agentStudio.dialogs.nameInvalid')
      const normalized = normalizeAgentName(v)
      if (normalized !== name && agents.value.some((a) => a.name === normalized)) {
        return t('pages.agentStudio.dialogs.nameExists')
      }
      return ''
    },
    submit: async (v) => {
      const normalized = normalizeAgentName(v)
      if (normalized === name) return
      if (saving.value) await waitForWrites()
      const agent = await api.renameAgent(name, normalized)
      const wasActive = activeName.value === name
      agents.value = agents.value.filter((a) => a.name !== name)
      agents.value.push(agent)
      agents.value.sort((a, b) => a.name.localeCompare(b.name))
      // Only the agent currently open should follow the new name. Selecting
      // any other row would replace the open draft.
      if (wasActive && draft.value) {
        activeName.value = draft.value.name = agent.name
        syncStudioQuery()
      }
      showToast(t('pages.agentStudio.dialogs.renameSuccess'))
    },
  }
  refreshPromptFeedback()
}

function confirmDeleteAgent(name: string) {
  confirmCfg.value = {
    title: t('pages.agentStudio.dialogs.deleteAgentTitle'),
    message: t('pages.agentStudio.dialogs.deleteAgentMessage', { name }),
    confirmText: t('pages.agentStudio.dialogs.delete'),
    danger: true,
    ok: async () => {
      if (saving.value) await waitForWrites()
      await api.deleteAgent(name)
      agents.value = agents.value.filter((a) => a.name !== name)
      // Clear selection when the open agent is removed; do not auto-select the next one.
      if (activeName.value === name) {
        activeName.value = ''
        draft.value = null
      }
    },
  }
}

async function promptOk() {
  const c = promptCfg.value
  if (!c) return
  const v = normalizeAgentName(promptValue.value)
  const err = c.validate(promptValue.value)
  if (err) {
    promptError.value = err
    promptOkMsg.value = ''
    return
  }
  try {
    await c.submit(v)
    promptCfg.value = null
  } catch (e: any) {
    promptError.value = String(e?.message || e)
    promptOkMsg.value = ''
  }
}

async function confirmOk() {
  const c = confirmCfg.value
  if (!c) return
  try {
    await c.ok()
  } catch (e: any) {
    error.value = String(e?.message || e)
  }
  // ok() may chain a follow-up confirm; only close the one that was confirmed.
  if (confirmCfg.value === c) confirmCfg.value = null
}

// --- working-dir file operations ------------------------------------------
function measureAgentNameTruncation() {
  const el = agentNameEl.value
  if (!el) {
    agentNameTruncated.value = false
    return
  }
  agentNameTruncated.value = el.scrollWidth > el.clientWidth + 1
}

function placeFullNameTip() {
  const el = agentNameEl.value
  if (!el || !showFullNameTip.value) return
  const rect = el.getBoundingClientRect()
  const margin = 12
  fullNameTipStyle.value = {
    top: `${Math.round(rect.bottom + 8)}px`,
    left: `${margin}px`,
    right: `${margin}px`,
  }
}

function onAgentNameClick() {
  measureAgentNameTruncation()
  if (!agentNameTruncated.value) return openSidebarSheet()
  showFullNameTip.value = !showFullNameTip.value
  if (showFullNameTip.value) nextTick(placeFullNameTip)
}

function onChromeReposition() {
  if (showFullNameTip.value) placeFullNameTip()
}

function onChromeKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  closeFullNameTip()
}

watch(activeName, () => {
  closeFullNameTip()
  nextTick(measureAgentNameTruncation)
})

onMounted(() => {
  load()
  document.addEventListener('keydown', onChromeKeydown)
  window.addEventListener('resize', onChromeReposition)
  window.addEventListener('scroll', onChromeReposition, true)
  nextTick(measureAgentNameTruncation)
})

onBeforeUnmount(() => {
  removeLeaveGuard()
  leaveConfirmCfg.value?.onCancel?.()
  document.removeEventListener('keydown', onChromeKeydown)
  window.removeEventListener('resize', onChromeReposition)
  window.removeEventListener('scroll', onChromeReposition, true)
  if (toastTimer) clearTimeout(toastTimer)
})

  return {
  t,
  isMobile,
  route,
  router,
  justSaved,
  reloadAgentFromServer,
  agentNameEl,
  agentNameTruncated,
  showFullNameTip,
  fullNameTipStyle,
  closeFullNameTip,
  showSidebarSheet,
  openSidebarSheet,
  closeSidebarSheet,
  leaveConfirmCfg,
  agents,
  treeNodes,
  activeTreeKey,
  onTreeSelect,
  onSheetTreeSelect,
  activeName,
  draft,
  tab,
  loading,
  hasInitialLoaded,
  loadFailed,
  loadDenied,
  error,
  saving,
  initialLoading,
  showRefreshProgress,
  toastMsg,
  promptCfg,
  promptValue,
  promptError,
  promptOkMsg,
  promptCanSubmit,
  refreshPromptFeedback,
  confirmCfg,
  showUnsavedExport,
  exporting,
  showBundleSecrets,
  pendingBundleExport,
  importFileInput,
  showImportDiscardConfirm,
  showImportConflict,
  showImportErrorModal,
  importErrorMessage,
  importConflictName,
  importConflictAction,
  importRenameValue,
  importRenameError,
  showBatchConflict,
  batchConflictNames,
  triggerImport,
  onImportDiscardCancel,
  onImportDiscardConfirm,
  onImportFileChange,
  selectImportConflict,
  closeImportConflict,
  confirmImportConflict,
  closeBatchConflict,
  confirmBatchRename,
  confirmBatchOverwrite,
  dirty,
  changed,
  autoError,
  retrySettings,
  invalidJson,
  studioTabLabel,
  showToast,
  discardUnsavedChanges,
  requestStudioTab,
  leaveConfirmSave,
  leaveConfirmDiscard,
  leaveConfirmCancel,
  load,
  select,
  chooseAgent,
  chooseAgentFromSheet,
  save,
  saveMcp,
  triggerExport,
  cancelUnsavedExport,
  discardAndExport,
  saveThenExport,
  onExportInstallation,
  cancelBundleSecrets,
  confirmBundleSecrets,
  onImportInstallation,
  showCreateWizard,
  openCreateAgent,
  onWizardCreated,
  openRenameAgent,
  confirmDeleteAgent,
  promptOk,
  confirmOk,
  onAgentNameClick,
  }
}
