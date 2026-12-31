<script setup lang="ts">
import { htmlPreviewHost } from '@plugins/conversation/web/contracts/htmlPreviewHost'
import { computed } from 'vue'
import Icon from '@/components/ui/Icon.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { RefreshStrip, HardLoadLayer } from '@plugins/conversation/web/contracts/artifact-host'

import ArtifactVersionSelect from '../ui/ArtifactVersionSelect.vue'
import { useArtifactPreview } from '../../lib/conversation/useArtifactPreview'
import type { ArtifactPreviewProps, ArtifactPreviewEmit } from '../../lib/conversation/useArtifactPreview'
import { artifactPreviewRegistry, isMediaPreviewKind } from '../../lib/conversation/artifactPreviewRegistry'

const props = withDefaults(defineProps<ArtifactPreviewProps>(), {
  emptyHint: '',
  hideDelete: false,
  hideCopy: false,
  hideZoom: false,
  hideVersionChip: false,
  hideFileRow: false,
  previewActive: true,
})
const emit = defineEmits<ArtifactPreviewEmit>()

const {
  t,
  zoom,
  loading,
  loadErr,
  copying,
  imageSrc,
  imageDownloadLoading,
  imageDownloadError,
  showDeleteConfirm,
  deleting,
  deleteError,
  versionChoices,
  showVersionChip,
  selectedChoice,
  displayArtifact,
  viewingHistorical,
  versionChipLabel,
  currentChipLabel,
  selectVersion,
  activeContent,
  activeIsHtml,
  jsonState,
  previewBranch,
  previewComponent,
  mediaFile,
  embedded,
  externalComponent,
  externalContext,
  isImageBranch,
  showDelete,
  retryImageDownload,
  handleImageLoadError,
  loadContent,
  copyContent,
  download,
  openDeleteConfirm,
  closeDeleteConfirm,
  confirmDelete,
  fmtTime,
} = useArtifactPreview(props, emit)

const downloadOnly = computed(() => previewBranch.value.kind === 'file')
const isMediaFile = computed(() => isMediaPreviewKind(previewBranch.value.kind))

// The HTML shell also hosts its pending/empty states.
const htmlPreview = computed(() => previewBranch.value.kind === 'html' ? previewComponent.value : artifactPreviewRegistry.html.component)
const zoomTextPreview = computed(() => previewBranch.value.kind === 'markdown' ? previewComponent.value : artifactPreviewRegistry.markdown.component)

const displayName = computed(() => displayArtifact.value?.name ?? '')
/** The file name already carries its extension, so the kind label would just repeat it. */
const fileMeta = computed(() => /\.[a-z0-9]+$/i.test(displayName.value) ? '' : displayArtifact.value?.kind || '')
/** Cover missing HTML content without hiding the preview controls. */
const htmlCanvasOverlay = computed(
  () => activeIsHtml.value && (!!loadErr.value || !activeContent.value),
)
</script>

