<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { api } from '../../contracts/client'
import ProjectIcon from '../../contracts/ProjectIcon.vue'
import type { ProjectCreation } from '../../contracts/useProjects'
import ProjectCreationScene from './ProjectCreationScene.vue'

const { task, complete } = defineProps<{ task: ProjectCreation; complete: boolean }>()
const { t } = useI18n()
const elapsed = shallowRef(0)
function tick() {
  elapsed.value = Math.floor((Date.now() - task.startedAt) / 1000)
}
const duration = computed(() => [Math.floor(elapsed.value / 60), elapsed.value % 60].map(n => String(n).padStart(2, '0')).join(':'))
const progress = task.progress
const repos = computed(() => (task.request.repos ?? []).map(({ repositoryId: id, branch }) => ({
  id, name: task.names.get(id) ?? id, branch,
  state: complete || progress.value?.ready?.includes(id) ? 'ready'
    : progress.value?.failed?.includes(id) ? 'failed'
    : progress.value?.activeRepositoryId === id ? 'active' : 'pending',
})))
const ready = computed(() => repos.value.filter(repo => repo.state === 'ready').length)
const list = shallowRef<HTMLElement>()
function revealActive() {
  const container = list.value
  const active = container?.querySelector('.active')
  if (container && active && container.scrollHeight > container.clientHeight) {
    active.scrollIntoView({ block: 'nearest' })
  }
}
watch(() => progress.value?.activeRepositoryId, revealActive, { flush: 'post' })

const controller = new AbortController()
let timer: number
let clock: number
async function update() {
  if (!document.hidden) {
    try {
      const result = await api.projectCreationProgress(task.request.requestId, controller.signal)
      if (!result.creation || controller.signal.aborted) return
      progress.value = result.creation
    } catch {
      // Progress is advisory. Only the original POST can finish the operation.
    }
  }
  if (!controller.signal.aborted) timer = window.setTimeout(update, 2000)
}
onMounted(() => {
  tick()
  revealActive()
  clock = window.setInterval(tick, 1000)
  if (repos.value.length) timer = window.setTimeout(update, Math.max(0, task.startedAt + 600 - Date.now()))
})
function stop() {
  controller.abort()
  window.clearInterval(clock)
  window.clearTimeout(timer)
}
watch(() => complete, stop)
onBeforeUnmount(stop)
</script>

