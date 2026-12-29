<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { getFeatures } from '@/plugins/api/features'
import AppButton from '@/components/ui/AppButton.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import type { components } from '@/plugins/api/schemas'
import { req } from '@/plugins/api/transport/httpCore'
import { useProjects } from '../contracts/useProjects'

type Operation = components['schemas']['ProjectLifecycleView']
type Input = components['schemas']['ProjectLifecycleRequest']
const props = defineProps<{ projectId?: string }>()
const { t } = useI18n()
const router = useRouter()
const wake = getFeatures().widgets('projects.wake')[0]
const { refresh, selection } = useProjects()
const records = ref<Operation[]>([])
const loading = ref(true)
const busy = ref(false)
const error = ref(false)
const typed = ref('')
const review = ref<Operation>()
const fields = ['members', 'spaces', 'isolatedSpaces', 'busySpaces', 'repositories', 'sessions', 'otherSessions', 'services', 'points'] as const
const actions = ['archive', 'delete'] as const

function request(id: string, input: Input) {
  return req<Operation>('/projects/' + encodeURIComponent(id) + '/lifecycle', { method: 'POST', body: JSON.stringify(input) })
}
async function archives() {
  loading.value = true
  error.value = false
  try {
    records.value = await req<Operation[]>('/projects/archives')
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}
async function inspect(id: string, action: Input['action']) {
  if (busy.value) return
  error.value = false
  busy.value = true
  typed.value = ''
  review.value = undefined
  try {
    review.value = await request(id, { action })
  } catch {
    error.value = true
  } finally {
    busy.value = false
  }
}
async function confirm(row: Operation) {
  if (busy.value || row.blockers.length || (row.action === 'delete' && typed.value !== row.name)) return
  busy.value = true
  error.value = false
  try {
    const result = await request(row.id, {
      action: row.action, name: typed.value,
      ...(row.pending ? { resume: row.operation } : { confirmation: row.confirmation, expires: row.expires }),
    })
    review.value = undefined
    await refresh()
    if (!result.complete) {
      await router.replace({ path: '/project', query: { tab: 'archives' } })
      await archives()
      return
    }
    if (row.action === 'restore') selection.value = row.id
    await router.replace({ path: '/project', query: row.action === 'restore' ? { project: row.id } : {} })
  } catch {
    review.value = undefined
    await archives()
    error.value = true
  } finally {
    busy.value = false
  }
}
onMounted(archives)
</script>

<template>
  <section class="lifecycle">
    <div v-if="!projectId" class="flex"><AppButton @click="router.replace('/project')">{{ t('projects.life.back') }}</AppButton></div>
    <template v-else>
      <section v-for="action in actions" :key="action" class="row">
        <div>
          <h2>{{ t('projects.life.' + action) }}</h2>
          <p>{{ t('projects.life.' + action + 'Note') }}</p>
        </div>
        <AppButton :class="{ danger: action === 'delete' }" :disabled="busy" @click="inspect(projectId, action)">{{ t('projects.life.' + action) }}</AppButton>
      </section>
    </template>
    <div v-if="error" role="alert" class="danger">{{ t('projects.life.error') }}</div>
    <p v-if="busy" role="status">{{ t('projects.life.progress') }}</p>
    <section v-if="review" class="review" data-testid="project-confirm">
      <h2>{{ t('projects.life.confirm') }} · {{ review.name }}</h2>
      <p>{{ t('projects.life.' + review.action + 'Note') }}</p>
      <dl v-if="!review.pending">
        <div v-for="key in fields" :key="key">
          <dt>{{ t('projects.life.' + key) }}</dt>
          <dd>{{ review[key] ?? "—" }}</dd>
        </div>
      </dl>
      <p v-if="review.action === 'delete' && review.members > 1" class="danger">{{ t('projects.life.teamDelete') }}</p>
      <p v-if="review.running">{{ t('projects.life.running') }}</p>
      <p v-for="reason in review.blockers" :key="reason" class="danger" role="alert">{{ t('projects.life.' + (reason === 'sessions' ? 'activeSessions' : reason)) }}</p>
      <component v-if="wake && review.action === 'delete' && review.blockers.includes('checkout')"
        :is="wake.component" :key="review.id" :project-id="review.id" @recheck="inspect(review.id, 'delete')" />
      <label v-if="review.action === 'delete' && !review.blockers.length">
        {{ t('projects.life.name') }} · <strong>{{ review.name }}</strong>
        <input v-model="typed" :placeholder="review.name" autocomplete="off" />
      </label>
      <div class="mt-4 flex flex-wrap gap-2">
        <AppButton :disabled="busy || !!review.blockers.length || (review.action === 'delete' && typed !== review.name)"
          :class="{ danger: review.action === 'delete' }" @click="confirm(review)">{{ t('projects.life.' + review.action) }}</AppButton>
        <AppButton :disabled="busy" @click="review = undefined">{{ t('projects.life.cancel') }}</AppButton>
      </div>
    </section>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2>{{ t('projects.life.archives') }}</h2>
      <AppButton :disabled="busy || loading" @click="archives">{{ t('projects.life.refresh') }}</AppButton>
    </div>
    <AppSkeleton v-if="loading" />
    <p v-else-if="!error && !records.length">{{ t('projects.life.empty') }}</p>
    <section v-for="r in records" :key="r.id" class="row">
      <div>
        <strong>{{ r.name }}</strong>
        <p v-if="r.pending">{{ t('projects.life.' + r.action) }} · {{ t(r.failed ? 'projects.life.failed' : 'projects.life.pending') }}</p>
        <p>{{ t('projects.life.operation') }} · {{ r.operation }}</p>
      </div>
      <AppButton v-if="r.pending" :disabled="busy" @click="review = r; typed = ''">{{ t('projects.life.resume') }}</AppButton>
      <AppButton v-else :disabled="busy" @click="inspect(r.id, 'restore')">{{ t('projects.life.restore') }}</AppButton>
    </section>
  </section>
</template>

<style scoped>
.lifecycle { display:flex; flex-direction:column; gap:20px; padding-bottom:30px; overflow-wrap:anywhere; }
.row { display:flex; gap:16px; align-items:center; justify-content:space-between; flex-wrap:wrap; padding-bottom:20px; border-bottom:1px solid var(--line); }
.row > div { flex:1 1 270px; min-width:0; }
h2,strong { font-size:15px; font-weight:600; }
p,dt,label { font-size:13px; color:var(--muted); line-height:1.6; margin-top:5px; }
.review { border-radius:12px; border:1px solid var(--control-line); background:var(--soft); padding:18px; }
dl { display:grid; grid-template-columns:repeat(auto-fit,minmax(105px,1fr)); gap:14px; margin:16px 0; }
dd { font-size:20px; font-weight:550; }
.danger { color:var(--danger); }
input { display:block; margin-top:8px; padding:9px; background:rgb(var(--c-surface)); color:rgb(var(--c-txt)); border-radius:7px; border:1px solid var(--control-line); width:min(100%,420px); }
</style>
