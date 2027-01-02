import { computed, ref, shallowReactive, shallowRef, watch, type ShallowRef } from 'vue'
import { api } from '@plugins/projects/web/contracts/client'
import { workspaceChats } from '@plugins/conversation/web/contracts/sideChatTree'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { useAuth } from '@/plugins/api/composables/useAuth'
import type { Project, Space, SpaceRepo } from '../api/projectsClient'

// Closed main chats still identify their retained workspace.
export function mainChatsBySpace(projectId: string, sessions: readonly Conversation[]) {
  const visible = sessions.filter(row => row.projectId === projectId && row.spaceId && !row.workspaceDeleted)
  return new Map(workspaceChats(visible).map(({ main }) => [main.spaceId, main]))
}

export function spacePath(project: Project, space: Space) {
  return space.id === project.defaultSpaceId && space.name === project.name ? project.name : [project.name, space.name].join(' / ')
}

type Manager =
  | { kind: 'project'; repositoryId?: string; requestId?: string }
  | { kind: 'workspace'; projectId: string }
  | { kind: 'inspect'; projectId: string; spaceId: string; chatId?: string }
  | { kind: 'delete'; projectId: string; spaceId: string }

const projects = ref<Project[]>([])
const editingIcon = shallowRef<Project>()
const selection = ref('')
const loading = ref(false)
const error = ref('')
const manager = shallowRef<Manager>()
// The POST can outlive the dialog. Keep its immutable request for a retry
// after a disconnect and discard it with the rest of the account state.
export type ProjectCreation = {
  request: Parameters<typeof api.createProject>[0]
  names: Map<string, string>
  startedAt: number
  progress: ShallowRef<Awaited<ReturnType<typeof api.projectCreationProgress>>['creation']>
  error?: string
  resultId?: string
}
// Only a submission or its own notice binds the dialog to an existing request.
const creations = shallowReactive(new Map<string, ProjectCreation>())
const creation = computed(() => {
  const target = manager.value
  return target?.kind === 'project' && target.requestId ? creations.get(target.requestId) : undefined
})
const collapsed = ref(new Set<string>())
const home = computed(() => projects.value.find((row) => row.id === selection.value))
const loaded = ref(false)
const empty = computed(() => loaded.value && !projects.value.length && !error.value)
const spaces = computed(() => projects.value.flatMap((project) => project.spaces.map((space) => ({ project, space }))))
let version = 0
let accountGeneration = 0
let request: Promise<void> | undefined
const lastProjectRoute = new Map<string, string>()
const mutations = new Map<string, Promise<unknown>>()

export function resetProjects() {
  accountGeneration++
  version++
  request = undefined
  mutations.clear()
  lastProjectRoute.clear()
  projects.value = []
  loaded.value = false
  loading.value = false
  error.value = ''
  editingIcon.value = undefined
  selection.value = ''
  manager.value = undefined
  creations.clear()
  collapsed.value = new Set()
}

const { user } = useAuth()
watch(() => user.value?.username, resetProjects, { flush: 'sync' })

function refresh() {
  if (request) return request
  const generation = ++version
  loading.value = true
  request = api
    .listProjects()
    .then((result) => {
      if (generation !== version) return
      projects.value = result.projects || []
      // A background refresh must not switch the destination of a draft.
      if (!home.value) selection.value = projects.value[0]?.id || ''
      loaded.value = true
      error.value = ''
    })
    .catch((cause) => {
      if (generation === version) error.value = String(cause.message || cause)
    })
    .finally(() => {
      if (generation === version) {
        loading.value = false
        request = undefined
      }
    })
  return request
}

function invalidateRefresh() {
  version++
  request = undefined
  loading.value = false
  error.value = ''
}

function save(row: Project | Space) {
  invalidateRefresh()
  if ('spaces' in row) {
    const index = projects.value.findIndex((project) => project.id === row.id)
    if (index >= 0) projects.value.splice(index, 1, row)
    else projects.value.unshift(row)
    return
  }
  const target = projects.value.find((project) => project.id === row.projectId)
  if (!target) return
  const index = target.spaces.findIndex((s) => s.id === row.id)
  if (index >= 0) {
    const current = target.spaces[index]
    if (current.revision > row.revision || current.removalPending) return
    target.spaces.splice(index, 1, row)
  } else target.spaces.push(row)
  reveal(row.id)
}

// A reopened editor may issue another write before the previous response arrives.
async function latestMutation<T>(path: string[], pending: Promise<T>) {
  const key = JSON.stringify(path)
  mutations.set(key, pending)
  try {
    const result = await pending
    if (mutations.get(key) === pending) return result
  } finally {
    if (mutations.get(key) === pending) mutations.delete(key)
  }
}