<template>
  <div
    class="artifact-preview artifact-edit-shell flex h-full min-h-0 min-w-0 flex-1 flex-col"
    data-testid="artifact-preview"
  >
    <div v-if="displayArtifact && !activeIsHtml" class="artifact-preview-header" data-testid="artifact-preview-identity-bar">
      <div v-if="!hideFileRow" class="artifact-preview-file-row" data-testid="artifact-preview-file-row">
        <Icon name="doc" :size="17" class="shrink-0 text-txt3" />
        <div class="min-w-0 flex-1">
          <p class="artifact-preview-file-name" :title="displayName">{{ displayName }}</p>
          <p v-if="fileMeta" class="artifact-preview-file-meta" data-testid="artifact-preview-file-meta"><span class="uppercase" :title="displayName">{{ fileMeta }}</span></p>
        </div>
        <div class="artifact-preview-revisions" data-testid="artifact-preview-revisions">
          <ArtifactVersionSelect
            v-if="showVersionChip"
            :choices="versionChoices"
            :selected-index="selectedChoice?.index"
            :current-label="currentChipLabel"
            :menu-aria-label="t('pages.reactArtifactStage.versionMenu')"
            chip-test-id="artifact-preview-version-chip"
            button-test-id="artifact-preview-version-chip-btn"
            menu-test-id="artifact-preview-version-menu"
            option-test-id-prefix="artifact-preview-version-option-v"
            :label-for="versionChipLabel"
            @select="selectVersion"
          />
          <span v-if="viewingHistorical" class="artifact-preview-readonly" data-testid="artifact-preview-historical-readonly">{{ t('pages.reactArtifactStage.readonlyBadge') }}</span>
        </div>
      </div>
      <div v-if="!downloadOnly || showDelete || $slots.share" class="artifact-preview-toolbar" data-testid="artifact-preview-toolbar">
        <div class="artifact-preview-actions" data-testid="artifact-preview-actions" role="group" :aria-label="t('common.table.actions')">
          <slot name="share" :file="displayArtifact" :revision="selectedChoice?.revision || displayArtifact.revision || 1" />
          <button v-if="!hideZoom && !downloadOnly && !externalContext" type="button" class="artifact-preview-icon-action" :title="t('pages.artifactPreview.enlarge')" :aria-label="t('pages.artifactPreview.enlarge')" data-testid="artifact-preview-zoom" @click="zoom = true"><Icon name="expand" :size="15" /></button>
          <button v-if="!hideCopy && !downloadOnly && !externalContext" type="button" class="artifact-preview-icon-action" :title="copying ? t('common.buttons.copying') : t('pages.artifactPreview.copy')" :aria-label="copying ? t('common.buttons.copying') : t('pages.artifactPreview.copy')" :disabled="copying" :aria-busy="copying ? 'true' : undefined" data-testid="artifact-preview-copy" @click="copyContent"><Icon :name="copying ? 'spinner' : 'copy'" :size="15" aria-hidden="true" /></button>
          <button v-if="!downloadOnly && (!externalContext || externalContext.source)" type="button" class="artifact-preview-icon-action" :title="t('pages.artifactPreview.downloadRawTitle')" :aria-label="t('pages.artifactPreview.downloadRawTitle')" data-testid="artifact-preview-download-raw" @click="download"><Icon name="download" :size="15" /></button>
          <button v-if="showDelete" type="button" class="artifact-preview-icon-action artifact-preview-delete-action" :title="t('pages.artifactPreview.delete')" :aria-label="t('pages.artifactPreview.delete')" data-testid="artifact-preview-delete" @click="openDeleteConfirm"><Icon name="trash" :size="15" /></button>
        </div>
      </div>
    </div>
    <div
      class="flex-1 overflow-hidden"
      :class="activeIsHtml || externalContext ? 'flex min-h-0 flex-col' : 'scroll-area overflow-y-auto p-4'"
    >
      <template v-if="externalContext">
        <div v-if="embedded?.failed.value" class="m-auto text-center text-sm text-err" role="alert">
          {{ t('pages.artifactPreview.loadFailed') }}
          <AppButton size="sm" variant="outline" @click="embedded.retry">{{ t('pages.artifactFiles.retry') }}</AppButton>
        </div>
        <component v-else-if="externalComponent && externalContext.source" :is="externalComponent" :key="externalContext.file.artifactId" v-bind="externalContext" @saved="emit('saved')" />
        <div v-else role="status" class="m-auto text-sm text-txt3">{{ t('pages.artifactPreview.loading') }}</div>
      </template>
      <component v-else-if="isMediaFile && mediaFile" :is="previewComponent" :file="mediaFile" :read-session="readSession" built-in-only />
      <template v-else-if="displayArtifact && isImageBranch">
        <div v-if="loadErr" class="flex h-full items-center justify-center text-center text-[12px] text-err" role="alert">
          {{ t('pages.artifactPreview.loadFailed') }}
        </div>
        <div
          v-else-if="imageDownloadError"
          class="flex h-full flex-col items-center justify-center gap-3 text-center"
          data-testid="artifact-preview-image-error"
        >
          <div class="text-[13px] font-medium text-err">{{ t('pages.artifactPreview.imageLoadFailed') }}</div>
          <AppButton variant="outline" data-testid="artifact-preview-image-retry" @click="retryImageDownload">
            {{ t('pages.artifactPreview.retry') }}
          </AppButton>
        </div>
        <div
          v-else-if="loading || imageDownloadLoading || !imageSrc"
          class="flex h-full items-center justify-center text-[12px] text-txt3"
          data-testid="artifact-preview-image-loading"
        >
          {{ t('pages.artifactPreview.loading') }}
        </div>
        <div
          v-else
          class="flex h-full min-h-48 w-full items-center justify-center py-3"
          data-testid="artifact-preview-image-wrap"
        >
          <component
            :is="previewComponent"
            :src="imageSrc!"
            :alt="displayArtifact.name"
            class="max-h-full max-w-full rounded-md border border-line object-contain shadow-sm"
            @error="handleImageLoadError"
          />
        </div>
      </template>
      <template v-else-if="displayArtifact">
        <RefreshStrip v-if="loading && activeContent" />
        <HardLoadLayer
          v-else-if="!activeIsHtml && loading && !activeContent && !loadErr"
          :overlay="false"
          :stuck-after-ms="10_000"
          :stage="t('pages.artifactPreview.loading')"
          @retry="displayArtifact && loadContent(displayArtifact, { force: true })"
        />
        <div
          v-if="!activeIsHtml && loadErr"
          class="mb-2 flex items-center justify-center gap-2 text-center text-[12px] text-err"
          role="alert"
          data-testid="artifact-preview-load-error"
        >
          {{ t('pages.artifactPreview.loadFailed') }}
          <button
            type="button"
            class="rounded-lg inline-flex min-h-11 items-center border border-line px-3 text-[12px] text-txt"
            @click="displayArtifact && loadContent(displayArtifact, { force: true })"
          >
            {{ t('pages.artifactPreview.retry') }}
          </button>
        </div>
        <component
          v-if="activeIsHtml"
          :is="htmlPreview"
          :host="htmlPreviewHost"
          :html="activeContent"
          fill-parent
          :modal-title="displayName"
          :presented="previewActive"
          class="h-full min-h-0"
        >
          <template #toolbar-actions>
            <slot name="share" :file="displayArtifact" :revision="selectedChoice?.revision || displayArtifact.revision || 1" />
            <ArtifactVersionSelect
              v-if="showVersionChip"
              :choices="versionChoices"
              :selected-index="selectedChoice?.index"
              :current-label="currentChipLabel"
              :menu-aria-label="t('pages.reactArtifactStage.versionMenu')"
              chip-test-id="artifact-preview-version-chip"
              button-test-id="artifact-preview-version-chip-btn"
              menu-test-id="artifact-preview-version-menu"
              option-test-id-prefix="artifact-preview-version-option-v"
              :label-for="versionChipLabel"
              @select="selectVersion"
            />
            <span
              v-if="viewingHistorical"
              class="shrink-0 rounded-md border border-line px-1 py-px text-[10px] text-txt3"
              data-testid="artifact-preview-historical-readonly"
            >{{ t('pages.reactArtifactStage.readonlyBadge') }}</span>
            <button
              v-if="showDelete"
              type="button"
              class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-err"
              :title="t('pages.artifactPreview.delete')"
              :aria-label="t('pages.artifactPreview.delete')"
              data-testid="artifact-preview-delete"
              @click="openDeleteConfirm"
            ><Icon name="trash" :size="15" /></button>
            <button
              v-if="!hideCopy"
              type="button"
              class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt disabled:opacity-50"
              :title="copying ? t('common.buttons.copying') : t('pages.artifactPreview.copy')"
              :aria-label="copying ? t('common.buttons.copying') : t('pages.artifactPreview.copy')"
              :disabled="copying"
              :aria-busy="copying ? 'true' : undefined"
              data-testid="artifact-preview-copy"
              @click="copyContent"
            ><Icon :name="copying ? 'spinner' : 'copy'" :size="15" aria-hidden="true" /></button>
            <button
              type="button"
              class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt"
              :title="t('pages.artifactPreview.download')"
              :aria-label="t('pages.artifactPreview.download')"
              data-testid="artifact-preview-download-raw"
              @click="download"
            ><Icon name="download" :size="15" /></button>
          </template>
          <template v-if="htmlCanvasOverlay" #canvas-overlay>
            <HardLoadLayer
              v-if="loading && !activeContent && !loadErr"
              :stuck-after-ms="10_000"
              :stage="t('pages.artifactPreview.loading')"
              @retry="displayArtifact && loadContent(displayArtifact, { force: true })"
            />
            <div
              v-else-if="loadErr"
              class="flex h-full items-center justify-center gap-2 px-4 text-center text-[12px] text-err"
              role="alert"
              data-testid="artifact-preview-load-error"
            >
              {{ t('pages.artifactPreview.loadFailed') }}
              <button
                type="button"
                class="rounded-lg inline-flex min-h-11 items-center border border-line px-3 text-[12px] text-txt"
                @click="displayArtifact && loadContent(displayArtifact, { force: true })"
              >
                {{ t('pages.artifactPreview.retry') }}
              </button>
            </div>
            <div
              v-else
              class="flex h-full items-center justify-center px-4 text-center text-[12px] text-txt3"
            >
              {{ t('pages.artifactPreview.contentEmpty') }}
            </div>
          </template>
        </component>
        <div
          v-else-if="jsonState"
          class="json-code-view scroll-area"
          :class="hideZoom ? '' : 'cursor-zoom-in'"
          data-testid="artifact-preview-raw-json"
          @dblclick="!hideZoom && (zoom = true)"
        >
          <div v-if="!jsonState.ok" class="fallback-tag">{{ t('pages.artifactPreview.fallbackPlainText') }}</div>
          <component :is="previewComponent" :html="jsonState.html" />
        </div>
        <component
          v-else-if="previewBranch.kind === 'markdown' && activeContent"
          :is="previewComponent"
          :content="activeContent"
          class="md"
          :class="hideZoom ? '' : 'cursor-zoom-in'"
          @dblclick="!hideZoom && (zoom = true)"
        />
        <div
          v-else-if="!loading && !loadErr"
          class="flex h-full items-center justify-center text-center text-[12px] text-txt3"
        >
          <component :is="artifactPreviewRegistry.empty.component" :hint="t('pages.artifactPreview.contentEmpty')" />
        </div>
      </template>
      <div v-else class="flex h-full flex-col items-center justify-center gap-3 px-5 text-center text-[12px] leading-6 text-txt3">
        <Icon name="doc" :size="26" class="opacity-60" />
        <component :is="artifactPreviewRegistry.empty.component" :hint="emptyHint || t('pages.artifactPreview.emptyHint')" paragraph />
      </div>
    </div>
  </div>

  <AppModal :open="zoom" :title="displayName" :width="960" @close="zoom = false">
    <div
      v-if="jsonState"
      class="json-code-view json-code-view--modal scroll-area -m-5 min-h-[280px] p-5"
      data-testid="artifact-preview-zoom-raw-json"
    >
      <div v-if="!jsonState.ok" class="fallback-tag">{{ t('pages.artifactPreview.fallbackPlainText') }}</div>
      <component :is="previewComponent" :html="jsonState.html" />
    </div>
    <component v-else-if="isMediaFile && mediaFile" :is="previewComponent" :file="mediaFile" :read-session="readSession" />
    <div
      v-else-if="displayArtifact && previewBranch.kind === 'image'"
      class="flex min-h-[280px] items-center justify-center"
      data-testid="artifact-preview-zoom-image"
    >
      <div v-if="loadErr" class="py-8 text-center text-[12px] text-err" role="alert">
        {{ t('pages.artifactPreview.loadFailed') }}
      </div>
      <div
        v-else-if="imageDownloadError"
        class="flex flex-col items-center justify-center gap-3 py-8 text-center"
      >
        <div class="text-[13px] font-medium text-err">{{ t('pages.artifactPreview.imageLoadFailed') }}</div>
        <AppButton variant="outline" @click="retryImageDownload">
          {{ t('pages.artifactPreview.retry') }}
        </AppButton>
      </div>
      <div
        v-else-if="loading || imageDownloadLoading || !imageSrc"
        class="py-8 text-center text-[12px] text-txt3"
      >
        {{ t('pages.artifactPreview.loading') }}
      </div>
      <div v-else class="flex h-full min-h-[360px] w-full items-center justify-center p-3">
        <component
          :is="previewComponent"
          :src="imageSrc!"
          :alt="displayArtifact.name"
          class="max-h-[70vh] max-w-full object-contain"
          @error="handleImageLoadError"
        />
      </div>
    </div>
    <component v-else-if="displayArtifact" :is="zoomTextPreview" :content="activeContent" class="md mx-auto max-w-3xl" />
    <template #footer>
      <span class="mr-auto text-[11px] text-txt3">
        {{ displayArtifact ? fmtTime(displayArtifact.createdAt) : '' }}
      </span>
      <button
        v-if="!hideCopy"
        class="chip hover:text-txt"
        data-testid="artifact-preview-zoom-copy"
        @click="copyContent"
      >
        <Icon name="copy" :size="13" />{{ t('pages.artifactPreview.copy') }}
      </button>
      <button
        class="chip hover:text-txt"
        :title="t('pages.artifactPreview.downloadRawTitle')"
        data-testid="artifact-preview-zoom-download-raw"
        @click="download"
      >
        <Icon name="download" :size="13" />{{ t('pages.artifactPreview.download') }}
      </button>
    </template>
  </AppModal>

  <AppModal
    :open="showDeleteConfirm"
    :title="t('pages.artifactPreview.deleteTitle', { name: artifact?.name || '' })"
    :width="440"
    @close="closeDeleteConfirm"
  >
    <div class="space-y-3 text-sm text-txt2">
      <div class="flex items-start gap-2 rounded-md border border-err/30 bg-err/10 px-3 py-2 text-[12px] text-err">
        <Icon name="alert" :size="14" class="mt-0.5 shrink-0" />
        {{ t('pages.artifactPreview.deleteWarning') }}
      </div>
      <p>{{ t('pages.artifactPreview.deleteConfirm', { name: artifact?.name || '' }) }}</p>
      <div v-if="deleteError" class="flex items-start gap-2 rounded-md border border-err/30 bg-err/10 px-3 py-2 text-[12px] text-err">
        <Icon name="alert" :size="14" class="mt-0.5" />{{ deleteError }}
      </div>
    </div>
    <template #footer>
      <AppButton variant="ghost" :disabled="deleting" @click="closeDeleteConfirm">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="danger" icon="trash" :disabled="deleting" @click="confirmDelete">
        {{ deleting ? t('common.buttons.deleting') : t('common.buttons.confirmDelete') }}
      </AppButton>
    </template>
  </AppModal>
