<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSwitch from '@/components/ui/AppSwitch.vue'
import { req } from '@/plugins/api/transport/httpCore'
import type { components } from '@/plugins/api/schemas'

type Service = components['schemas']['ProjectService']
type Reply = components['schemas']['ProjectServiceReply']
type Action = components['schemas']['ProjectServiceInput']['action']
const props = defineProps<{ projectId: string; owner?: boolean; removalSpaces?: string[] }>()
const emit = defineEmits<{ cleared: [] }>()
// The deletion preview fixes the set of affected workspaces for this dialog.
const removal = props.removalSpaces && new Set(props.removalSpaces)
const confirming = ref<string>()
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
const output = ref<Reply & { logRunId: string }>()
const selectedRuns = ref<Record<string, string>>({})
let checkTimer: number | undefined
const controller = new AbortController()
const spaces = computed(() => projects.value.find(p => p.id === props.projectId)?.spaces ?? [])
const choices = computed(() => spaces.value.filter(s => s.ready && !s.removalPending).flatMap(s =>
  s.repos.filter(r => r.ready).map(r => ({
    label: s.name + ' / ' + r.name, key: s.id + '/' + r.repositoryId, spaceId: s.id, repositoryId: r.repositoryId,
  }))))
function edit(row?: Service) {
  draft.value = row ? { ...row, environmentRef: row.environmentRef ?? '' } : {
    id: '', name: '', spaceId: '', repositoryId: '', directory: '.', command: '',
    port: 0, healthPath: '', revision: 0, runId: '', runVersion: 0, shared: false, environmentRef: '',
  }
  checkout.value = row ? row.spaceId + '/' + row.repositoryId : choices.value[0]?.key ?? ''
}
function save() {
  const selected = choices.value.find(c => c.key === checkout.value)
  if (draft.value && selected) void perform('save', { ...draft.value, spaceId: selected.spaceId, repositoryId: selected.repositoryId })
}
function selectedRun(row: Service) {
  return status.value[row.id]?.recentRuns?.find(run => run.runId === selectedRuns.value[row.id])?.runId ?? row.runId
}
function selectRun(row: Service, event: Event) {
  selectedRuns.value[row.id] = (event.target as HTMLSelectElement).value
  output.value = undefined
  void perform('logs', row)
}
function call(action: Action, service: Service, cursor = 0, logRunId?: string) {
  return req<Reply>(path, { method: 'POST', body: JSON.stringify({ action, service, cursor, logRunId }), signal: controller.signal })
}
async function refresh() {
  if (busy.value) return
  busy.value = true
  confirming.value = undefined
  failed.value = false
  try {
    const rows = await req<Service[]>(path, { signal: controller.signal })
    if (controller.signal.aborted) return
    services.value = removal ? rows.filter(row => removal.has(row.spaceId)) : rows
    if (removal && !services.value.length) emit('cleared')
    status.value = {}
    const pending = [...services.value]
    async function worker() {
      while (pending.length && !controller.signal.aborted) {
        const row = pending.shift()!
        try { status.value[row.id] = await call('status', row) } catch { failed.value = true }
      }
    }
    await Promise.all([worker(), worker(), worker()])
    const current = output.value
    if (current && !services.value.some(row =>
      row.id === current.service.id && row.revision === current.service.revision &&
      status.value[row.id]?.available && selectedRun(row) === current.logRunId,
    )) output.value = undefined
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
  confirming.value = undefined
  busy.value = true
  failed.value = false
  try {
    const runId = selectedRun(service)
    const previous = action === 'logs' && output.value?.logRunId === runId ? output.value : undefined
    let result = await call(action === 'restart' ? 'stop' : action, service, previous?.next, action === 'logs' ? runId : undefined)
    if (action === 'restart' && !result.running && !result.unknown && result.available) result = await call('start', service)
    if (action === 'logs' && result.available && !result.unknown) {
      output.value = { ...result, logRunId: runId, log: ((result.gap ? '' : previous?.log ?? '') + result.log).slice(-65536) }
    } else {
      output.value = undefined
      delete selectedRuns.value[service.id]
    }
    if (action === 'save' || action === 'remove') {
      if (result.unknown) {
        if (removal) status.value[service.id] = result
        failed.value = true
        return
      }
      draft.value = undefined
      busy.value = false
      await refresh()
      return
    }
    services.value = services.value.map(row => row.id === service.id ? result.service : row)
    status.value[service.id] = result
  } catch {
    // Drop the old run output when this grant or receipt is no longer valid.
    output.value = undefined
    if (removal) delete status.value[service.id]
    failed.value = true
  } finally {
    busy.value = false
  }
}
function label(row: Service) {
  const info = status.value[row.id]
  if (removal && !row.runId && info) return 'idle'
  if (!info || info.unknown) return 'unknown'
  if (!info.available) return 'offline'
  if (info.failed) return 'failed'
  return info.running ? 'active' : 'idle'
}
// Unpublishing a definition does not change the project membership.
// Recheck the visible log independently while a collaborator is reading it.
async function checkLogAccess() {
  const current = output.value
  if (busy.value || !current || props.owner) return
  try {
    const rows = await req<Service[]>(path, { signal: controller.signal })
    if (current !== output.value || controller.signal.aborted || busy.value) return
    if (rows.some(row => row.id === current.service.id && row.shared && row.revision === current.service.revision)) return
    services.value = rows
    output.value = undefined
    void refresh()
  } catch {
    if (current !== output.value || controller.signal.aborted) return
    services.value = []
    output.value = undefined
    failed.value = true
  }
}
onMounted(() => {
  if (removal && !props.owner) return
  void refresh()
  if (!props.owner) checkTimer = window.setInterval(checkLogAccess, 5000)
})
onBeforeUnmount(() => {
  window.clearInterval(checkTimer)
  controller.abort()
})
</script>

<template>
  <section v-if="removal && owner" data-testid="workspace-services">
    <div class="flex items-center justify-between">
      <h3 class="font-medium text-txt">{{ t('pages.svc.linked') }}</h3>
      <AppButton variant="ghost" icon="refresh" :disabled="busy" :aria-label="t('pages.svc.refresh')"
        :title="t('pages.svc.refresh')" @click="refresh" />
    </div>
    <p v-if="failed" role="alert" class="text-xs text-err">{{ t('pages.svc.error') }}</p>
    <AppSkeleton v-if="loading" />
    <ul v-else class="max-h-52 divide-y divide-line overflow-y-auto">
      <li v-for="row in services" :key="row.id" class="flex flex-wrap items-center gap-2 py-2">
        <div class="min-w-24 flex-1">
          <p class="font-medium text-txt">{{ row.name }}</p>
          <p class="text-xs text-txt3">{{ spaces.find(s => s.id === row.spaceId)?.name }} · {{ t('pages.svc.' + label(row)) }}</p>
        </div>
        <AppButton v-if="status[row.id]?.running || (row.runId && status[row.id]?.unknown)"
          :disabled="busy" @click="perform('stop', row)">{{ t('pages.svc.stop') }}</AppButton>
        <template v-else-if="status[row.id] && (!row.runId || !status[row.id]?.unknown)">
          <template v-if="confirming === row.id">
            <AppButton variant="ghost" @click="confirming = undefined">{{ t('pages.svc.cancel') }}</AppButton>
            <AppButton variant="danger" :disabled="busy" @click="perform('remove', row)">{{ t('pages.svc.confirmRemove') }}</AppButton>
          </template>
          <AppButton v-else :disabled="busy" @click="confirming = row.id">{{ t('pages.svc.remove') }}</AppButton>
        </template>
      </li>
    </ul>
  </section>
  <section v-else-if="!removal">
    <div class="flex flex-wrap items-center gap-2">
      <h2 class="mr-auto text-base font-semibold">{{ t('pages.svc.title') }} · {{ services.length }}</h2>
      <AppButton :disabled="busy" @click="refresh">{{ t('pages.svc.refresh') }}</AppButton>
      <AppButton v-if="owner" icon="plus" :disabled="busy" @click="edit()">{{ t('pages.svc.new') }}</AppButton>
    </div>
    <p class="my-3 text-xs text-txt3">{{ t('pages.svc.hint') }}</p>
    <p v-if="failed" role="alert" class="my-3 text-sm text-err">{{ t('pages.svc.error') }}</p>
    <form v-if="draft && owner" @submit.prevent="save">
      <label>{{ t('pages.svc.name') }}<input v-model.trim="draft.name" required maxlength="100" /></label>
      <label>{{ t('pages.svc.space') }}
        <select v-model="checkout" required><option v-for="c in choices" :key="c.key" :value="c.key">{{ c.label }}</option></select>
      </label>
      <label>{{ t('pages.svc.directory') }}<input v-model.trim="draft.directory" required /></label>
      <label>{{ t('pages.svc.command') }}<input v-model.trim="draft.command" required maxlength="2048" autocomplete="off" /></label>
      <label>{{ t('pages.svc.port') }}<input v-model.number="draft.port" type="number" min="0" max="65535" required /></label>
      <label>{{ t('pages.svc.health') }}<input v-model.trim="draft.healthPath" /></label>
      <label>{{ t('pages.svc.environment') }}
        <select v-model="draft.environmentRef">
          <option value="">{{ t('pages.svc.defaultEnvironment') }}</option>
          <option value="sandbox.env">{{ t('pages.svc.sandboxModes') }}</option>
        </select>
        <small v-if="draft.environmentRef">{{ t('pages.svc.modeHint') }}</small>
      </label>
      <div class="flex items-start gap-2">
        <AppSwitch v-model="draft.shared" :aria-label="t('pages.svc.share')" />
        <span class="text-sm">{{ t('pages.svc.share') }}<br /><small>{{ t('pages.svc.shareHint') }}</small></span>
      </div>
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
          <strong>{{ row.name }}</strong>
          <small v-if="owner">{{ t(row.shared ? 'pages.svc.shared' : 'pages.svc.private') }}</small><code v-if="row.port">:{{ row.port }}</code>
          <small :class="{ live: status[row.id]?.running }">{{ t('pages.svc.' + label(row)) }}</small>
          <small v-if="row.port && status[row.id]?.running">{{ t(status[row.id]?.ready ? 'pages.svc.ready' : 'pages.svc.notReady') }}</small>
        </div>
        <p>{{ choices.find(c => c.spaceId === row.spaceId && c.repositoryId === row.repositoryId)?.label }} · v{{ row.revision }}</p>
        <p v-if="status[row.id]?.modesUnavailable" role="alert">{{ t('pages.svc.modeUnavailable') }}</p>
        <code v-if="row.runId" class="text-xs text-txt3">v{{ row.runVersion }} · {{ row.runId.slice(0, 10) }}</code>
      </div>
      <div class="flex flex-wrap gap-2">
        <AppButton v-if="status[row.id]?.running || (row.runId && status[row.id]?.unknown)" :disabled="busy" @click="perform('stop', row)">{{ t('pages.svc.stop') }}</AppButton>
        <AppButton v-if="status[row.id]?.running" :disabled="busy || status[row.id]?.modesUnavailable" @click="perform('restart', row)">{{ t('pages.svc.restart') }}</AppButton>
        <template v-else-if="!status[row.id]?.unknown">
          <AppButton :disabled="!status[row.id]?.available || status[row.id]?.modesUnavailable || busy" @click="perform('start', row)">{{ t('pages.svc.start') }}</AppButton>
          <AppButton v-if="owner" :disabled="busy" @click="edit(row)">{{ t('pages.svc.edit') }}</AppButton>
          <AppButton v-if="owner" :disabled="busy" @click="perform('remove', row)">{{ t('pages.svc.remove') }}</AppButton>
        </template>
        <template v-if="row.runId && (owner || row.revision === row.runVersion)">
          <select v-if="status[row.id]?.recentRuns?.length" :value="selectedRun(row)" :aria-label="t('pages.svc.selectRun')"
            :disabled="busy" @change="selectRun(row, $event)">
            <option :value="row.runId">v{{ row.runVersion }} · {{ row.runId.slice(0, 10) }}</option>
            <option v-for="run in status[row.id]?.recentRuns" :key="run.runId" :value="run.runId">
              v{{ run.version }} · {{ run.runId.slice(0, 10) }}
            </option>
          </select>
          <AppButton :disabled="busy || !status[row.id]?.available" @click="perform('logs', row)">{{ t(output?.logRunId === selectedRun(row) ? 'pages.svc.more' : 'pages.svc.logs') }}</AppButton>
        </template>
      </div>
      <div v-if="output?.service.id === row.id" class="w-full">
        <p>{{ t('pages.svc.logRetention') }}</p>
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
