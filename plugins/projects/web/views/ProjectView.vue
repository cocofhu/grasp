<script setup lang="ts">
import { nextTick, defineAsyncComponent, computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getFeatures } from '@/plugins/api/features'
import { selectedPlugins } from '@/plugins/api/product'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { defineProjectTab, projectTabs, projectTabsTarget } from '../contracts/projectTabs'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import SessionAvatarIcon from '@plugins/conversation/web/contracts/SessionAvatarIcon.vue'
import { useProjects, mainChatsBySpace } from '../contracts/useProjects'
import ProjectIcon, { projectColor } from '../contracts/ProjectIcon.vue'
import { api, type Project } from '../contracts/client'
import AddRepository from './AddRepository.vue'
import WorktreeSetup from '../components/projects/WorktreeSetup.vue'
import ProjectTabPanel from './ProjectTabPanel.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { projects, home, selection, manager, editingIcon, refresh, error, loading } = useProjects()
const initialized = ref(false)
const shared = ref<Project[]>([])
const sharedController = new AbortController()
let generation = 0
async function refreshShared() {
  const stamp = ++generation
  try {
    const rows = await api.sharedProjects(sharedController.signal)
    if (stamp !== generation || sharedController.signal.aborted) return
    shared.value = rows
    if (initialized.value) {
      const grants = new Set(rows.filter(p => p.execution).map(p => p.id))
      const current = projects.value.filter(p => p.shared)
      if (current.length !== grants.size || current.some(p => !grants.has(p.id))) void refresh()
    }
  } catch {
    if (stamp === generation) shared.value = []
  }
}
let interval: number | undefined
onBeforeUnmount(() => {
  sharedController.abort()
  window.clearInterval(interval)
})
const requested = computed(() => {
  const id = route.query.project
  return typeof id === 'string' && id.trim() ? id : null
})
// Metadata-only and executable projects share a single entry in the hub.
// A revoked grant must disappear even if the sidebar's list is still stale.
const available = computed(() => [...projects.value.filter(p => !p.shared), ...shared.value])
const project = computed(() => available.value.find(p => p.id === (requested.value ?? home.value?.id)))
const isOwner = computed(() => !!project.value && projects.value.some(p => !p.shared && p.id === project.value?.id))
const canExecute = computed(() => isOwner.value || (!!project.value?.execution &&
  projects.value.some(p => p.id === project.value?.id && p.execution)))
