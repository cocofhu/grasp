<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AgentSwitcher from '../components/agent/AgentSwitcher.vue'
import AgentChoice from '../components/agent/AgentChoice.vue'
import StudioTabStrip from '../components/agent/StudioTabStrip.vue'
import ResourceList from '@/components/ui/ResourceList.vue'
import MarkdownViewToggle from '../components/agent/MarkdownViewToggle.vue'
import AgentInstructionsPanel from '../components/agent/AgentInstructionsPanel.vue'
import AgentSkillsPanel from '../components/agent/AgentSkillsPanel.vue'
import AgentWorkspaceHistoryPanel from '../components/agent/AgentWorkspaceHistoryPanel.vue'
import { STUDIO_TABS } from '../lib/agent/agentStudioTabs'
import AgentMcpPanel from '../components/agent/AgentMcpPanel.vue'
import AgentEnvPanel from '../components/agent/AgentEnvPanel.vue'
import AgentCapabilitiesPanel from '../components/agent/AgentCapabilitiesPanel.vue'
import AgentMetaPanel from '../components/agent/AgentMetaPanel.vue'
import AgentCreateWizard from '../components/agent/AgentCreateWizard.vue'
import AgentIconPicker from '../components/agent/AgentIconPicker.vue'
import { useAgentStudio } from '../lib/agent/useAgentStudio'

const props = defineProps<{ embedded?: boolean }>()
const {
  t,
  isMobile,
  justSaved,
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
  save,
  saveMcp,
  reloadAgentFromServer,
  triggerExport,
  cancelUnsavedExport,
  discardAndExport,
  saveThenExport,
  onExportInstallation,
  cancelBundleSecrets,
  confirmBundleSecrets,
  showCreateWizard,
  openCreateAgent,
  onWizardCreated,
  openRenameAgent,
  confirmDeleteAgent,
  promptOk,
  confirmOk,
  onAgentNameClick,
} = useAgentStudio({ embedded: () => !!props.embedded })

