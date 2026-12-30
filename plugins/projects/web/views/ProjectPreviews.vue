<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSwitchRow from '@/components/ui/AppSwitchRow.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import Icon from '@/components/ui/Icon.vue'
import { BASE, req } from '@/plugins/api/transport/httpCore'
import type { PreviewPort } from '@/plugins/api/transport/apiTypes'
import type { components } from '@/plugins/api/schemas'
import { useProjects } from '../contracts/useProjects'

type Page = components['schemas']['ProjectPreviews']
type Item = Page['items'][number]
const props = defineProps<{ projectId: string; owner?: boolean }>()
const { t } = useI18n()
const { projects } = useProjects()
const spaces = computed(() => projects.value.find(p => p.id === props.projectId)?.spaces ?? [])
const options = computed(() => [{ label: t('projects.shots.all'), value: '' }, ...spaces.value.map(s => ({ value: s.id, label: s.name }))])
const space = ref('')
const cursor = ref(0)
const page = ref<Page>()
const failed = ref(false)
const busy = ref(false)
const loaded = ref(new Set<string>())
const broken = ref(new Set<string>())
const retries = ref(new Map<string, number>())
const projectPath = computed(() => '/projects/' + encodeURIComponent(props.projectId))
const previewPath = (item: Item) => '/conversations/' + encodeURIComponent(item.sessionId) + '/preview'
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
    const { preview } = await req<{ preview?: PreviewPort }>(previewPath(item), { signal })
    const href = preview?.url || preview?.directUrl || preview?.proxyUrl
    if (signal.aborted || !href || !preview || preview.sessionId !== item.sessionId || !target) throw Error()
    const url = new URL(href, location.origin)
    if (!['http:', 'https:'].includes(url.protocol)) throw Error()
    target.location.replace(url.href)
  } catch (error) {
    target?.close()
    if (!signal.aborted) reportError(error)
  }
}
</script>

<template>
  <section class="previews">
    <div class="section-heading">
      <h2>{{ t('projects.shots.title') }} <span class="total" v-if="page">{{ page.total }}</span></h2>
      <AppSelect class="workspace-filter" v-model="space" :options="options" :aria-label="t('projects.hub.spaces')" />
    </div>
    <div v-if="failed" role="alert">{{ t('projects.hub.failed') }} <AppButton @click="load()">{{ t('projects.hub.retry') }}</AppButton></div>
    <AppSkeleton v-if="!page && !failed" />
    <template v-if="page">
      <AppSwitchRow v-if="owner" class="mb-4 rounded-lg border border-line" :label="t('projects.shots.auto')"
        :model-value="page.auto" :disabled="busy" @update:model-value="update()" />
      <div v-if="!page.items.length" class="panel empty-row">{{ t('projects.shots.empty') }}</div>
      <div v-else class="gallery">
        <article class="panel preview" v-for="item in page.items" :key="item.sessionId + item.registration">
          <button class="shot" :aria-label="t('projects.shots.open')" @click="open(item)">
            <template v-if="item.thumbnail?.version && !broken.has(item.thumbnail.version)">
              <span v-if="!loaded.has(item.thumbnail.version)" class="app-skeleton__block absolute inset-0" />
              <img :key="item.thumbnail.version" loading="lazy" :src="image(item, 640)" alt="" width="1280" height="720"
                :srcset="[640, 1280, 2560].map(w => image(item, w) + ' ' + w + 'w').join(', ')" sizes="(max-width: 720px) 96vw, 42vw"
                @load="loaded.add(item.thumbnail.version)" @error="broken.add(item.thumbnail.version)" />
            </template>
            <span v-else-if="item.thumbnail?.pending" class="app-skeleton__block absolute inset-0">{{ t('projects.shots.pending') }}</span>
            <span v-else>{{ item.domain || t(item.thumbnail?.failed ? 'projects.shots.failed' : 'projects.shots.waiting') }}</span>
          </button>
          <div class="info">
            <div class="preview-title">
              <h3 class="truncate">{{ item.label || item.domain || item.title }}</h3>
              <code v-if="item.port">:{{ item.port }}</code>
              <button class="open" :aria-label="t('projects.shots.open')" @click="open(item)"><Icon name="external-link" :size="16" /></button>
            </div>
            <div class="metadata">
              <span class="truncate">{{ spaces.find(s => s.id === item.spaceId)?.name }}</span>
              <RouterLink class="truncate underline" :to="'/conversations/' + encodeURIComponent(item.sessionId)">{{ item.title }}</RouterLink>
            </div>
            <div v-if="item.port" class="metadata">
              <span v-if="!item.running">{{ t('projects.shots.paused') }}</span>
              <span v-else-if="item.healthy == null">{{ t('projects.shots.unknown') }}</span>
              <span v-else>{{ t(item.healthy ? 'projects.shots.reachable' : 'projects.shots.unreachable') }}</span>
            </div>
            <div v-if="item.thumbnail" class="actions">
              <small v-if="item.thumbnail.pending">{{ t('projects.shots.pending') }}</small>
              <small v-else-if="item.thumbnail.failed">{{ t('projects.shots.failed') }}</small>
              <small v-if="item.thumbnail.takenAt">{{ new Date(item.thumbnail.takenAt).toLocaleString() }}</small>
              <button v-if="item.thumbnail.version && broken.has(item.thumbnail.version)" @click="retryDownload(item.thumbnail.version)">{{ t('projects.hub.retry') }}</button>
              <button :disabled="busy || item.thumbnail.pending || !item.running" @click="update(item)">{{ t('projects.shots.refresh') }}</button>
              <button v-if="item.thumbnail.version || item.thumbnail.pending" :disabled="busy" :aria-label="t('projects.shots.clear')" @click="update(item, true)"><Icon name="trash" :size="14" /></button>
            </div>
          </div>
        </article>
      </div>
      <div class="flex gap-3" v-if="cursor || page.total > 24">
        <AppButton :disabled="!cursor" @click="cursor -= 24">{{ t('projects.shots.prev') }}</AppButton>
        <AppButton :disabled="cursor + 24 >= page.total" @click="cursor += 24">{{ t('projects.shots.next') }}</AppButton>
      </div>
    </template>
  </section>
</template>
<style scoped>
.previews { container-type:inline-size }
.workspace-filter { max-width:54% }
.gallery { display:grid; grid-template-columns:repeat(auto-fill,minmax(min(100%,350px),1fr)); gap:20px }
.shot { position:relative; display:grid; place-items:center; width:100%; aspect-ratio:16/9; background:var(--soft); color:var(--muted); overflow:hidden; border-bottom:1px solid var(--line) }
.shot img { width:100%; height:100%; object-fit:cover }
.info { padding:16px var(--pad) }
.preview-title,.metadata,.actions { display:flex; align-items:center; gap:10px }
h3 { font-weight:600; font-size:15px }
.open { margin-left:auto }
.metadata,.actions,code { color:var(--muted); font-size:12px }
.metadata { margin-top:6px }
.actions { border-top:1px solid var(--line); padding-top:13px; margin-top:14px; flex-wrap:wrap }
.actions small { margin-right:auto; font-size:12px }
button:hover:not(:disabled),a:hover { color:var(--teal) }
button:disabled { opacity:.5 }
</style>