const choices = computed(() => available.value.map(p => ({
  value: p.id, label: p.shared ? p.name + ' · ' + t('projects.members.shared') : p.name,
})))
const repos = computed(() => project.value?.spaces.find(s => s.id === project.value?.defaultSpaceId)?.repos ?? [])
const { sessions } = useConversations()
const spaceRows = computed(() => {
  if (!project.value) return []
  const chats = mainChatsBySpace(project.value.id, sessions.value)
  return project.value.spaces.map(space => {
    const chat = canExecute.value && space.kind === 'isolated' ? chats.get(space.id) : undefined
    return { space, name: chat?.title || space.name, avatar: chat?.avatar }
  })
})
const setupId = ref('')
const setupRepo = computed(() => repos.value.find(repo => repo.repositoryId === setupId.value))
function openRepository(id: string) {
  if (!project.value) return
  if (isOwner.value) setupId.value = id
  else if (canExecute.value) manager.value = { kind: 'inspect', projectId: project.value.id, spaceId: project.value.defaultSpaceId }
}
const shell = getFeatures().widgets('projects.shell')[0]
const shellButton = ref<HTMLButtonElement>()
const shellOpen = ref(false)
const expanded = ref(false)
function closeShell() {
  expanded.value = false
  shellOpen.value = false
  void nextTick(() => shellButton.value?.focus())
}
watch([() => project.value?.id, canExecute], () => {
  shellOpen.value = false
  expanded.value = false
  setupId.value = ''
})
const ProjectArchives = defineAsyncComponent(() => import('./ProjectArchives.vue'))
const summaries = getFeatures().widgets('projects.summary')
const widgets = [
  defineProjectTab({
    id: 'projects.previews', titleKey: 'projects.shots.title', order: 20, icon: 'stage-browser',
    component: defineAsyncComponent(() => import('./ProjectPreviews.vue')),
    visible: context => !!context.canExecute && selectedPlugins.has('preview'),
  }),
  defineProjectTab({
    id: 'projects.members', titleKey: 'projects.members.title', order: 80, icon: 'users',
    component: defineAsyncComponent(() => import('./ProjectMembers.vue')),
  }),
  defineProjectTab({
    id: 'projects.settings', titleKey: 'projects.life.title', order: 100, icon: 'settings',
    component: defineAsyncComponent(() => import('./ProjectSettings.vue')), visible: () => isOwner.value,
  }),
  ...getFeatures().widgets(projectTabsTarget),
]
const extensions = computed(() => projectTabs(widgets, { owner: isOwner.value, canExecute: canExecute.value, projectId: project.value?.id ?? '' }))
const tabs = computed(() => [
  { key: 'overview', title: t('projects.hub.overview'), icon: 'dashboard', order: 10 },
  ...extensions.value.map(item => ({ key: item.id, title: t(item.titleKey), icon: item.icon, order: item.order })),
].sort((a, b) => a.order - b.order || a.key.localeCompare(b.key)))
const tab = computed(() => tabs.value.find(row => row.key === route.query.tab)?.key ?? 'overview')
const viewport = ref<HTMLElement>()
onMounted(async () => {
  await Promise.all([refresh(), refreshShared()])
  if (sharedController.signal.aborted) return
  interval = window.setInterval(refreshShared, 15000)
  initialized.value = true
})
watch([initialized, requested, project, canExecute], () => {
  if (!initialized.value || route.path !== '/project' || route.query.tab === 'archives' || !project.value) return
  if (canExecute.value) selection.value = project.value.id
  if (requested.value == null) {
    void router.replace({ path: '/project', query: { ...route.query, project: project.value.id } })
  }
}, { immediate: true })
watch([requested, tab], () => viewport.value?.scrollTo(0, 0), { flush: 'post' })

function navigate(key: string) {
  if (project.value) void router.push({ path: '/project', query: { project: project.value.id, tab: key } })
}

const tabList = ref<HTMLElement>()
const overflow = ref(false)
const tabOptions = computed(() => tabs.value.map(({ key, title }) => ({ value: key, label: title })))
const pluginTab = computed(() => extensions.value.find(item => item.id === tab.value))
function updateTabEdges() {
  const list = tabList.value
  if (!list) return
  const hidden = list.scrollWidth - list.clientWidth
  list.style.setProperty('--fade-left', list.scrollLeft > 1 ? '18px' : '0px')
  list.style.setProperty('--fade-right', hidden - list.scrollLeft > 1 ? '18px' : '0px')
}
function alignTabs() {
  const list = tabList.value
  if (!list?.parentElement) return
  // Compare with the full strip so the overflow picker never hides tabs by itself.
  overflow.value = list.scrollWidth > list.parentElement.clientWidth + 1
  const active = list.querySelector('[aria-pressed="true"]')?.getBoundingClientRect()
  if (!active) return
  const box = list.getBoundingClientRect()
  if (active.left < box.left + 18 || active.right > box.right - 18) {
    list.scrollLeft += (active.left + active.right - box.left - box.right) / 2
  }
  updateTabEdges()
}
watch(tabList, (list, _, cleanup) => {
  if (!list) return
  const resize = new ResizeObserver(alignTabs)
  resize.observe(list)
  cleanup(() => resize.disconnect())
})
watch([tab, tabs], alignTabs, { flush: 'post' })
</script>

