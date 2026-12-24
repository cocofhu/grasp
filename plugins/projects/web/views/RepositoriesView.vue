<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import ProjectIcon from '../contracts/ProjectIcon.vue'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import SettingsPageHeader from '@/components/ui/settings/SettingsPageHeader.vue'
import SettingsStatStrip from '@/components/ui/settings/SettingsStatStrip.vue'
import type { SettingsStatItem } from '@/components/ui/settings/settingsStats'
import RepositoryDrawer from '../components/projects/RepositoryDrawer.vue'
import { api } from '@plugins/projects/web/contracts/client'
import type { Repository } from '@/plugins/api/transport/apiTypes'
import { relTime } from '@/plugins/api/shared/format'
import { repoShort } from '@plugins/conversation/web/contracts/conversationPrefs'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'

import { useProjects } from '../contracts/useProjects'

const { manager } = useProjects()
const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()

const repositories = ref<Repository[]>([])
const loading = ref(true)
const error = ref('')
const query = ref('')
const drawerOpen = ref(false)
const editing = ref<Repository | null>(null)
const deleting = ref<Repository | null>(null)
const deleteActive = ref(0)
const deleteBusy = ref(false)
const deleteError = ref('')

const overviewStats = computed<SettingsStatItem[]>(() => {
  const hosts = new Set(repositories.value.map((repo) => repoHost(repo.repoUrl)).filter(Boolean))
  return [
    { key: 'total', icon: 'git', label: t('pages.settingsOverview.stats.repositoriesTotal'), value: repositories.value.length, tone: 'accent' },
    { key: 'used', icon: 'clock', label: t('pages.settingsOverview.stats.repositoriesUsed'), value: repositories.value.filter((repo) => !!repo.lastUsedAt).length, total: repositories.value.length },
    { key: 'hosts', icon: 'globe', label: t('pages.settingsOverview.stats.repositoriesHosts'), value: hosts.size },
  ]
})

function repoHost(url: string): string {
  const raw = (url || '').trim()
  const scp = /^[^@/\s]+@([^:/\s]+):/.exec(raw)
  if (scp) return scp[1]!.toLowerCase()
  try { return new URL(raw).hostname.toLowerCase() } catch { return '' }
}

const shown = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return repositories.value
  return repositories.value.filter((repo) => repo.name.toLowerCase().includes(q) || repo.repoUrl.toLowerCase().includes(q))
})

async function load() {
  loading.value = true
  try {
    repositories.value = await api.listRepositories()
    error.value = ''
  } catch (e) {
    error.value = conversationErrorText(e, t, te)
  } finally {
    loading.value = false
  }
}

function openNew() {
  editing.value = null
  drawerOpen.value = true
}

function openEdit(repo: Repository) {
  editing.value = repo
  drawerOpen.value = true
}

function onSaved(repo: Repository) {
  drawerOpen.value = false
  const i = repositories.value.findIndex((x) => x.id === repo.id)
  if (i >= 0) repositories.value.splice(i, 1, repo)
  else repositories.value.unshift(repo)
}

async function askDelete(repo: Repository) {
  deleting.value = repo
  deleteActive.value = 0
  deleteError.value = ''
  try {
    deleteActive.value = (await api.getRepository(repo.id)).activeSessions
  } catch {
    /* count is advisory */
  }
}

async function confirmDelete() {
  const repo = deleting.value
  if (!repo) return
  deleteBusy.value = true
  try {
    await api.deleteRepository(repo.id)
    repositories.value = repositories.value.filter((x) => x.id !== repo.id)
    deleting.value = null
  } catch (e) {
    deleteError.value = conversationErrorText(e, t, te)
  } finally {
    deleteBusy.value = false
  }
}

// ?edit=<id> deep link (from a Conversation's "edit repository").
watch(
  () => [route.query.edit, loading.value] as const,
  ([id, busy]) => {
    if (busy || typeof id !== 'string') return
    const hit = repositories.value.find((repo) => repo.id === id)
    if (hit) openEdit(hit)
    void router.replace({ path: route.path })
  },
)

// ?new=1 deep link (from the Agent repository access picker).
watch(
  () => route.query.new,
  (flag) => {
    if (flag !== '1') return
    openNew()
    void router.replace({ path: route.path })
  },
  { immediate: true },
)

onMounted(load)
</script>