async function configureSetup(projectId: string, repositoryId: string, script: string) {
  const result = await latestMutation(
    ['script', projectId, repositoryId],
    api.configureSetup(projectId, { repositoryId, script }),
  )
  if (result?.id !== projectId) return
  const project = projects.value.find((row) => row.id === projectId)
  if (!project?.spaces.some((space) => space.repos.some((repo) => repo.repositoryId === repositoryId))) return

  if (project.revision > result.revision) return project.setupScripts?.[repositoryId] ?? ''

  // A newer project revision can include a rename. Merge only this repository's script.
  invalidateRefresh()
  if (result.revision > project.revision) project.name = result.name
  project.revision = result.revision
  const value = result.setupScripts?.[repositoryId]
  if (value === undefined) delete project.setupScripts?.[repositoryId]
  else project.setupScripts = { ...project.setupScripts, [repositoryId]: value }
  return value ?? ''
}

function findSpace(space: Space) {
  const project = projects.value.find((row) => row.id === space.projectId)
  return project?.spaces.find((row) => row.id === space.id)
}

async function retrySetup(space: Space, repo: SpaceRepo) {
  const { repositoryId, setup } = repo
  const result = await latestMutation(
    ['setup', space.projectId, space.id, repositoryId],
    api.retrySetup(space, repositoryId),
  )
  const updated = result?.repos.find((row) => row.repositoryId === repositoryId)
  const latest = findSpace(space)
  if (!result || !latest || latest.revision > result.revision) return
  const current = latest.repos.find((row) => row.repositoryId === repositoryId)
  if (!updated || current?.setup?.state !== 'failed' || current.setup.startedAt !== setup?.startedAt) return
  invalidateRefresh()
  latest.name = result.name
  latest.revision = result.revision
  current.setup = updated.setup
}

async function renameProject(...args: Parameters<typeof api.renameProject>) {
  const [id] = args
  const account = accountGeneration
  const result = await api.renameProject(...args)
  if (account !== accountGeneration || result.id !== id) return
  const current = projects.value.find(row => row.id === id && !row.shared)
  if (!current || current.revision > result.revision) return
  // Workspaces have their own revisions and may already be newer.
  invalidateRefresh()
  current.name = result.name
  current.revision = result.revision
}

async function renameSpace(...args: Parameters<typeof api.renameSpace>) {
  const [space] = args
  // A later edit can conflict. Apply successful writes in server revision
  // order even if the competing editor received its error first.
  const account = accountGeneration
  const result = await api.renameSpace(...args)
  if (account !== accountGeneration) return
  const current = findSpace(space)
  if (!current || current.removalPending || current.revision > result.revision) return
  invalidateRefresh()
  current.name = result.name
  current.revision = result.revision
}

async function retrySpace(...args: Parameters<typeof api.retrySpace>) {
  const [space] = args
  const result = await latestMutation(['checkout', space.projectId, space.id], api.retrySpace(...args))
  const current = findSpace(space)
  if (!result || !current || current.removalPending || (current.ready && !result.ready)) return
  const members = new Map(current.repos.map((repo) => [repo.repositoryId, repo]))
  const repos: SpaceRepo[] = []
  for (const repo of result.repos) {
    const member = members.get(repo.repositoryId)
    // A refresh can already show a later checkout or exclusion. Neither can be undone by a retry.
    if (!member || (member.ready && !repo.ready)) return
    repos.push(member.ready ? member : repo)
  }
  save({ ...current, name: result.name, ready: result.ready, revision: result.revision, repos })
}

async function setProjectIcon(id: string, icon: NonNullable<Project['icon']>) {
  const result = await latestMutation(['icon', id], api.setProjectIcon(id, icon))
  const target = projects.value.find((row) => row.id === id)
  if (!target || !result || target.revision > result.revision) return
  invalidateRefresh()
  if (result.revision > target.revision) target.name = result.name
  target.icon = result.icon
  target.revision = result.revision
}

function reveal(spaceId: string) {
  const project = projects.value.find((row) => row.spaces.some((s) => s.id === spaceId))
  if (!project) return
  const task = project.spaces.find((row) => row.id === spaceId)?.taskId
  const primary = project.spaces.find((row) => row.taskId === task && row.kind === 'default')
  if (primary) collapsed.value.delete(primary.id)
}

export function useProjects() {
  return {
    projects,
    lastProjectRoute,
    editingIcon,
    loading,
    empty,
    home,
    spaces,
    selection,
    manager,
    creation,
    creations,
    error,
    collapsed,
    refresh,
    save,
    configureSetup,
    retrySetup,
    renameProject,
    renameSpace,
    retrySpace,
    setProjectIcon,
    reveal,
  }
}