<template>
  <section data-testid="project-creation-progress" class="progress">
    <ProjectCreationScene :ready="ready" :complete="complete" />
    <h2 class="project">
      <ProjectIcon :draft="task.request.icon" :size="22" class="shrink-0" />
      <span class="truncate" :title="task.request.name">{{ task.request.name }}</span>
    </h2>
    <div class="summary">
      <div role="status" class="flex flex-wrap items-center gap-x-2">
        <strong class="font-medium text-txt">{{ t(complete ? 'projects.creation.created' : 'projects.creation.creating') }}</strong>
        <span v-if="repos.length || !complete" class="count">{{ repos.length ? t('projects.creation.ready', { ready, total: repos.length }) : t('projects.creation.preparing') }}</span>
      </div>
      <span class="flex items-center gap-1.5 text-xs"><Icon name="clock" :size="14" />{{ duration }}</span>
    </div>
    <div class="track" :class="{ continuous: repos.length > 40 }" aria-hidden="true">
      <span v-for="repo in repos" :key="repo.id" :class="repo.state" />
      <span v-if="!repos.length" :class="complete ? 'ready' : 'active'" />
    </div>
    <ul v-if="repos.length" ref="list" class="scroll-area">
      <li v-for="(repo, index) in repos" :key="repo.id" :class="repo.state" :style="{ '--order': Math.min(index, 5) }">
        <span :key="repo.state" class="indicator" aria-hidden="true">
          <Icon v-if="repo.state === 'ready'" name="check" :size="13" />
          <Icon v-else-if="repo.state === 'failed'" name="alert" :size="18" />
          <template v-else-if="repo.state === 'active'"><i /><i /><i /></template>
        </span>
        <div class="repo">
          <span class="truncate font-medium text-txt" :title="repo.name">{{ repo.name }}</span>
          <span class="branch inline-flex min-w-0 items-center gap-1 text-xs">
            <Icon name="branch" :size="13" class="shrink-0" />
            <span class="truncate" :title="repo.branch">{{ repo.branch || t('projects.baseDefault') }}</span>
          </span>
        </div>
        <span class="shrink-0 text-xs">{{ t(repo.state === 'ready' ? 'projects.repoReady' : 'projects.creation.' + repo.state) }}</span>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.progress {
  --accent: light-dark(#7454e5, #b6a3ff);
  --green: light-dark(#078761, #61daa5);
  --track: light-dark(#ecebf4, #39384a);
  --secondary: light-dark(rgb(var(--c-txt3)), rgb(var(--c-txt2)));
  font-size: 13px;
}
.project {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  color: rgb(var(--c-txt));
  font-size: 21px;
  line-height: 1.4;
  letter-spacing: -.025em;
  font-weight: 650;
}
.summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin: 23px 0 10px;
  font-variant-numeric: tabular-nums;
  line-height: 20px;
  color: var(--secondary);
}
.count { font-size: 12px; }
.track {
  display: flex;
  gap: min(4px, .9%);
  height: 6px;
  margin-bottom: 12px;
  overflow: hidden;
  border-radius: 6px;
}
.track span {
  flex: 1;
  overflow: hidden;
  border-radius: 3px;
  background: var(--track);
}
.track.continuous { gap: 0; }
.track.continuous span { border-radius: 0; }
.track .failed { background: rgb(var(--c-err)); }
.track .active { background: light-dark(#e0d9ff, #554787); }
.track :is(.ready, .active)::after {
  display: block;
  content: '';
  height: 100%;
  background: linear-gradient(100deg, #9b84ff, #7658ec);
  transform-origin: left;
}
.track .active::after { background: linear-gradient(90deg, transparent 5%, var(--accent), transparent 95%); }
ul { max-height: max(128px, min(27vh, 240px)); overflow-y: auto; }
li, .repo {
  display: flex;
  align-items: center;
  gap: 11px;
}
li { min-height: 42px; padding: 6px 0; }
.repo { flex: 1; min-width: 0; flex-wrap: wrap; row-gap: 2px; }
.indicator {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  width: 18px;
  height: 18px;
  border-radius: 50%;
}
.ready { color: var(--green); }
.ready .indicator { color: white; background: #19af83; }
.branch, .pending { color: var(--secondary); }
.pending .indicator { border: 1.5px solid rgb(var(--c-txt3) / .48); }
.failed { color: rgb(var(--c-err)); }
.active { color: var(--accent); }
.active .indicator { gap: 2px; }
i { width: 3px; height: 7px; border-radius: 4px; background: currentColor; }
i:nth-child(2) { height: 14px; }
i:nth-child(3) { height: 10px; }
@media (prefers-reduced-motion: no-preference) {
  .project, .summary, .track, li { animation: rise .4s var(--ease-out-expo) both; }
  .summary, .track { animation-delay: .05s; }
  li { animation-delay: calc(.08s + var(--order) * .04s); }
  .ready .indicator { animation: stamp .4s ease-out both; }
  .track .ready::after { animation: fill .35s ease-out; }
  .track .active::after { animation: sweep 1.6s ease-in-out infinite; }
  i { animation: level .85s ease-in-out infinite alternate; }
  i:nth-child(2) { animation-delay: -.55s; }
  i:nth-child(3) { animation-delay: -.95s; }
}
@keyframes rise { from { opacity: 0; transform: translateY(6px); } }
@keyframes stamp {
  0% { opacity: 0; transform: scale(.5); }
  55% { transform: scale(1.15); }
}
@keyframes fill { from { transform: scaleX(0); } }
@keyframes sweep {
  from { transform: translateX(-95%); }
  to { transform: translateX(95%); }
}
@keyframes level {
  from { transform: scaleY(.4); }
  to { transform: scaleY(1.25); }
}
</style>
