<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSwitch from '@/components/ui/AppSwitch.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import Icon from '@/components/ui/Icon.vue'
import { BASE, req } from '@/plugins/api/transport/httpCore'
import { codedErrorMessage } from '@/plugins/api/transport/apiErrors'
import { useToast } from '@/plugins/api/composables/useToast'
import { theme } from '@/plugins/api/shared/theme'
import type { components, operations } from '@/plugins/api/schemas'
import { api as conversations } from '@plugins/conversation/web/contracts/client'
import { directPreviewEmbedUrl } from '@plugins/conversation/web/contracts/embedChat'
import OptionsMenu from '../contracts/OptionsMenu.vue'
import { useProjects } from '../contracts/useProjects'

type Page = components['schemas']['ProjectPreviews']
type Item = Page['items'][number]
type Removal = operations['deleteSessionPreview']['responses'][200]['content']['application/json']
const props = defineProps<{ projectId: string; owner?: boolean }>()
const { t, locale } = useI18n()
const toast = useToast()
const { projects } = useProjects()
const spaces = computed(() => projects.value.find(p => p.id === props.projectId)?.spaces ?? [])
const options = computed(() => [{ label: t('projects.shots.all'), value: '' }, ...spaces.value.map(s => ({ value: s.id, label: s.name }))])
const space = ref('')
const pageSize = 24
const cursor = ref(0)
const page = ref<Page>()
const failed = ref(false)
const busy = ref(false)
const selected = ref<Item>()
const stopService = ref(false)
const removalError = ref('')
const loaded = ref(new Set<string>())
const broken = ref(new Set<string>())
const retries = ref(new Map<string, number>())
const projectPath = computed(() => '/projects/' + encodeURIComponent(props.projectId))
const sessionPath = (item: Item) => '/conversations/' + encodeURIComponent(item.sessionId)
const previewPath = (item: Item) => sessionPath(item) + '/preview'
const sessionTitle = (item: Item) => item.title.trim() || t('pages.conversation.untitled')
const name = (item: Item) => item.label || item.domain || sessionTitle(item)
const workspace = (item: Item) => spaces.value.find(s => s.id === item.spaceId)?.name || item.spaceId
const canStop = (item: Item) => item.port > 0 && !!item.running
const removalLabel = (stop: boolean) => t(stop ? 'projects.shots.stop' : 'projects.shots.remove')
const health = (item: Item) => {
  if (!item.port) return t('projects.shots.external')
  if (!item.running) return t('projects.shots.paused')
  if (item.healthy == null) return t('projects.shots.unknown')
  return t(item.healthy ? 'projects.shots.reachable' : 'projects.shots.unreachable')
}
const takenAt = computed(() => new Intl.DateTimeFormat(locale.value, {
  month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit',
}))
function retryDownload(version: string) {
  retries.value.set(version, (retries.value.get(version) ?? 0) + 1)
  loaded.value.delete(version)
  broken.value.delete(version)
}
function image(item: Item, width: number) {
  const retry = retries.value.get(item.thumbnail?.version ?? '') ?? 0
  return BASE + previewPath(item) + '/thumbnail?registration=' + item.registration + '&w=' + width + '&v=' + item.thumbnail?.version + '&retry=' + retry
}
let controller = new AbortController()
let version = 0
let timer: number | undefined
function resetGallery() {
  clearTimeout(timer)
  version++
  page.value = undefined
  selected.value = undefined
  loaded.value.clear()
  broken.value.clear()
  retries.value.clear()
}
function reportError(error: unknown) {
  const status = (error as { status?: number } | null)?.status
  if (status === 401 || status === 403 || status === 404) resetGallery()
  failed.value = true
}
async function load(reset = false) {
  clearTimeout(timer)
  if (controller.signal.aborted) return
  if (reset) resetGallery()
  const n = ++version
  failed.value = false
  try {
    const q = new URLSearchParams({ cursor: String(cursor.value), spaceId: space.value })
    const data = await req<Page>(projectPath.value + '/previews?' + q, { signal: controller.signal })
    if (version !== n) return
    if (cursor.value && cursor.value >= data.total) {
      cursor.value = Math.floor(Math.max(0, data.total - 1) / pageSize) * pageSize
      return
    }
    page.value = data
    if (data.items.some(item => item.thumbnail?.pending)) timer = window.setTimeout(() => load(), 1600)
  } catch (error) {
    if (n === version) reportError(error)
  }
}
watch(projectPath, () => {
  controller.abort()
  controller = new AbortController()
  busy.value = false
  space.value = ''
  cursor.value = 0
})
watch(space, () => { cursor.value = 0 })
watch([projectPath, space, cursor], () => load(true), { immediate: true })
onBeforeUnmount(() => { controller.abort(); resetGallery() })