<template>
  <div class="repositories-page flex h-full min-h-0 flex-col" data-testid="repositories-view">
    <SettingsPageHeader class="repositories-page__header mb-5 shrink-0" icon="git" :title="t('pages.repositories.title')" :description="t('pages.repositories.subtitle')">
      <template #actions>
        <label v-if="repositories.length" class="repositories-search">
          <Icon name="search" :size="14" class="pointer-events-none absolute left-2.5 top-2.5 text-txt3" />
          <input v-model="query" class="input w-64 !pl-8 text-[13px]" :placeholder="t('pages.repositories.search')" />
        </label>
        <AppButton variant="primary" icon="plus" data-testid="repositories-new" @click="openNew">{{ t('pages.repositories.new') }}</AppButton>
      </template>
    </SettingsPageHeader>
    <SettingsStatStrip v-if="!error" class="mb-5 shrink-0" :items="overviewStats" :loading="loading" data-testid="repositories-stats" />

    <p v-if="error" class="mb-3 border-l-2 border-err/40 py-2 pl-3 text-[13px] text-err">{{ error }}</p>

    <div class="repositories-content scroll-area min-h-0 flex-1 overflow-y-auto">
      <div v-if="loading" class="py-10 text-center text-txt3"><Icon name="spinner" :size="16" class="inline" /></div>
      <EmptyState v-else-if="!repositories.length" icon="git" :title="t('pages.repositories.empty')" :desc="t('pages.repositories.emptyHint')">
        <AppButton variant="primary" icon="plus" @click="openNew">{{ t('pages.repositories.new') }}</AppButton>
      </EmptyState>
      <div v-else-if="!shown.length" class="repositories-no-results">
        <span class="repositories-no-results__icon" aria-hidden="true"><Icon name="search" :size="18" :interactive="false" /></span>
        <p class="repositories-no-results__title">{{ t('pages.repositories.noMatch') }}</p>
        <p class="repositories-no-results__hint">{{ t('pages.repositories.noMatchHint') }}</p>
      </div>
      <div v-else class="repositories-grid">
        <article v-for="repo in shown" :key="repo.id" class="repository-card" :data-testid="`repository-card-${repo.id}`">
          <div class="repository-card__header">
            <div class="repository-card__identity">
              <span class="repository-card__mark" aria-hidden="true"><Icon name="git" :size="17" :interactive="false" /></span>
              <div class="min-w-0">
                <h3 class="truncate text-[15px] font-semibold text-txt">{{ repo.name }}</h3>
                <p class="repository-card__repo truncate font-mono" :title="repo.repoUrl">{{ repoShort(repo.repoUrl) }}</p>
              </div>
            </div>
            <div class="repository-card__actions">
              <button type="button" class="repository-card__icon" :aria-label="t('common.buttons.edit')" :title="t('common.buttons.edit')" @click="openEdit(repo)">
                <Icon name="edit" :size="14" />
              </button>
              <button type="button" class="repository-card__icon repository-card__icon--danger" :aria-label="t('common.buttons.delete')" :title="t('common.buttons.delete')" @click="askDelete(repo)">
                <Icon name="trash" :size="14" />
              </button>
            </div>
          </div>
          <div class="repository-card__body">
            <p v-if="repo.description" class="repository-card__description line-clamp-2 text-[12px] text-txt2">{{ repo.description }}</p>
            <div class="repository-card__meta">
              <span class="repository-card__tag"><Icon name="branch" :size="11" :interactive="false" />{{ repo.defaultBranch || t('pages.conversation.env.remoteDefault') }}</span>
              <span v-if="repoHost(repo.repoUrl)" class="repository-card__host"><span class="repository-card__host-dot" aria-hidden="true" />{{ repoHost(repo.repoUrl) }}</span>
            </div>
          </div>
          <div class="repository-card__footer">
            <span class="repository-card__activity" :class="{ 'repository-card__activity--used': repo.lastUsedAt }">
              <Icon name="clock" :size="12" :interactive="false" />
              {{ repo.lastUsedAt ? t('pages.repositories.lastUsed', { time: relTime(repo.lastUsedAt) }) : t('pages.repositories.neverUsed') }}
            </span>
            <button type="button" @click="manager = { kind: 'project', repositoryId: repo.id }" class="repository-card__start" :data-testid="`repository-start-${repo.id}`">
              <ProjectIcon :size="13" />{{ t('projects.newProject') }}
            </button>
          </div>
        </article>
      </div>
    </div>

    <RepositoryDrawer :open="drawerOpen" :repository="editing" @close="drawerOpen = false" @saved="onSaved" />

    <AppModal :open="!!deleting" :title="t('pages.repositories.delete.title')" :width="420" close-on-esc @close="deleting = null">
      <div class="space-y-2 text-[13px] text-txt2">
        <p>{{ t('pages.repositories.delete.body', { name: deleting?.name || '' }) }}</p>
        <p v-if="deleteActive" class="text-warn">{{ t('pages.repositories.delete.active', { n: deleteActive }) }}</p>
        <p v-if="deleteError" class="text-err">{{ deleteError }}</p>
      </div>
      <template #footer>
        <AppButton variant="ghost" @click="deleting = null">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton variant="danger" icon="trash" :loading="deleteBusy" @click="confirmDelete">{{ t('common.buttons.delete') }}</AppButton>
      </template>
    </AppModal>
  </div>
</template>