<template>
  <div class="project-hub">
    <!-- The archive list owns its loading state. Refreshing the sidebar when
         the last active project is gone must not unmount an open dialog. -->
    <div v-if="!initialized || (loading && !project && route.query.tab !== 'archives')" class="sheet" role="status"><AppSkeleton /></div>
    <div v-else-if="route.query.tab === 'archives'" class="sheet scroll-area overflow-auto">
      <ProjectArchives />
    </div>
    <div v-else-if="!project" class="empty">
      <AppButton v-for="row in shared" :key="row.id" @click="router.push({ path: '/project', query: { project: row.id } })">{{ row.name }} · {{ t('projects.members.shared') }}</AppButton>
      <p role="status">{{ error || t(requested ? 'projects.hub.missing' : 'projects.firstProject') }}</p>
      <AppButton @click="router.push({ path: '/project', query: { tab: 'archives' } })">{{ t('projects.life.archives') }}</AppButton>
      <AppButton v-if="error" @click="refresh()">{{ t('projects.hub.retry') }}</AppButton>
      <AppButton v-else-if="home" @click="router.replace('/project')">{{ t('projects.inspectProject') }}</AppButton>
      <AppButton v-else icon="plus" @click="manager = { kind: 'project' }">{{ t('projects.newProject') }}</AppButton>
    </div>
    <div v-else :key="project.id" class="sheet" :style="{ '--project-color': projectColor(project.id, project.icon) }">
      <header class="identity">
        <button :disabled="!isOwner" class="mark" data-testid="edit-mark" :aria-label="t('projects.editIcon')" :title="t('projects.editIcon')" @click="editingIcon = project">
          <ProjectIcon :project-id="project.id" :draft="project.icon" :size="24" />
          <span v-if="isOwner"><Icon name="edit" :size="15" /></span>
        </button>
        <div class="title-block">
          <div class="project-name">
            <h1 class="truncate" :title="project.name">{{ project.name }}</h1>
            <span v-if="project.shared" class="shared-mark" :title="t('projects.members.shared')">
              <Icon name="users" :size="15" :interactive="false" />
              <span class="sr-only">{{ t('projects.members.shared') }}</span>
            </span>
            <AppSelect v-if="shared.length" class="project-picker" variant="ghost" :menu-min-width="240"
              :model-value="project.id" :options="choices" :aria-label="t('projects.pick')" :title="t('projects.pick')"
              @update:model-value="router.push({ path: '/project', query: { project: $event } })" />
          </div>
          <dl class="project-totals">
            <div><dt>{{ t('projects.hub.spaces') }}</dt><dd>{{ project.spaces.length }}</dd></div>
            <div><dt>{{ t('projects.hub.repositories') }}</dt><dd>{{ repos.length }}</dd></div>
          </dl>
        </div>
        <button v-if="canExecute && shell" ref="shellButton" class="shell-button" :aria-pressed="shellOpen"
          :aria-label="t('projects.shellLabel.title')" :title="t('projects.shellLabel.title')"
          @click="shellOpen ? closeShell() : shellOpen = true">
          <Icon name="terminal" :size="16" /><span>{{ t('projects.shellLabel.title') }}</span>
        </button>
      </header>
        <div class="toolbar">
          <div class="tab-strip">
            <nav ref="tabList" class="tabs" :class="{ scrollable: overflow }" :aria-label="t('projects.title')" @scroll.passive="updateTabEdges">
              <button v-for="item in tabs" :key="item.key" :aria-pressed="tab === item.key" @click="navigate(item.key)">
                <Icon :name="item.icon" :size="16" />{{ item.title }}
              </button>
            </nav>
            <AppSelect v-if="overflow" class="tab-picker" :aria-label="t('projects.hub.tabs')" :title="t('projects.hub.tabs')"
              variant="ghost" :model-value="tab" :options="tabOptions" @update:model-value="navigate" />
          </div>
        </div>
        <div class="columns" :class="{ single: !shellOpen, 'shell-open': shellOpen, expanded }">
          <div ref="viewport" class="viewport scroll-area">
            <div class="content" :class="{ overview: tab === 'overview' }">
              <!-- Keep a loaded project's editors mounted while a background refresh is unavailable. -->
              <div v-if="error" role="alert" class="col-span-full flex items-center gap-3 text-sm text-err">
                {{ t('projects.hub.failed') }}
                <AppButton size="sm" @click="refresh()">{{ t('projects.hub.retry') }}</AppButton>
              </div>
              <template v-if="tab === 'overview'">
                <p v-if="project.collaborative" class="col-span-full text-sm text-txt2" data-testid="shared-project-notice">
                  {{ t('projects.members.sharedNote') }}
                </p>
                <component v-for="widget in summaries" :key="widget.id" :is="widget.component" class="col-span-full"
                  compact :project-id="project.id" @navigate="navigate" />
                <section>
                  <WorktreeSetup v-if="isOwner && setupRepo" :key="setupRepo.repositoryId"
                    :project="project" :repo="setupRepo" @done="setupId = ''" />
                  <div class="section-heading">
                    <h2>{{ t('projects.repositories') }} <span class="total">{{ repos.length }}</span></h2>
                    <AddRepository v-if="isOwner" :project="project" />
                  </div>
                  <div class="panel">
                    <div v-if="!repos.length" class="empty-row">{{ t('projects.hub.empty') }}</div>
                    <button v-for="r in repos" :disabled="!canExecute" :key="r.repositoryId" class="repo list-row"
                      :data-testid="'project-repo-' + r.repositoryId"
                      :aria-label="(isOwner ? t('projects.repoSettings') : t('projects.inspect')) + ' · ' + r.name"
                      @click="openRepository(r.repositoryId)">
                      <span class="repo-icon"><Icon name="git" :size="18" /></span>
                      <strong class="truncate" :title="r.name">{{ r.name }}</strong>
                      <code :title="r.branch"><Icon name="branch" :size="14" /><span class="truncate">{{ r.branch || '—' }}</span></code>
                      <span v-if="!r.ready" class="pending">{{ t('projects.notReady') }}</span>
                      <span v-if="isOwner" class="repo-settings">
                        <Icon name="settings" :size="15" />{{ t('projects.configure') }}
                      </span>
                      <Icon v-else-if="canExecute" name="chevron-right" :size="15" class="ml-auto shrink-0 text-txt3" />
                    </button>
                  </div>
                </section>
                <section>
                  <div class="section-heading">
                    <h2>{{ t('projects.hub.spaces') }} <span class="total">{{ project.spaces.length }}</span></h2>
                    <AppButton v-if="canExecute" class="compact-button" icon="plus" @click="manager = { kind: 'workspace', projectId: project.id }">{{ t('projects.newWorkspace') }}</AppButton>
                  </div>
                  <div class="panel workspaces">
                    <div class="space-grid column-labels">
                      <span>{{ t('projects.spaceName') }}</span><span class="repo-count">{{ t('projects.repositories') }}</span>
                    </div>
                    <button v-for="{ space: s, name, avatar } in spaceRows" :disabled="!canExecute" :key="s.id" class="space-grid space-row"
                      @click="manager = { kind: 'inspect', projectId: s.projectId, spaceId: s.id }">
                      <span class="workspace-name">
                        <SessionAvatarIcon v-if="avatar" :avatar="avatar" :size="20" />
                        <Icon v-else name="folder" :size="17" />
                        <span class="truncate" :title="name">{{ name }}</span>
                        <span v-if="s.id === project.defaultSpaceId" class="default-label">{{ t('projects.hub.root') }}</span>
                      </span>
                      <span class="repo-count">{{ s.repos.length }}</span>
                      <Icon name="chevron-right" :size="15" />
                    </button>
                  </div>
                </section>

              </template>
              <ProjectTabPanel v-else-if="pluginTab" :key="pluginTab.id" :tab="pluginTab" :project-id="project.id" :owner="isOwner" :can-execute="canExecute" @home="navigate('overview')" />
            </div>
          </div>
          <component v-if="shellOpen && shell && canExecute" :is="shell.component" :owner="isOwner" :key="project.id" :project-id="project.id"
            :expanded="expanded" @expand="expanded = !expanded" @close="closeShell" />
        </div>
    </div>
  </div>
</template>
<style scoped src="./project.css"></style>