function confirmRemoval(item: Item) {
  selected.value = item
  stopService.value = canStop(item)
  removalError.value = ''
}
async function removePreview() {
  const item = selected.value
  if (!item || busy.value) return
  const { signal } = controller
  const stop = stopService.value
  busy.value = true
  removalError.value = ''
  try {
    const query = new URLSearchParams({ registration: String(item.registration), stop: String(stop) })
    const { result } = await req<Removal>(previewPath(item) + '?' + query, { method: 'DELETE', signal })
    if (signal.aborted) return
    selected.value = undefined
    if (result === 'stopped') toast.success(t('projects.shots.stopped', { port: item.port }))
    else if (result === 'shared') toast.show(t('projects.shots.shared'))
    else toast.show(t(stop ? 'projects.shots.kept' : 'projects.shots.removed'))
    // Even if reloading fails, never leave a revoked card actionable.
    const current = page.value
    if (current?.items.some(row => row.registration === item.registration)) {
      page.value = { ...current, items: current.items.filter(row => row.registration !== item.registration), total: current.total - 1 }
    }
    await load()
  } catch (error) {
    if (signal.aborted) return
    const status = (error as { status?: number })?.status
    if (status === 401 || status === 403 || status === 404) {
      toast.warn(t('projects.shots.changed'))
      await load(true)
    } else {
      removalError.value = status === 409 ? t('projects.shots.stopFailed') : codedErrorMessage(error) || t('projects.shots.removeFailed')
    }
  } finally {
    if (!signal.aborted) busy.value = false
  }
}
async function update(item?: Item, remove = false) {
  if (busy.value || (!item && !props.owner)) return
  busy.value = true
  const { signal } = controller
  try {
    if (item) {
      await req(previewPath(item) + '/thumbnail' + (remove ? '' : '/refresh') + '?registration=' + item.registration, {
        method: remove ? 'DELETE' : 'POST', signal,
      })
    } else {
      await req(projectPath.value + '/preview-policy', {
        method: 'PATCH', body: JSON.stringify({ enabled: !page.value?.auto }), signal,
      })
    }
    if (!signal.aborted) await load()
  } catch (error) {
    if (!signal.aborted) reportError(error)
  } finally {
    if (!signal.aborted) busy.value = false
  }
}
async function open(item: Item) {
  const target = window.open('about:blank', '_blank')
  const { signal } = controller
  if (target) target.opener = null
  try {
    const { preview } = await conversations.sessionPreview(item.sessionId, { signal })
    if (signal.aborted || !target || !preview || preview.sessionId !== item.sessionId || preview.port !== item.port) throw Error()
    const direct = preview.kind === 'port' && preview.mode === 'direct' && !preview.url && preview.directUrl
    const href = preview.url || direct || preview.proxyUrl
    if (!href) throw Error()
    const url = new URL(href, location.origin)
    if (!['http:', 'https:'].includes(url.protocol)) throw Error()
    let address = url.href
    // Only the dedicated application origin supports the conversation drawer.
    if (direct && conversations.conversationEmbedTicket) {
      try {
        const ticket: { sessionId: string; ticket: string } = await conversations.conversationEmbedTicket(item.sessionId)
        if (ticket.sessionId !== item.sessionId || !ticket.ticket) throw Error()
        address = directPreviewEmbedUrl(address, ticket, theme.value, locale.value)
      } catch {
        if (!signal.aborted) toast.warn(t('pages.appPreview.directChatUnavailable'))
      }
    }
    if (signal.aborted || target.closed) throw Error()
    target.location.replace(address)
  } catch (error) {
    target?.close()
    if (!signal.aborted) reportError(error)
  }
}
</script>