const showHistory = ref(false)
const instructions = ref<InstanceType<typeof AgentInstructionsPanel>>()
const instructionEditor = computed(() => instructions.value?.editor)
watch([activeName, isMobile], () => { showHistory.value = false })
function onSaveShortcut(event: KeyboardEvent) {
  if (!(event.ctrlKey || event.metaKey) || event.shiftKey || event.altKey || event.key.toLowerCase() !== 's') return
  event.preventDefault()
  if (event.repeat || event.isComposing || !dirty.value) return
  if (event.target instanceof Element && event.target.closest('[role="dialog"]')) return
  void save()
}
function confirmDiscard() {
  confirmCfg.value = {
    title: t('pages.agentStudio.dialogs.discardTitle'),
    message: t('pages.agentStudio.dialogs.resetDraft', { name: activeName.value }),
    confirmText: t('pages.agentStudio.dialogs.discard'),
    danger: true,
    ok: discardUnsavedChanges,
  }
}
const switcherProps = computed(() => ({
  nodes: treeNodes.value,
  activeKey: activeTreeKey.value,
}))
const switcherEvents = {
  select: onTreeSelect,
  rename: openRenameAgent,
  delete: confirmDeleteAgent,
  import: triggerImport,
  'create-agent': () => openCreateAgent(),
  'export-installation-agents': onExportInstallation,
}
</script>
<template>
  <div
    class="agent-studio-document flex h-full min-h-0 w-full flex-col overflow-hidden"
    data-testid="agent-studio-panel"
    :aria-busy="loading ? 'true' : 'false'"
    @keydown.capture="onSaveShortcut"
  >
    <div v-if="autoError" role="alert" data-test="studio-autosave-error" class="mb-2 flex shrink-0 items-center gap-3 rounded-lg border border-err/30 bg-err/5 px-3 py-2 text-[13px] text-err">
      <span class="min-w-0 flex-1 break-words">{{ autoError }}</span>
      <AppButton size="sm" icon="refresh" :disabled="saving" data-test="studio-retry" @click="retrySettings">{{ t('common.buttons.retry') }}</AppButton>
    </div>
    <div
      v-if="error && !loadFailed && !loadDenied && agents.length && !leaveConfirmCfg" role="alert"
      class="mb-3 shrink-0 border-l-2 border-err/40 px-3 py-2 text-[13px] text-err"
    >{{ t('pages.agentStudio.errorPrefix') }}{{ error }}</div>

    <div class="flex min-h-0 flex-1 flex-col">
      <div
        v-if="showRefreshProgress"
        class="mb-2 h-[2px] overflow-hidden bg-line"
        data-testid="agent-studio-thin-progress"
        aria-hidden="true"
      >
        <i class="admin-list-thin-bar bg-accent" />
      </div>

      <div
        v-if="initialLoading"
        class="agent-studio-skeleton min-h-0 flex-1 overflow-hidden"
        :data-mobile="isMobile"
        data-testid="agent-studio-skeleton"
        aria-hidden="true"
      >
        <div class="space-y-3 p-4">
          <div class="h-8 w-48 bg-elevated animate-pulse" />
          <div class="h-10 w-full bg-elevated animate-pulse" />
          <div class="h-40 w-full bg-elevated animate-pulse" />
        </div>
      </div>

      <div
        v-else-if="loadDenied"
        role="status"
        data-testid="agent-studio-denied"
        class="flex flex-1 flex-col items-center justify-center px-6 text-center"
      >
        <Icon name="lock" :size="22" class="mb-3 text-warn" />
        <h3 class="text-sm font-semibold text-txt">{{ t('common.asyncState.permissionDeniedTitle') }}</h3>
        <p class="mt-1 max-w-md text-xs text-txt2">{{ t('common.asyncState.permissionDeniedDesc') }}</p>
        <AppButton class="mt-4" variant="outline" data-testid="agent-studio-retry" @click="load">
          {{ t('common.buttons.retry') }}
        </AppButton>
      </div>

      <div
        v-else-if="loadFailed"
        role="status"
        data-testid="agent-studio-failed"
        class="flex flex-1 flex-col items-center justify-center px-6 text-center"
      >
        <h3 class="text-sm font-semibold text-txt">{{ t('common.asyncState.loadFailedTitle') }}</h3>
        <p class="mt-1 max-w-md text-xs text-txt2">{{ t('common.asyncState.loadFailedDesc') }}</p>
        <AppButton class="mt-4" variant="outline" data-testid="agent-studio-retry" @click="load">
          {{ t('common.buttons.retry') }}
        </AppButton>
      </div>

      <div
        v-else-if="!agents.length"
        class="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center"
        data-testid="agent-studio-empty"
      >
        <h2 class="m-0 text-[18px] font-semibold text-txt">{{ t('pages.agentStudio.emptyCatalogTitle') }}</h2>
        <p class="m-0 max-w-md text-[13px] leading-6 text-txt3">{{ t('pages.agentStudio.emptyCatalogDesc') }}</p>
        <AppButton variant="primary" icon="plus" data-testid="agent-studio-empty-create" @click="openCreateAgent()">
          {{ t('common.buttons.newAgent') }}
        </AppButton>
        <button
          type="button"
          data-testid="agent-studio-empty-import"
          class="text-[12px] text-accent-2 hover:underline"
          @click="triggerImport"
        >
          {{ t('pages.agentStudio.exportImport.import') }}
        </button>
      </div>

      <div
        v-else
        class="agent-studio-layout grid min-h-0 flex-1 grid-cols-1 overflow-hidden bg-surface"
        :class="showRefreshProgress ? 'opacity-[0.55]' : ''"
        :data-mobile="isMobile"
      >
      <div v-if="draft" class="flex min-h-0 min-w-0 flex-col overflow-hidden">
        <header data-test="studio-name-bar" class="toolbar-inline-row flex min-w-0 shrink-0 items-center gap-1 sm:gap-2">
          <div class="studio-identity relative flex min-w-0 items-center gap-1.5">
            <AgentIconPicker :key="activeName" v-model="draft.icon" :name="activeName" size="studio" purpose="change" />
            <template v-if="isMobile">
              <button
                ref="agentNameEl" type="button" data-test="agent-name"
                class="agent-studio-emphasis min-h-11 min-w-0 truncate rounded-md text-left text-lg font-medium leading-6 tracking-[0.015em] text-txt"
                :title="activeName"
                :aria-label="agentNameTruncated ? t('pages.agentStudio.mobile.fullNameAria') : undefined"
                @click="onAgentNameClick"
              >{{ activeName }}</button>
              <button
                type="button" data-test="sidebar-switch"
                class="grid min-h-11 w-8 shrink-0 place-items-center rounded-lg text-txt2/85"
                :title="t('pages.agentStudio.mobile.switchTitle')" :aria-label="t('pages.agentStudio.mobile.switchAria')"
                @click="openSidebarSheet"
              >
                <span class="grid size-[22px] place-items-center rounded-lg bg-elevated"><Icon name="chevron-down" :size="16" /></span>
              </button>
            </template>
            <AgentSwitcher v-else :label="activeName" v-bind="switcherProps" v-on="switcherEvents" />
          </div>

          <div class="studio-actions ml-auto flex shrink-0 items-center gap-0.5">
            <span v-if="isMobile && justSaved && !dirty && !saving" role="status" class="inline-flex items-center gap-1 text-xs text-txt2/85">
              <Icon name="check" :size="14" class="text-ok" :interactive="false" />{{ t('pages.agentStudio.saved') }}
            </span>
            <span v-if="dirty && !saving" role="status" class="studio-wide inline-flex items-center gap-1.5 text-xs text-txt3">
              <span class="size-1.5 rounded-full bg-warn" />
              <span :class="{ 'sr-only': isMobile }">{{ t('pages.agentStudio.unsaved') }}</span>
            </span>
            <AppButton
              v-if="dirty && !isMobile && !saving" variant="ghost" icon="refresh" size="sm" class="min-h-9"
              :aria-label="t('pages.agentStudio.dialogs.discard')" :title="t('pages.agentStudio.dialogs.discard')" data-testid="studio-discard"
              :disabled="saving" @click="confirmDiscard"
            >
              <span class="studio-wide">{{ t('pages.agentStudio.dialogs.discard') }}</span>
            </AppButton>
            <AppButton
              v-if="!isMobile" variant="ghost" icon="history" size="sm" class="studio-utility min-h-9"
              :aria-label="t('pages.agentStudio.workspaceHistory.title')" :title="t('pages.agentStudio.workspaceHistory.title')"
              data-testid="studio-history" :disabled="saving" @click="showHistory = true"
            >
              <span class="studio-wide">{{ t('pages.agentStudio.workspaceHistory.title') }}</span>
            </AppButton>
            <AppButton
              data-test="studio-export" class="studio-utility" variant="ghost" icon="download" size="sm" :disabled="exporting || saving"
              :class="isMobile ? 'min-h-11 min-w-10' : 'min-h-9'"
              :aria-label="t('pages.agentStudio.exportImport.export')" :title="t('pages.agentStudio.exportImport.export')" @click="triggerExport"
            >
              <span class="studio-wide">{{ t('pages.agentStudio.exportImport.export') }}</span>
            </AppButton>
            <span v-if="!isMobile" aria-hidden="true" class="mx-2 h-4 w-px bg-line" />
            <AppButton
              v-if="!isMobile || dirty || saving" data-test="studio-save" aria-live="polite" aria-keyshortcuts="Control+S Meta+S"
              :variant="dirty && !saving ? 'primary' : 'ghost'" :glow="false" :loading="saving"
              :class="{ 'studio-save-state': !dirty || saving, 'min-h-11': isMobile, 'min-w-[72px]': !isMobile }"
              :icon="!dirty && !saving ? 'check' : undefined"
              :title="dirty && !saving ? t('pages.agentStudio.saveShortcut') : undefined"
              :size="isMobile ? 'sm' : 'md'"
              :disabled="!dirty || saving" @click="save"
            >{{ saving ? t('common.buttons.saving') : dirty ? t('common.buttons.save') : t('pages.agentStudio.saved') }}</AppButton>
          </div>
        </header>

        <div data-test="studio-tabs" class="flex min-w-0 shrink-0 items-center gap-3 border-b border-line">
          <StudioTabStrip :model-value="tab" :tabs="STUDIO_TABS" :draft="draft" :touch="isMobile" :changed="changed" @update:model-value="requestStudioTab" />
          <MarkdownViewToggle
            v-if="!isMobile && tab === 'instructions' && instructionEditor?.viewMode"
            class="shrink-0"
            :model-value="instructionEditor.viewMode" @update:model-value="instructionEditor.setViewMode"
          />
        </div>
        <AppModal
          :open="showHistory" :title="t('pages.agentStudio.workspaceHistory.title')" :width="640"
          close-on-esc :close-label="t('common.buttons.close')" @close="showHistory = false"
        >
          <AgentWorkspaceHistoryPanel
            v-if="showHistory" :agent-name="activeName" :dirty="dirty" class="h-[min(60dvh,520px)]"
            @restored="reloadAgentFromServer(activeName)"
          />
        </AppModal>

        <AgentInstructionsPanel ref="instructions" v-if="tab === 'instructions'" :key="activeName" :draft="draft" :is-mobile="isMobile" />
        <KeepAlive :key="activeName">
          <AgentSkillsPanel v-if="tab === 'skills'" :draft="draft" :is-mobile="isMobile" />
        </KeepAlive>

        <!-- Multi-pane editors still require a desktop. -->
        <Transition name="ui-fade" mode="out-in">
          <div
            v-if="isMobile && (tab === 'env' || tab === 'meta')"
            key="mobile-desktop-only"
            class="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 px-5 py-8 text-center"
          >
          <div class="rounded-md flex h-10 w-10 items-center justify-center border border-info/35 bg-info/10 text-info">
            <Icon name="alert" :size="20" />
          </div>
          <h3 class="text-[14px] font-semibold text-txt">{{ t('pages.agentStudio.mobile.desktopOnlyTitle') }}</h3>
          <p class="max-w-[28ch] text-[12.5px] leading-relaxed text-txt2">
            {{ t('pages.agentStudio.mobile.desktopOnlyDesc', { tab: studioTabLabel }) }}
          </p>
          <button
            type="button"
            class="rounded-md min-h-11 border border-line bg-transparent px-4 text-[13px] text-txt2 hover:border-accent hover:text-txt"
            data-testid="studio-mobile-back-instructions"
            @click="requestStudioTab('instructions')"
          >
            {{ t('pages.agentStudio.mobile.backToInstructions') }}
          </button>
          </div>

          <AgentMcpPanel
            v-else-if="tab === 'mcp' && draft"
            key="mcp"
            :draft="draft"
            :save-mcp="saveMcp"
            :invalid-json="invalidJson.mcp"
            @invalid-json="invalidJson.mcp = $event"
          />

          <AgentEnvPanel
            v-else-if="tab === 'env' && draft && !isMobile"
            key="env"
            :draft="draft"
            :invalid-json="invalidJson.env"
            @invalid-json="invalidJson.env = $event"
            @toast="showToast"
          />

          <AgentCapabilitiesPanel
            v-else-if="tab === 'capabilities' && draft"
            key="capabilities"
            :draft="draft"
          />

          <AgentMetaPanel
            v-else-if="tab === 'meta' && draft && !isMobile"
            key="meta"
            :draft="draft"
            :agent-name="activeName"
          />
        </Transition>

      </div>
      <div
        v-else
        class="flex min-h-0 min-w-0 flex-col items-center justify-center gap-2 text-[13px] text-txt3"
      >
        <Icon name="robot" :size="24" class="opacity-50" />
        <span>{{ t('pages.agentStudio.tree.noSelection') }}</span>
        <AgentSwitcher v-if="!isMobile" class="relative" :label="t('pages.agentStudio.switcher.choose')" v-bind="switcherProps" v-on="switcherEvents" />
      </div>
    </div>
    </div>

    <!-- prompt modal (create / rename) -->
    <AppModal :open="!!promptCfg" :title="promptCfg?.title" :width="420" @close="promptCfg = null">
      <label class="mb-1 block text-[12px] text-txt2">{{ promptCfg?.label }}</label>
      <input
        v-model="promptValue"
        :placeholder="promptCfg?.placeholder"
        class="w-full rounded-md border border-line bg-base px-3 py-2 text-[13px] text-txt outline-none focus:border-accent"
        :class="{
          'border-err': !!promptError,
          'border-ok/55': !!promptOkMsg && !promptError,
        }"
        @input="refreshPromptFeedback"
        @keyup.enter="promptOk"
      />
      <p v-if="promptError" class="mt-2 text-[12px] text-err">{{ promptError }}</p>
      <p v-else-if="promptOkMsg" class="mt-2 text-[12px] text-ok">{{ promptOkMsg }}</p>
      <p v-if="promptCfg?.hint" class="mt-3 text-[12px] leading-relaxed text-txt2">{{ promptCfg.hint }}</p>
      <template #footer>
        <AppButton size="sm" variant="ghost" @click="promptCfg = null">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton size="sm" variant="primary" :disabled="!promptCanSubmit" @click="promptOk">{{ t('pages.agentStudio.dialogs.confirm') }}</AppButton>
      </template>
    </AppModal>

    <!-- confirm modal (delete / discard) -->
    <AppModal :open="!!confirmCfg" :title="confirmCfg?.title" :width="420" @close="confirmCfg = null">
      <p class="text-[13px] leading-6 text-txt2">{{ confirmCfg?.message }}</p>
      <template #footer>
        <AppButton size="sm" variant="ghost" @click="confirmCfg = null">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton size="sm" :variant="confirmCfg?.danger ? 'danger' : 'primary'" @click="confirmOk">{{ confirmCfg?.confirmText || t('pages.agentStudio.dialogs.confirm') }}</AppButton>
      </template>
    </AppModal>

    <!-- narrow-screen Agent tree sheet -->
    <Teleport to="body">
      <div
        v-if="showSidebarSheet"
        data-test="sidebar-sheet"
        class="fixed inset-0 z-40"
        role="dialog"
        aria-modal="true"
        :aria-label="t('pages.agentStudio.mobile.sheetTitle')"
      >
        <div
          data-test="sidebar-sheet-backdrop"
          class="absolute inset-0 bg-black/50"
          @click="closeSidebarSheet"
        />
        <div
          class="absolute inset-x-0 bottom-0 flex h-[70vh] max-h-[70vh] flex-col overflow-hidden rounded-t-xl border-t border-line bg-elevated shadow-card"
        >
          <div class="mx-auto mt-2 h-1 w-10 shrink-0 rounded-full bg-line-strong/70" aria-hidden="true" />
          <div class="flex shrink-0 items-center gap-1.5 border-b border-line px-3 py-2.5">
            <h3 class="agent-studio-emphasis min-w-0 flex-1 truncate text-sm font-medium text-txt">
              {{ t('pages.agentStudio.mobile.sheetTitle') }}
            </h3>
            <button
              type="button"
              data-test="sidebar-sheet-import"
              class="flex min-h-9 min-w-9 shrink-0 items-center justify-center rounded text-txt3 hover:bg-overlay hover:text-txt"
              :title="t('pages.agentStudio.exportImport.import')"
              :aria-label="t('pages.agentStudio.exportImport.import')"
              @click="triggerImport"
            >
              <Icon name="input" :size="14" />
            </button>
            <button
              type="button"
              data-test="sidebar-sheet-create-agent"
              class="flex min-h-9 min-w-9 shrink-0 items-center justify-center rounded text-txt3 hover:bg-overlay hover:text-txt"
              :title="t('common.buttons.newAgent')"
              :aria-label="t('common.buttons.newAgent')"
              @click="openCreateAgent()"
            >
              <Icon name="plus" :size="14" />
            </button>
            <button
              type="button"
              data-test="sidebar-sheet-close"
              class="flex min-h-9 min-w-9 shrink-0 items-center justify-center rounded text-txt3 hover:bg-overlay hover:text-txt"
              :aria-label="t('common.buttons.close')"
              @click="closeSidebarSheet"
            >
              <Icon name="close" :size="14" />
            </button>
          </div>
          <div class="min-h-0 flex-1 overflow-hidden">
            <ResourceList
              :nodes="treeNodes"
              :active-key="activeTreeKey"
              :title="t('pages.agentStudio.tree.title')"
              :total="agents.length"
              :search-placeholder="t('pages.agentStudio.tree.searchPlaceholder')"
              :empty-text="t('pages.agentStudio.tree.empty')"
              storage-key="agent-studio-sheet-tree"
              @select="onSheetTreeSelect"
            >
              <template #item="{ node, selected }"><AgentChoice :node="node" :selected="selected" /></template>
            </ResourceList>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- leave edit: save / discard / cancel -->
    <AppModal
      :open="!!leaveConfirmCfg"
      :title="leaveConfirmCfg?.title"
      :width="420"
      @close="leaveConfirmCancel"
    >
      <p class="text-[13px] leading-6 text-txt2">{{ leaveConfirmCfg?.message }}</p>
      <p v-if="error" role="alert" class="mt-2 break-words text-[13px] text-err">{{ error }}</p>
      <template #footer>
        <div class="flex w-full flex-col gap-2 sm:flex-row sm:justify-end">
          <AppButton
            size="sm"
            variant="primary"
            class="min-h-11 sm:min-h-0"
            :disabled="saving"
            @click="leaveConfirmSave"
          >{{ leaveConfirmCfg?.saveText }}</AppButton>
          <AppButton
            size="sm"
            variant="outline"
            class="min-h-11 border-warn/40 text-warn sm:min-h-0"
            :disabled="saving"
            @click="leaveConfirmDiscard"
          >{{ leaveConfirmCfg?.discardText }}</AppButton>
          <AppButton
            size="sm"
            variant="ghost"
            class="min-h-11 sm:min-h-0"
            :disabled="saving"
            @click="leaveConfirmCancel"
          >{{ t('common.buttons.cancel') }}</AppButton>
        </div>
      </template>
    </AppModal>

    <!-- installation bundle export secrets warning -->
    <AppModal
      :open="showBundleSecrets"
      :title="t('pages.agentStudio.exportImport.bundleSecrets.title')"
      :width="460"
      close-on-esc
      @close="cancelBundleSecrets"
    >
      <p class="text-[13px] leading-6 text-txt2">{{ t('pages.agentStudio.exportImport.bundleSecrets.body') }}</p>
      <template #footer>
        <AppButton size="sm" variant="ghost" @click="cancelBundleSecrets">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton size="sm" variant="primary" :disabled="exporting" @click="confirmBundleSecrets">
          {{ t('pages.agentStudio.exportImport.bundleSecrets.confirm') }}
        </AppButton>
      </template>
    </AppModal>

    <!-- installation bundle name conflict -->
    <AppModal
      :open="showBatchConflict"
      :title="t('pages.agentStudio.exportImport.batchConflict.title')"
      :width="480"
      close-on-esc
      @close="closeBatchConflict"
    >
      <p class="text-[13px] leading-6 text-txt2">{{ t('pages.agentStudio.exportImport.batchConflict.intro') }}</p>
      <ul class="rounded-md mt-2 max-h-32 overflow-auto border border-line bg-base px-3 py-2 text-[12px] text-txt">
        <li v-for="n in batchConflictNames" :key="n" class="font-mono">{{ n }}</li>
      </ul>
      <div class="mt-3 flex flex-col gap-2">
        <button
          type="button"
          class="rounded-lg w-full border border-accent/50 bg-accent-dim px-3 py-2.5 text-left"
          @click="confirmBatchRename"
        >
          <div class="text-[13px] font-medium text-txt">{{ t('pages.agentStudio.exportImport.batchConflict.rename') }}</div>
          <div class="text-[11.5px] text-txt3">{{ t('pages.agentStudio.exportImport.batchConflict.renameDesc') }}</div>
        </button>
        <button
          type="button"
          class="rounded-lg w-full border border-err/40 bg-base px-3 py-2.5 text-left hover:bg-err/10"
          @click="confirmBatchOverwrite"
        >
          <div class="text-[13px] font-medium text-err">{{ t('pages.agentStudio.exportImport.batchConflict.overwrite') }}</div>
          <div class="text-[11.5px] text-txt3">{{ t('pages.agentStudio.exportImport.batchConflict.overwriteDesc') }}</div>
        </button>
        <button
          type="button"
          class="rounded-md w-full border border-line bg-base px-3 py-2.5 text-left hover:bg-elevated"
          @click="closeBatchConflict"
        >
          <div class="text-[13px] font-medium text-txt">{{ t('pages.agentStudio.exportImport.batchConflict.cancel') }}</div>
          <div class="text-[11.5px] text-txt3">{{ t('pages.agentStudio.exportImport.batchConflict.cancelDesc') }}</div>
        </button>
      </div>
    </AppModal>

    <!-- unsaved export guide -->
    <AppModal :open="showUnsavedExport" :title="t('pages.agentStudio.exportImport.unsavedExport.title')" :width="420" @close="cancelUnsavedExport">
      <p class="text-[13px] leading-6 text-txt2">{{ t('pages.agentStudio.exportImport.unsavedExport.message', { name: activeName }) }}</p>
      <template #footer>
        <AppButton size="sm" variant="ghost" @click="cancelUnsavedExport">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton size="sm" variant="outline" :disabled="exporting" @click="discardAndExport">{{ t('pages.agentStudio.exportImport.unsavedExport.discard') }}</AppButton>
        <AppButton size="sm" variant="primary" :disabled="exporting || saving" @click="saveThenExport">{{ t('pages.agentStudio.exportImport.unsavedExport.saveThenExport') }}</AppButton>
      </template>
    </AppModal>

    <!-- import discard confirm -->
    <AppModal :open="showImportDiscardConfirm" :title="t('pages.agentStudio.exportImport.discardImport.title')" :width="420" @close="onImportDiscardCancel">
      <p class="text-[13px] leading-6 text-txt2">{{ t('pages.agentStudio.exportImport.discardImport.message', { name: activeName }) }}</p>
      <template #footer>
        <AppButton size="sm" variant="ghost" @click="onImportDiscardCancel">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton size="sm" variant="danger" @click="onImportDiscardConfirm">{{ t('pages.agentStudio.exportImport.discardImport.confirm') }}</AppButton>
      </template>
    </AppModal>

    <!-- import name conflict -->
    <AppModal :open="showImportConflict" :title="t('pages.agentStudio.exportImport.conflict.title')" :width="460" @close="closeImportConflict">
      <p class="text-[13px] leading-6 text-txt2">{{ t('pages.agentStudio.exportImport.conflict.intro', { name: importConflictName }) }}</p>
      <div class="mt-3 flex flex-col gap-2">
        <button
          type="button"
          class="rounded-lg w-full border px-3 py-2.5 text-left transition"
          :class="importConflictAction === 'overwrite' ? 'border-accent/50 bg-accent-dim' : 'border-line bg-base hover:bg-elevated'"
          @click="selectImportConflict('overwrite')"
        >
          <div class="text-[13px] font-medium text-txt">{{ t('pages.agentStudio.exportImport.conflict.overwrite') }}</div>
          <div class="text-[11.5px] text-txt3">{{ t('pages.agentStudio.exportImport.conflict.overwriteDesc') }}</div>
        </button>
        <button
          type="button"
          class="rounded-lg w-full border px-3 py-2.5 text-left transition"
          :class="importConflictAction === 'rename' ? 'border-accent/50 bg-accent-dim' : 'border-line bg-base hover:bg-elevated'"
          @click="selectImportConflict('rename')"
        >
          <div class="text-[13px] font-medium text-txt">{{ t('pages.agentStudio.exportImport.conflict.rename') }}</div>
          <div class="text-[11.5px] text-txt3">{{ t('pages.agentStudio.exportImport.conflict.renameDesc') }}</div>
        </button>
        <button
          type="button"
          class="rounded-lg w-full border px-3 py-2.5 text-left transition"
          :class="importConflictAction === 'cancel' ? 'border-accent/50 bg-accent-dim' : 'border-line bg-base hover:bg-elevated'"
          @click="selectImportConflict('cancel')"
        >
          <div class="text-[13px] font-medium text-txt">{{ t('pages.agentStudio.exportImport.conflict.cancel') }}</div>
          <div class="text-[11.5px] text-txt3">{{ t('pages.agentStudio.exportImport.conflict.cancelDesc') }}</div>
        </button>
      </div>
      <div v-if="importConflictAction === 'rename'" class="mt-3.5">
        <label class="mb-1.5 block text-[12px] text-txt2">{{ t('pages.agentStudio.exportImport.conflict.newName') }}</label>
        <input
          v-model="importRenameValue"
          class="w-full rounded-md border border-line bg-base px-3 py-2 font-mono text-[13px] text-txt outline-none focus:border-accent"
          @keyup.enter="confirmImportConflict"
        />
        <p v-if="importRenameError" class="mt-2 text-[12px] text-err">{{ importRenameError }}</p>
      </div>
      <template #footer>
        <AppButton size="sm" variant="ghost" @click="closeImportConflict">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton size="sm" variant="primary" @click="confirmImportConflict">{{ t('pages.agentStudio.exportImport.conflict.confirm') }}</AppButton>
      </template>
    </AppModal>

    <!-- import error -->
    <AppModal :open="showImportErrorModal" :title="t('pages.agentStudio.exportImport.importError.title')" :width="420" @close="showImportErrorModal = false">
      <p class="text-[13px] leading-6 text-txt2">{{ importErrorMessage || t('pages.agentStudio.exportImport.importError.invalidZip') }}</p>
      <template #footer>
        <AppButton size="sm" variant="primary" @click="showImportErrorModal = false">{{ t('pages.agentStudio.exportImport.importError.ok') }}</AppButton>
      </template>
    </AppModal>

    <input ref="importFileInput" type="file" accept=".zip" class="hidden" @change="onImportFileChange" />

    <Teleport to="body">
      <div
        v-if="isMobile && showFullNameTip"
        data-test="agent-name-tip-backdrop"
        class="fixed inset-0 z-[9998]"
        @click="closeFullNameTip"
      />
      <div
        v-if="isMobile && showFullNameTip"
        data-test="agent-name-tip"
        class="rounded-lg fixed z-[9999] border border-line bg-elevated px-3 py-2.5 text-[12.5px] text-txt shadow-card"
        :style="fullNameTipStyle"
        @click.stop
      >
        <small class="mb-1 block text-[11px] text-txt3">{{ t('pages.agentStudio.mobile.fullNameLabel') }}</small>
        <b class="break-all font-semibold">{{ activeName }}</b>
      </div>
    </Teleport>

    <AgentCreateWizard
      :open="showCreateWizard"
      :existing-names="agents.map((a) => a.name)"
      @close="showCreateWizard = false"
      @created="onWizardCreated"
    />

    <Teleport to="body">
      <Transition name="studio-toast">
        <div
          v-if="toastMsg"
          data-test="studio-toast"
          class="rounded-lg fixed bottom-5 right-5 z-[10000] border border-line bg-elevated px-3.5 py-2 text-[12px] text-txt2 shadow-card"
        >
          {{ toastMsg }}
        </div>
      </Transition>
    </Teleport>
  </div>