</template>

<style scoped>
.artifact-preview-header { display: flex; flex: none; flex-wrap: wrap; align-items: center; border-bottom: 1px solid rgb(var(--c-line) / .7); }
.artifact-preview-header:empty { display: none; }
.artifact-preview-file-row { display: flex; min-width: 0; flex: 1 1 240px; align-items: center; gap: 10px; padding: 10px 16px; }
.artifact-preview-file-name { overflow: hidden; color: rgb(var(--c-txt)); font-size: 13px; font-weight: 500; line-height: 20px; text-overflow: ellipsis; white-space: nowrap; }
.artifact-preview-file-meta { display: flex; min-width: 0; overflow: hidden; color: rgb(var(--c-txt3)); font-size: 10px; line-height: 17px; white-space: nowrap; }
.artifact-preview-file-meta > span { overflow: hidden; text-overflow: ellipsis; }
.artifact-preview-revisions { display: flex; max-width: 50%; flex: none; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 5px; }
.artifact-preview-revisions :deep(button) { min-height: 26px; border-color: transparent; background: rgb(var(--c-txt) / .04); padding-inline: 7px; }
.artifact-preview-readonly { color: rgb(var(--c-txt3)); font-size: 10px; white-space: nowrap; }
.artifact-preview-toolbar { display: flex; flex: 1 1 auto; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 12px; padding: 8px 12px; }
.artifact-preview-file-row + .artifact-preview-toolbar { flex-grow: 0; margin-left: auto; padding-left: 0; }
.artifact-preview-actions { display: flex; min-width: 0; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 2px; margin-left: auto; }
.artifact-preview-icon-action { display: inline-flex; width: 30px; height: 30px; flex: none; align-items: center; justify-content: center; border-radius: 6px; color: rgb(var(--c-txt3)); }
.artifact-preview-toolbar button:hover { background: rgb(var(--c-txt) / .04); color: rgb(var(--c-txt)); }
.artifact-preview-toolbar button:disabled { cursor: not-allowed; opacity: .45; }
.artifact-preview-delete-action { margin-left: 5px; }
.artifact-preview-toolbar .artifact-preview-delete-action:hover { color: rgb(var(--c-err)); }
.artifact-preview :deep([data-testid="html-preview-toolbar"]) { padding-block: 10px; border-color: rgb(var(--c-line) / .7); background: transparent; }
@media (max-width: 767px) {
  .artifact-preview-file-row { padding-inline: 12px; }
  .artifact-preview-toolbar { padding-inline: 8px; }
  .artifact-preview-icon-action { width: 36px; height: 36px; }
}
.json-code-view {
  padding: 12px 14px;
  overflow: auto;
  max-height: 100%;
}
.json-code-view--modal {
  border: none;
  max-height: none;
}
.fallback-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 10px;
  padding: 3px 8px;
  font-size: 11px;
  color: rgb(var(--c-warn, 251 191 36));
  border: 1px solid rgba(251, 191, 36, 0.35);
  background: rgba(251, 191, 36, 0.08);
}
</style>
