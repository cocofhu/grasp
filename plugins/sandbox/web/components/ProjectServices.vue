<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { req } from '@/plugins/api/transport/httpCore'
import type { components } from '@/plugins/api/schemas'

type Service = components['schemas']['ProjectService']
type Reply = components['schemas']['ProjectServiceReply']
type Action = components['schemas']['ProjectServiceInput']['action']
const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const { projects } = useProjects()
const path = '/projects/' + encodeURIComponent(props.projectId) + '/services'
const services = ref<Service[]>([])
const status = ref<Record<string, Reply>>({})
const busy = ref(false)
const loading = ref(true)
const failed = ref(false)
const draft = ref<Service>()
const checkout = ref('')
const output = ref<Reply>()
const controller = new AbortController()
const spaces = computed(() => projects.value.find(p => p.id === props.projectId)?.spaces ?? [])
const choices = computed(() => spaces.value.filter(s => s.ready && !s.removalPending).flatMap(s =>
  s.repos.filter(r => r.ready).map(r => ({
    label: s.name + ' / ' + r.name, key: s.id + '/' + r.repositoryId, spaceId: s.id, repositoryId: r.repositoryId,
  }))))
function edit(row?: Service) {
  draft.value = row ? { ...row } : {
    id: '', name: '', spaceId: '', repositoryId: '', directory: '.', command: '',
    port: 0, healthPath: '', revision: 0, runId: '', runVersion: 0,
  }
  checkout.value = row ? row.spaceId + '/' + row.repositoryId : choices.value[0]?.key ?? ''
}
function save() {
  const selected = choices.value.find(c => c.key === checkout.value)
  if (draft.value && selected) void perform('save', { ...draft.value, spaceId: selected.spaceId, repositoryId: selected.repositoryId })
}
function call(action: Action, service: Service, cursor = 0) {
  return req<Reply>(path, { method: 'POST', body: JSON.stringify({ action, service, cursor }), signal: controller.signal })
}
async function refresh() {
  if (busy.value) return
  busy.value = true
  failed.value = false
  try {
    services.value = await req<Service[]>(path, { signal: controller.signal })
    status.value = {}
    const pending = [...services.value]
    async function worker() {
      while (pending.length && !controller.signal.aborted) {
        const row = pending.shift()!
        try { status.value[row.id] = await call('status', row) } catch { failed.value = true }
      }
    }
    await Promise.all([worker(), worker(), worker()])
    if (output.value && !services.value.some(row => row.runId === output.value?.service.runId)) output.value = undefined
  } catch {
    services.value = []
    output.value = undefined
    failed.value = true
  } finally {
    loading.value = false
    busy.value = false
  }
}
async function perform(action: Action | 'restart', service: Service) {
  if (busy.value) return
  busy.value = true
  failed.value = false
  try {
    const previous = action === 'logs' && output.value?.service.runId === service.runId ? output.value : undefined
    let result = await call(action === 'restart' ? 'stop' : action, service, previous?.next)
    if (action === 'restart' && !result.running && !result.unknown && result.available) result = await call('start', service)
    if (action === 'logs') {
      output.value = { ...result, log: ((result.gap ? '' : previous?.log ?? '') + result.log).slice(-65536) }
    } else output.value = undefined
    if (action === 'save' || action === 'remove') {
      if (result.unknown) { failed.value = true; return }
      draft.value = undefined
      busy.value = false
      await refresh()
      return
    }
    services.value = services.value.map(row => row.id === service.id ? result.service : row)
    status.value[service.id] = result
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}
function label(row: Service) {
  const info = status.value[row.id]
  if (!info || info.unknown) return 'unknown'
  if (!info.available) return 'offline'
  if (info.failed) return 'failed'
  return info.running ? 'active' : 'idle'
}
onMounted(refresh)
onBeforeUnmount(() => controller.abort())
</script>

<template>
  <section>
    <div class="flex flex-wrap items-center gap-2">
      <h2 class="mr-auto text-base font-semibold">{{ t('pages.svc.title') }} · {{ services.length }}</h2>
      <AppButton :disabled="busy" @click="refresh">{{ t('pages.svc.refresh') }}</AppButton>
      <AppButton icon="plus" :disabled="busy" @click="edit()">{{ t('pages.svc.new') }}</AppButton>
    </div>
    <p class="my-3 text-xs text-txt3">{{ t('pages.svc.hint') }}</p>
    <p v-if="failed" role="alert" class="my-3 text-sm text-err">{{ t('pages.svc.error') }}</p>
    <form v-if="draft" @submit.prevent="save">
      <label>{{ t('pages.svc.name') }}<input v-model.trim="draft.name" required maxlength="100" /></label>
      <label>{{ t('pages.svc.space') }}
        <select v-model="checkout" required><option v-for="c in choices" :key="c.key" :value="c.key">{{ c.label }}</option></select>
      </label>
      <label>{{ t('pages.svc.directory') }}<input v-model.trim="draft.directory" required /></label>
      <label>{{ t('pages.svc.command') }}<input v-model.trim="draft.command" required maxlength="2048" autocomplete="off" /></label>
      <label>{{ t('pages.svc.port') }}<input v-model.number="draft.port" type="number" min="0" max="65535" required /></label>
      <label>{{ t('pages.svc.health') }}<input v-model.trim="draft.healthPath" /></label>
      <div class="col-span-full flex gap-2">
        <AppButton type="submit" :disabled="!choices.length || busy">{{ t('pages.svc.save') }}</AppButton>
        <AppButton type="button" @click="draft = undefined">{{ t('pages.svc.cancel') }}</AppButton>
      </div>
    </form>
    <AppSkeleton v-if="loading" />
    <p v-else-if="!services.length && !failed" class="py-10 text-center text-txt3">{{ t('pages.svc.empty') }}</p>
    <article v-for="row in services" :key="row.id">
      <div class="min-w-0 flex-1">
        <div class="flex flex-wrap items-center gap-2">
          <strong>{{ row.name }}</strong><code v-if="row.port">:{{ row.port }}</code>
          <small :class="{ live: status[row.id]?.running }">{{ t('pages.svc.' + label(row)) }}</small>
          <small v-if="row.port && status[row.id]?.running">{{ t(status[row.id]?.ready ? 'pages.svc.ready' : 'pages.svc.notReady') }}</small>
        </div>
        <p>{{ choices.find(c => c.spaceId === row.spaceId && c.repositoryId === row.repositoryId)?.label }} · v{{ row.revision }}</p>
        <code v-if="row.runId" class="text-xs text-txt3">v{{ row.runVersion }} · {{ row.runId.slice(0, 10) }}</code>
      </div>
      <div class="flex flex-wrap gap-2">
        <AppButton v-if="status[row.id]?.running || (row.runId && status[row.id]?.unknown)" :disabled="busy" @click="perform('stop', row)">{{ t('pages.svc.stop') }}</AppButton>
        <AppButton v-if="status[row.id]?.running" :disabled="busy" @click="perform('restart', row)">{{ t('pages.svc.restart') }}</AppButton>
        <template v-else-if="!status[row.id]?.unknown">
          <AppButton :disabled="!status[row.id]?.available || busy" @click="perform('start', row)">{{ t('pages.svc.start') }}</AppButton>
          <AppButton :disabled="busy" @click="edit(row)">{{ t('pages.svc.edit') }}</AppButton>
          <AppButton :disabled="busy" @click="perform('remove', row)">{{ t('pages.svc.remove') }}</AppButton>
        </template>
        <AppButton v-if="row.runId" :disabled="busy || !status[row.id]?.available" @click="perform('logs', row)">{{ t(output?.service.runId === row.runId ? 'pages.svc.more' : 'pages.svc.logs') }}</AppButton>
      </div>
      <div v-if="output?.service.id === row.id" class="w-full">
        <p v-if="output.gap">{{ t('pages.svc.gap') }}</p>
        <pre>{{ output.log }}</pre>
      </div>
    </article>
  </section>
</template>
<style scoped>
article, form { padding:16px 0; border-top:1px solid var(--line); gap:14px; }
article { display:flex; align-items:center; flex-wrap:wrap; overflow-wrap:anywhere; }
article > div:first-child { min-width:min(100%,210px); }
article p,small { color:var(--muted); font-size:12px; margin-top:4px; }
.live { color:var(--teal); }
form { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(235px,100%),1fr)); }
label { display:grid; font-size:13px; gap:6px; min-width:0; }
input,select { background:var(--soft); color:inherit; border:1px solid var(--control-line); padding:8px; border-radius:8px; min-width:0; }
pre { padding:16px; background:#10141d; color:#e2ecee; max-height:320px; font-size:12px; overflow:auto; border-radius:10px; }
</style>