<style scoped>
.repositories-page {
  width: 100%;
  max-width: 1680px;
  margin-inline: auto;
}
.repositories-page__header {
  padding-bottom: 18px;
  border-bottom: 1px solid rgb(var(--c-line) / .6);
}
.repositories-search {
  position: relative;
  display: block;
}
.repositories-content {
  padding-top: 20px;
}
.repositories-no-results {
  display: flex;
  min-height: 220px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  border: 1px dashed rgb(var(--c-line-strong) / .7);
  border-radius: 16px;
  background: rgb(var(--c-surface) / .55);
  text-align: center;
}
.repositories-no-results__icon {
  display: flex;
  width: 42px;
  height: 42px;
  align-items: center;
  justify-content: center;
  border-radius: 12px;
  background: rgb(var(--c-elevated));
  color: rgb(var(--c-txt2));
}
.repositories-no-results__title {
  margin: 14px 0 0;
  color: rgb(var(--c-txt));
  font-size: 14px;
  font-weight: 600;
}
.repositories-no-results__hint {
  margin: 4px 0 0;
  color: rgb(var(--c-txt3));
  font-size: 12px;
}
.repositories-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 270px), 1fr));
  gap: 14px;
  padding-bottom: 24px;
}
.repository-card {
  position: relative;
  overflow: hidden;
  display: flex;
  min-height: 224px;
  flex-direction: column;
  border: 1px solid rgb(var(--c-line));
  border-radius: 13px;
  background: rgb(var(--c-surface) / .78);
  transition: border-color var(--dur-ui), box-shadow var(--dur-ui), transform var(--dur-ui);
}
.repository-card:hover {
  border-color: rgb(var(--c-accent) / .38);
  background: rgb(var(--c-surface));
  box-shadow: 0 8px 18px rgb(var(--c-txt) / .06);
  transform: translateY(-1px);
}
.repository-card__header,
.repository-card__identity,
.repository-card__actions,
.repository-card__meta,
.repository-card__footer {
  display: flex;
  align-items: center;
}
.repository-card__header {
  justify-content: space-between;
  gap: 12px;
  padding: 16px 16px 13px;
}
.repository-card__identity {
  min-width: 0;
  gap: 10px;
}
.repository-card__mark {
  display: flex;
  width: 34px;
  height: 34px;
  flex: none;
  align-items: center;
  justify-content: center;
  border: 1px solid rgb(var(--c-accent) / .22);
  border-radius: 9px;
  background: rgb(var(--c-accent) / .08);
  color: rgb(var(--c-accent-2));
}
.repository-card__repo {
  margin-top: 2px;
  color: rgb(var(--c-txt3));
  font-size: 10.5px;
  line-height: 16px;
}
.repository-card__actions {
  flex: none;
  gap: 1px;
}
.repository-card__body {
  display: flex;
  min-height: 84px;
  flex: 1;
  flex-direction: column;
  justify-content: space-between;
  gap: 14px;
  padding: 14px 16px 12px;
}
.repository-card__description {
  min-height: 36px;
  line-height: 18px;
}
.repository-card__meta {
  flex-wrap: wrap;
  gap: 8px;
}
.repository-card__host {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: rgb(var(--c-txt3));
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 11px;
}
.repository-card__host-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: rgb(var(--c-ok));
  box-shadow: 0 0 0 3px rgb(var(--c-ok) / .12);
}
.repository-card__footer {
  justify-content: space-between;
  gap: 12px;
  border-top: 1px solid rgb(var(--c-line) / .72);
  padding: 12px 16px 14px;
  background: rgb(var(--c-base) / .12);
}
.repository-card__activity {
  display: inline-flex;
  min-width: 0;
  align-items: center;
  gap: 6px;
  overflow: hidden;
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.repository-card__activity--used { color: rgb(var(--c-txt2)); }
.repository-card__activity--used .app-icon { color: rgb(var(--c-accent-2)); }
.repository-card__icon {
  display: flex;
  width: 26px;
  height: 26px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  color: rgb(var(--c-txt3));
  transition: background var(--dur-ui), color var(--dur-ui);
}
.repository-card__icon:hover {
  background: rgb(var(--c-elevated));
  color: rgb(var(--c-txt));
}
.repository-card__icon--danger:hover {
  color: rgb(var(--c-err));
}
.repository-card__tag {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 999px;
  background: rgb(var(--c-elevated) / .58);
  padding: 3px 9px;
  color: rgb(var(--c-txt2));
  font-size: 11px;
}
.repository-card__start {
  display: inline-flex;
  min-height: 32px;
  align-items: center;
  gap: 5px;
  border: 1px solid rgb(var(--c-accent) / .38);
  border-radius: 8px;
  background: transparent;
  padding: 0 11px;
  color: rgb(var(--c-accent-2));
  font-size: 11.5px;
  font-weight: 500;
  box-shadow: none;
  transition: background var(--dur-ui), border-color var(--dur-ui), box-shadow var(--dur-ui), transform var(--dur-ui);
}
.repository-card__start:hover {
  border-color: rgb(var(--c-accent-hover));
  background: rgb(var(--c-accent-dim));
  box-shadow: none;
  transform: none;
}
@media (max-width: 767px) {
  .repositories-page__header { padding-bottom: 16px; }
  .repositories-search { flex: 1 1 180px; }
  .repositories-search input { width: 100%; }
  .repositories-content { padding-top: 16px; }
  .repository-card { min-height: 208px; }
}
</style>