<template>
  <section class="previews">
    <div class="section-heading gallery-heading">
      <h2>{{ t('projects.shots.title') }} <span class="total" v-if="page">{{ page.total }}</span></h2>
      <div class="controls">
        <label v-if="owner && page" class="auto-shot">
          {{ t('projects.shots.auto') }}
          <AppSwitch :model-value="page.auto" :aria-label="t('projects.shots.auto')" :disabled="busy" @update:model-value="update()" />
        </label>
        <AppSelect class="workspace-filter" v-model="space" variant="ghost" size="sm" :options="options" :aria-label="t('projects.hub.spaces')">
          <template #leading><Icon name="folder" :size="15" /></template>
        </AppSelect>
      </div>
    </div>
    <div v-if="failed" role="alert">{{ t('projects.hub.failed') }} <AppButton @click="load()">{{ t('projects.hub.retry') }}</AppButton></div>
    <AppSkeleton v-if="!page && !failed" />
    <template v-if="page">
      <div v-if="!page.items.length" class="empty">
        <Icon name="monitor" :size="28" />
        {{ t('projects.shots.empty') }}
      </div>
      <div v-else class="gallery">
        <article class="preview" v-for="item in page.items" :key="item.registration">
          <div class="cover">
            <button class="shot" :aria-label="t('projects.shots.open') + ' · ' + name(item)" :title="t('projects.shots.open')" @click="open(item)">
              <template v-if="item.thumbnail?.version && !broken.has(item.thumbnail.version)">
                <span v-if="!loaded.has(item.thumbnail.version)" class="app-skeleton__block absolute inset-0" />
                <img :key="item.thumbnail.version" loading="lazy" :src="image(item, 640)" alt="" width="1280" height="720"
                  :srcset="[640, 1280, 2560].map(w => image(item, w) + ' ' + w + 'w').join(', ')" sizes="(max-width: 720px) 96vw, 42vw"
                  @load="loaded.add(item.thumbnail.version)" @error="broken.add(item.thumbnail.version)" />
              </template>
              <span v-else-if="item.domain" class="placeholder">
                <Icon name="globe" :size="25" />
                <span class="truncate">{{ item.domain }}</span>
              </span>
              <span v-else-if="item.thumbnail?.pending" class="placeholder">
                <Icon name="spinner" :size="22" />{{ t('projects.shots.pending') }}
              </span>
              <span v-else-if="item.thumbnail?.failed || (item.thumbnail?.version && broken.has(item.thumbnail.version))" class="placeholder">
                <Icon name="image-off" :size="24" />{{ t('projects.shots.failed') }}
              </span>
              <span v-else class="placeholder">
                <Icon name="monitor" :size="25" />{{ t('projects.shots.open') }}
              </span>
              <span class="launch"><Icon name="arrow-up" :size="17" /></span>
            </button>
            <button v-if="item.thumbnail?.version && broken.has(item.thumbnail.version)" class="retry" @click="retryDownload(item.thumbnail.version)">
              <Icon name="refresh" :size="13" />{{ t('projects.hub.retry') }}
            </button>
          </div>
          <div class="info">
            <div class="preview-title">
              <h3><button class="truncate" :title="name(item)" @click="open(item)">{{ name(item) }}</button></h3>
              <span class="port" :title="health(item)">
                <template v-if="item.port">
                  <span class="dot" :class="{ live: item.running && item.healthy, failed: item.running && item.healthy === false }" />
                  <span class="sr-only">{{ health(item) }}</span>
                  <code>{{ item.port }}</code>
                </template>
                <template v-else><Icon name="globe" :size="12" />{{ health(item) }}</template>
              </span>
              <OptionsMenu class="more" :test-id="'preview-actions-' + item.registration" :label="t('projects.more') + ' · ' + name(item)" v-slot="{ close }">
                <div class="metadata">
                  <div v-if="workspace(item)">
                    <Icon name="folder" :size="14" />
                    <span class="truncate" :title="workspace(item)">{{ workspace(item) }}</span>
                  </div>
                  <div v-if="item.port"><Icon name="server" :size="14" />{{ health(item) }}</div>
                  <div v-if="item.thumbnail?.pending"><Icon name="spinner" :size="14" />{{ t('projects.shots.pending') }}</div>
                  <div v-else-if="item.thumbnail?.failed"><Icon name="image-off" :size="14" />{{ t('projects.shots.failed') }}</div>
                  <div v-else-if="item.thumbnail?.takenAt">
                    <Icon name="image" :size="14" />
                    <time :title="new Date(item.thumbnail.takenAt).toLocaleString(locale)">{{ takenAt.format(item.thumbnail.takenAt) }}</time>
                  </div>
                </div>
                <button data-picker-opt @click="close(); open(item)"><Icon name="arrow-up" class="diagonal" :size="16" />{{ t('projects.shots.open') }}</button>
                <RouterLink data-picker-opt :to="sessionPath(item)" @click="close()">
                  <Icon name="chat" :size="15" />{{ t('projects.shots.session') }}
                </RouterLink>
                <template v-if="item.thumbnail">
                  <button data-picker-opt :disabled="busy || item.thumbnail.pending || !item.running" @click="close(); update(item)"><Icon name="refresh" :size="15" />{{ t('projects.shots.refresh') }}</button>
                  <button v-if="item.thumbnail.version || item.thumbnail.pending" data-picker-opt :disabled="busy" @click="close(); update(item, true)"><Icon name="trash" :size="15" />{{ t('projects.shots.clear') }}</button>
                </template>
              </OptionsMenu>
            </div>
            <div class="actions">
              <RouterLink class="session" :to="sessionPath(item)" :title="t('projects.shots.session') + ' · ' + sessionTitle(item)">
                <Icon name="chat" :size="15" />
                <span class="sr-only">{{ t('projects.shots.session') }}</span>
                <span class="truncate">{{ sessionTitle(item) }}</span>
                <Icon name="arrow-up" class="diagonal" :size="14" />
              </RouterLink>
              <button class="remove" :disabled="busy" @click="confirmRemoval(item)">
                <Icon v-if="canStop(item)" name="stop" class="stop-icon" :size="14" />
                <Icon v-else name="close" :size="15" />{{ removalLabel(canStop(item)) }}
              </button>
            </div>
          </div>
        </article>
      </div>
      <div class="flex gap-3" v-if="cursor || page.total > pageSize">
        <AppButton :disabled="!cursor" @click="cursor -= pageSize">{{ t('projects.shots.prev') }}</AppButton>
        <AppButton :disabled="cursor + pageSize >= page.total" @click="cursor += pageSize">{{ t('projects.shots.next') }}</AppButton>
      </div>
    </template>
    <AppModal :open="!!selected" appearance="action" :title="removalLabel(stopService)" :width="410" trap-focus close-on-esc
      :close-label="t('projects.life.cancel')" @close="!busy && (selected = undefined)">
      <div v-if="selected" class="confirmation">
        <div class="target">
          <div class="target-thumb">
            <img v-if="selected.thumbnail?.version && loaded.has(selected.thumbnail.version)" :src="image(selected, 640)" alt="" />
            <Icon v-else :name="selected.port ? 'monitor' : 'globe'" :size="20" />
          </div>
          <div class="min-w-0">
            <strong :title="name(selected)">{{ name(selected) }}</strong>
            <p class="truncate" :title="sessionTitle(selected)">{{ sessionTitle(selected) }}</p>
          </div>
        </div>
        <p>{{ t('projects.shots.confirm') }} <template v-if="!canStop(selected)">{{ t(selected.port ? 'projects.shots.inactiveHint' : 'projects.shots.externalHint') }}</template></p>
        <label v-if="canStop(selected)" class="release">
          <span>
            <strong>{{ t('projects.shots.release', { port: selected.port }) }}</strong>
            <span aria-live="polite">{{ t(stopService ? 'projects.shots.stopHint' : 'projects.shots.keepHint') }}</span>
          </span>
          <AppSwitch v-model="stopService" :disabled="busy" :aria-label="t('projects.shots.release', { port: selected.port })" @update:model-value="removalError = ''" />
        </label>
        <p v-if="removalError" role="alert" class="text-err">{{ removalError }}</p>
      </div>
      <template #footer>
        <AppButton variant="outline" :disabled="busy" @click="selected = undefined">{{ t('projects.life.cancel') }}</AppButton>
        <AppButton variant="danger" class="action-danger" :loading="busy" data-testid="confirm-remove-preview" @click="removePreview">{{ removalLabel(stopService) }}</AppButton>
      </template>
    </AppModal>
  </section>