</template>

<style>
@font-face {
  font-family: 'Grasp Studio Medium';
  src: url('/fonts/grasp-studio-sc-medium.woff2') format('woff2');
  font-weight: 500;
  font-display: swap;
  unicode-range: U+3000-303F, U+3400-9FFF, U+FF00-FFEF;
}
/* Shared with the switcher in the mobile sheet, which is mounted under body. */
.agent-studio-emphasis {
  font-family: Inter, 'Grasp Studio Medium', 'PingFang SC', 'Microsoft YaHei', 'Noto Sans CJK SC', system-ui, sans-serif;
  font-synthesis-weight: none;
}
</style>

<style scoped>
.agent-studio-document {
  container: studio / inline-size;
}
.studio-utility {
  color: rgb(var(--c-txt2) / 0.85);
  font-size: 13px;
  font-weight: 400;
}
.studio-utility :deep(.app-icon) {
  width: 16px;
  height: 16px;
}
.studio-save-state:disabled {
  cursor: default;
  justify-content: flex-end;
  padding-inline: 0 2px;
  font-size: 12px;
  font-weight: 400;
  color: rgb(var(--c-txt2) / 0.85);
  opacity: 1;
}
.studio-save-state :deep([data-icon="check"]) {
  color: rgb(var(--c-ok));
}
@container studio (max-width: 740px) {
  .studio-wide { display: none; }
  header.toolbar-inline-row { gap: 4px; }
  .studio-save-state:disabled { min-width: 62px; }
}

.studio-toast-enter-active,
.studio-toast-leave-active {
  transition: opacity 200ms ease, transform 200ms ease;
}

.studio-toast-enter-from,
.studio-toast-leave-to {
  opacity: 0;
  transform: translateY(6px);
}

@media (prefers-reduced-motion: reduce) {
  .studio-toast-enter-active,
  .studio-toast-leave-active {
    transition: none;
  }

  .studio-toast-enter-from,
  .studio-toast-leave-to {
    transform: none;
  }
}
</style>
