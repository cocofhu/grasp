<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import Icon from '@/components/ui/Icon.vue'
import type { components } from '@/plugins/api/schemas'
import { req } from '@/plugins/api/transport/httpCore'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import { useProjects } from '../contracts/useProjects'
import ProjectLifecycleDialog from './ProjectLifecycleDialog.vue'

type Operation = components['schemas']['ProjectLifecycleView']
defineProps<{ projectId?: string }>()
const { t } = useI18n()
const router = useRouter()
const { refresh, selection } = useProjects()
const chats = useConversations()
const records = ref<Operation[]>([])
const loading = ref(true)
const busy = ref(false)
const error = ref(false)
const target = ref<{ id: string; action: Operation['action']; pending?: Operation }>()
const actions = ['archive', 'delete'] as const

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
async function finish(result: Operation) {
  target.value = undefined
  busy.value = true
  try {
    if (result.action === 'delete') void chats.refresh()
    await refresh()
    if (!result.complete) {
      await router.replace({ path: '/project', query: { tab: 'archives' } })
      await archives()
      return
    }
    if (result.action === 'restore') selection.value = result.id
    await router.replace({ path: '/project', query: result.action === 'restore' ? { project: result.id } : {} })
  } finally {
    busy.value = false
  }
}
onMounted(archives)
</script>

<template>
  <section class="lifecycle">
    <div v-if="!projectId" class="flex"><AppButton @click="router.replace('/project')">{{ t('projects.life.back') }}</AppButton></div>
    <div v-else class="divide-y divide-line overflow-hidden rounded-lg border border-line">
      <section v-for="action in actions" :key="action" class="flex items-center gap-3 px-4 py-4 sm:gap-4 sm:p-5">
        <span class="hidden size-10 shrink-0 place-items-center rounded-lg sm:grid"
          :class="action === 'delete' ? 'bg-err/10 text-err' : 'bg-accent/10 text-accent-2'">
          <Icon :name="action === 'delete' ? 'trash' : 'folder'" :size="20" :interactive="false" />
        </span>
        <div class="min-w-0 flex-1">
          <h2>{{ t('projects.life.' + action) }}</h2>
          <p>{{ t('projects.life.' + action + 'Note') }}</p>
        </div>
        <AppButton class="shrink-0" :variant="action === 'delete' ? 'danger' : 'outline'" :disabled="busy"
          @click="target = { id: projectId, action }">{{ t('projects.life.' + action) }}</AppButton>
      </section>
    </div>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2>{{ t('projects.life.archives') }}</h2>
      <AppButton :disabled="busy || loading" @click="archives">{{ t('projects.life.refresh') }}</AppButton>
    </div>
    <AppSkeleton v-if="loading" />
    <div v-else-if="error" role="alert" class="text-sm text-err">{{ t('projects.life.error') }}</div>
    <p v-else-if="!records.length">{{ t('projects.life.empty') }}</p>
    <section v-for="r in records" :key="r.id" class="row">
      <div>
        <strong>{{ r.name }}</strong>
        <p v-if="r.pending">{{ t('projects.life.' + r.action) }} · {{ t(r.failed ? 'projects.life.failed' : 'projects.life.pending') }}</p>
        <p>{{ t('projects.life.operation') }} · {{ r.operation }}</p>
      </div>
      <AppButton :disabled="busy || loading || error"
        @click="target = r.pending ? { id: r.id, action: r.action, pending: r } : { id: r.id, action: 'restore' }">
        {{ t(r.pending ? 'projects.life.resume' : 'projects.life.restore') }}
      </AppButton>
    </section>
    <ProjectLifecycleDialog v-if="target" v-bind="target" @close="target = undefined" @submitted="finish" @refresh="archives" />
  </section>
</template>

<style scoped>
.lifecycle { display:flex; flex-direction:column; gap:20px; padding-bottom:30px; overflow-wrap:anywhere; }
.row { display:flex; gap:16px; align-items:center; justify-content:space-between; flex-wrap:wrap; padding-bottom:20px; border-bottom:1px solid var(--line); }
.row > div { flex:1 1 270px; min-width:0; }
h2,strong { font-size:15px; font-weight:600; }
p { font-size:13px; color:var(--muted); line-height:1.6; margin-top:5px; }
</style>