</template>
<style scoped>
.previews { container-type: inline-size; }
.gallery-heading { flex-wrap: wrap; }
.gallery-heading h2 { flex: none; }
.controls, .auto-shot, .preview-title, .port, .actions, .actions > * {
  display: flex;
  align-items: center;
  min-width: 0;
}
.controls { max-width: 100%; gap: 16px; font-size: 13px; color: var(--muted); }
.auto-shot { cursor: pointer; gap: 9px; flex: none; }
.auto-shot::after { content: ""; height: 16px; width: 1px; background: var(--line); margin-left: 9px; }
.auto-shot .app-switch { zoom: .85; }
.workspace-filter { min-width: 0; max-width: 220px; margin-left: -7px; }
.workspace-filter :deep(.app-select-trigger) { font-size: 13px; color: rgb(var(--c-txt)); gap: 7px; }
.workspace-filter :deep(svg) { flex: none; color: var(--muted); }
.gallery {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 318px), 1fr));
  gap: 28px 22px;
}
.preview { min-width: 0; }
.cover { position: relative; }
.shot {
  position: relative;
  display: grid;
  place-items: center;
  width: 100%;
  aspect-ratio: 16/9;
  background: var(--soft);
  color: var(--muted);
  border-radius: 13px;
  overflow: hidden;
  box-shadow: 0 2px 4px rgb(22 27 40 / .04);
  transition: box-shadow .18s;
}
.shot::after {
  content: "";
  position: absolute;
  inset: 0;
  border-radius: inherit;
  border: 1px solid light-dark(rgb(19 29 49 / .10), rgb(255 255 255 / .12));
}
.shot img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.launch {
  position: absolute;
  top: 11px;
  right: 11px;
  width: 30px;
  height: 30px;
  display: grid;
  place-items: center;
  background: rgb(var(--c-surface) / .96);
  box-shadow: 0 1px 5px rgb(0 0 0 / .12);
  border-radius: 9px;
  color: rgb(var(--c-txt));
  opacity: 0;
  transition: opacity .16s;
}
.launch svg, .diagonal { transform: rotate(45deg); }
.shot:is(:hover,:focus-visible) { box-shadow: 0 3px 10px rgb(22 27 40 / .10); }
.shot:is(:hover,:focus-visible) .launch { opacity: 1; }
.placeholder, .empty { display: grid; justify-items: center; gap: 10px; color: var(--muted); font-size: 13px; }
.placeholder { max-width: 85%; min-width: 0; }
.placeholder span { max-width: 100%; }
.empty { padding: 64px 12px; }
.info { padding: 10px 2px 0; }
.preview-title { gap: 9px; }
.preview-title h3 { min-width: 0; font-size: 15px; font-weight: 600; letter-spacing: -.15px; }
.preview-title h3 button { display: block; max-width: 100%; text-align: left; }
.port {
  flex: none;
  gap: 6px;
  border-radius: 6px;
  padding: 2px 7px;
  font-size: 11px;
  background: rgb(var(--c-txt) / .045);
  color: var(--muted);
}
.dot { width: 6px; height: 6px; border-radius: 50%; background: var(--muted); }
.dot.live { background: var(--green); }
.dot.failed { background: var(--danger); }
.more { margin-left: auto; }
.metadata:not(:empty) {
  display: grid;
  gap: 8px;
  padding: 9px 10px 12px;
  margin-bottom: 4px;
  border-bottom: 1px solid rgb(var(--c-line));
  color: rgb(var(--c-txt2));
  font-size: 12px;
}
.metadata > div { display: flex; align-items: center; min-width: 0; gap: 9px; }
.metadata svg { flex: none; }
.retry {
  position: absolute;
  bottom: 12px;
  left: 50%;
  transform: translateX(-50%);
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  color: var(--teal);
  font-size: 13px;
}
.actions { gap: 10px; justify-content: space-between; margin-top: 1px; }
.actions > * { min-height: 32px; font-size: 13px; gap: 6px; border-radius: 7px; }
.session { color: var(--muted); }
.session:is(:hover,:focus-visible) { color: var(--teal); }
.actions svg { flex: none; }
.session:hover span.truncate { text-decoration: underline; text-underline-offset: 3px; }
.actions .remove { color: var(--muted); font-size: 12px; padding-inline: 7px; flex: none; }
.stop-icon { border: 1.2px solid currentColor; border-radius: 50%; }
.remove:hover:enabled { color: var(--danger); background: color-mix(in srgb, var(--danger) 7%, transparent); }
h3 button:hover { color: var(--teal); }
button:disabled { opacity: .5; }
.preview :is(button,a):focus-visible { outline: 2px solid var(--teal); outline-offset: -2px; }
.confirmation { display: grid; gap: 16px; color: rgb(var(--c-txt2)); font-size: 13px; line-height: 1.6; }
.target, .release { display: flex; align-items: center; gap: 12px; }
.target-thumb {
  display: grid;
  place-items: center;
  flex: none;
  width: 76px;
  aspect-ratio: 16/10;
  background: rgb(var(--c-elevated));
  border: 1px solid rgb(var(--c-line));
  overflow: hidden;
  border-radius: 8px;
}
.target-thumb img { width: 100%; height: 100%; object-fit: cover; }
.confirmation strong { display: block; font-size: 14px; font-weight: 600; color: rgb(var(--c-txt)); overflow-wrap: anywhere; }
.target p, .release span span { display: block; margin-top: 2px; font-size: 12px; }
.release { justify-content: space-between; cursor: pointer; border-top: 1px solid rgb(var(--c-line)); padding-top: 14px; }
@container (max-width: 430px) {
  .controls { gap: 10px; font-size: 12px; }
  .auto-shot { gap: 6px; }
  .auto-shot::after { margin-left: 4px; }
  .workspace-filter { margin-left: -4px; }
  .workspace-filter :deep(.app-select-trigger) { font-size: 12px; gap: 4px; }
  .workspace-filter :deep([data-icon=folder]) { display: none; }
  .gallery { gap: 20px; }
  .info { padding-top: 8px; }
}
@media (pointer: coarse) {
  .actions > *, .more :deep(.conversation-picker__trigger) { min-height: 40px; }
  .more :deep(.conversation-picker__trigger) { min-width: 40px; }
}
@media (prefers-reduced-motion: reduce) {
  .launch, .shot { transition: none; }
}
</style>
