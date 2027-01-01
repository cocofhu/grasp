<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import Icon from '@/components/ui/Icon.vue'
import { req } from '@/plugins/api/transport/httpCore'
import ProjectIcon, { projectColor } from '../contracts/ProjectIcon.vue'
import ProjectLifecycleDialog from './ProjectLifecycleDialog.vue'
import { useProjectLifecycle, type Operation } from './useProjectLifecycle'

const { t } = useI18n()
const records = ref<Operation[]>()
const loading = ref(false)
const failed = ref(false)
const controller = new AbortController()
const { target, busy, finish } = useProjectLifecycle(load)

async function load() {
  if (controller.signal.aborted || loading.value) return
  loading.value = true
  failed.value = false
  try {
    records.value = await req<Operation[]>('/projects/archives', { signal: controller.signal })
  } catch {
    records.value = undefined
    failed.value = true
  } finally {
    loading.value = false
  }
}

function open(record: Operation) {
  target.value = record.pending
    ? { id: record.id, action: record.action, pending: record }
    : { id: record.id, action: 'restore' }
}

onMounted(load)
onBeforeUnmount(() => controller.abort())
</script>

<template>
  <section class="archive-page">
    <header class="flex items-center gap-3 border-b border-line pb-4">
      <h1>{{ t('projects.life.archives') }}</h1>
      <span v-if="records?.length" class="rounded-md bg-elevated px-2 py-0.5 text-xs font-medium tabular-nums text-txt2">
        {{ records.length }}
      </span>
      <button type="button" class="refresh" :aria-label="t('projects.life.refresh')" :title="t('projects.life.refresh')"
        :aria-busy="loading" :disabled="busy || loading" @click="load">
        <Icon name="refresh" :size="18" :busy="loading" :class="{ 'motion-safe:animate-spin': loading }" />
      </button>
    </header>
    <div v-if="failed" class="archive-state" role="alert">
      <Icon name="warning" class="text-err" :size="26" :interactive="false" />
      <p class="mt-3 text-sm">{{ t('projects.life.error') }}</p>
    </div>
    <AppSkeleton v-else-if="!records" class="mt-5" list :rows="3" />
    <div v-else-if="!records.length" class="archive-state" role="status">
      <svg class="archive-art" viewBox="0 0 148 108" fill="none" aria-hidden="true">
        <ellipse cx="74" cy="97" rx="54" ry="4" fill="currentColor" opacity=".09" />
        <g stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.5">
          <path d="M26 54l11-18h74l11 18v13H26z" fill="var(--deep)" />
          <g transform="rotate(-10 69 50)">
            <rect x="40" y="20" width="57" height="51" rx="5" fill="var(--mid)" />
            <path d="M49 29h13" />
          </g>
          <g transform="rotate(7 78 55)">
            <rect x="57" y="13" width="47" height="59" rx="5" fill="var(--paper)" />
            <path d="M67 25h14m-14 7h26m-26 7h20" opacity=".57" />
          </g>
          <path d="M39 65V41a4 4 0 0 1 4-4h17l6 6h39a4 4 0 0 1 4 4v18" fill="var(--mid)" />
          <path d="M29 56h90l-4 34a5 5 0 0 1-5 5H38a5 5 0 0 1-5-5z" fill="var(--light)" />
          <rect x="25" y="53" width="98" height="11" rx="3" fill="var(--mid)" />
          <rect x="60" y="72" width="28" height="11" rx="3" fill="var(--paper)" />
          <path d="M68 77.5h12" />
          <path d="M21 20v10m-5-5h10m103 13v6m-3-3h6" opacity=".55" />
        </g>
        <circle cx="118" cy="19" r="2.5" fill="currentColor" opacity=".5" />
        <circle cx="15" cy="68" r="2" fill="currentColor" opacity=".35" />
      </svg>
      <h2 class="mt-4 text-[16px] font-semibold text-txt">{{ t('projects.life.empty') }}</h2>
      <p class="mt-1.5 text-[13px] text-[var(--muted)]">{{ t('projects.life.emptyHint') }}</p>
    </div>
    <ul v-else class="divide-y divide-line">
      <li v-for="record in records" :key="record.id" class="flex items-center gap-3 py-5 sm:gap-4">
        <span class="project-mark" :style="{ '--mark': projectColor(record.id) }">
          <ProjectIcon :project-id="record.id" :size="23" />
        </span>
        <div class="min-w-0 flex-1 [overflow-wrap:anywhere]">
          <h2 class="text-[15px] font-semibold">{{ record.name }}</h2>
          <p v-if="record.pending" class="mt-1 text-balance text-[13px]" :class="record.failed ? 'text-[var(--danger)]' : 'text-txt2'">
            {{ t('projects.life.' + record.action) }} · {{ t(record.failed ? 'projects.life.failed' : 'projects.life.pending') }}
          </p>
          <p v-if="record.operation" class="mt-1 text-xs text-[var(--muted)]">
            {{ t('projects.life.operation') }} <code class="select-all">{{ record.operation }}</code>
          </p>
        </div>
        <AppButton class="shrink-0" :icon="record.pending ? undefined : 'history'" :disabled="busy || loading" @click="open(record)">
          {{ t(record.pending ? 'projects.life.resume' : 'projects.life.restore') }}
        </AppButton>
      </li>
    </ul>
    <ProjectLifecycleDialog v-if="target" v-bind="target" @close="target = undefined" @submitted="finish" @refresh="load" />
  </section>
</template>

<style scoped>
.archive-page { display: flex; flex-direction: column; margin-inline: auto; width: min(100%, 1000px); min-height: 100%; }
h1 { font-size: clamp(20px, 2.5cqi, 24px); font-weight: 650; letter-spacing: -.025em; }
.refresh {
  margin-left: auto; display: grid; place-items: center; width: 36px; height: 36px; border-radius: 9px;
  border: 1px solid var(--control-line); color: var(--muted); transition: background-color .15s, color .15s;
}
.refresh:enabled:hover { background: var(--soft); color: rgb(var(--c-txt)); }
.refresh:focus-visible { outline: 2px solid rgb(var(--c-accent)); outline-offset: 2px; }
.refresh:disabled { cursor: wait; }
.archive-state { display: flex; flex: 1; align-items: center; justify-content: center; flex-direction: column;
  text-align: center; padding: 42px 16px clamp(60px, 17vh, 200px); }
.archive-art {
  width: 132px; color: color-mix(in srgb, rgb(var(--c-accent)) 78%, var(--muted));
  --paper: rgb(var(--c-surface));
  --light: color-mix(in srgb, currentColor 9%, var(--paper));
  --mid: color-mix(in srgb, currentColor 22%, var(--paper));
  --deep: color-mix(in srgb, currentColor 48%, var(--paper));
}
.project-mark { display: grid; place-items: center; width: 40px; height: 40px; flex: none; border-radius: 11px;
  background: color-mix(in srgb, var(--mark) 9%, transparent); }
@container project (max-width: 540px) {
  .project-mark { display: none; }
  .refresh { width: 40px; height: 40px; }
  .archive-art { width: 116px; }
}
</style>
