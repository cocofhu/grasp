import { computed, ref, shallowRef, watch } from 'vue'
import { api } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'
import type { Project, Space, SpaceRepo } from '@/lib/api/clients/projectsClient'

export function spacePath(project: Project, space: Space) {
  const names: string[] = []
  const seen = new Set<string>()
  let current: Space | undefined = space
  while (current && current.id !== project.defaultSpaceId && !seen.has(current.id)) {
    names.unshift(current.name)
    seen.add(current.id)
    const id: string | undefined = current.parentId
    current = project.spaces.find((s) => s.id === id)
  }
  return [project.name, ...names].join(' / ')
}

type Manager =
  | { kind: 'project'; repositoryId?: string }
  | { kind: 'child' | 'inspect' | 'delete'; projectId: string; spaceId: string }

const projects = ref<Project[]>([])
const selection = ref('')
const loading = ref(false)
const error = ref('')
const manager = shallowRef<Manager>()
const collapsed = ref(new Set<string>())
const home = computed(() => projects.value.find((row) => row.id === selection.value))
const loaded = ref(false)
const empty = computed(() => loaded.value && !projects.value.length && !error.value)
const spaces = computed(() => projects.value.flatMap((project) => project.spaces.map((space) => ({ project, space }))))
let version = 0
let request: Promise<void> | undefined
const mutations = new Map<string, Promise<unknown>>()

export function resetProjects() {
  version++
  request = undefined
  mutations.clear()
  projects.value = []
  loaded.value = false
  loading.value = false
  error.value = ''
  selection.value = ''
  manager.value = undefined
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
  if (index >= 0) target.spaces.splice(index, 1, row)
  else target.spaces.push(row)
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

  // Only this repository's script belongs to the write. Other fields can already be newer.
  invalidateRefresh()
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
  const current = findSpace(space)?.repos.find((row) => row.repositoryId === repositoryId)
  if (!updated || current?.setup?.state !== 'failed' || current.setup.startedAt !== setup?.startedAt) return
  invalidateRefresh()
  current.setup = updated.setup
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
  save({ ...current, ready: result.ready, repos })
}

async function setSpaceVisibility(space: Space, hidden: boolean) {
  const result = await latestMutation(
    ['visibility', space.projectId, space.id],
    api.setSpaceVisibility(space, hidden),
  )
  const current = findSpace(space)
  if (result && current) save({ ...current, hidden: result.hidden })
}

function reveal(spaceId: string) {
  const project = projects.value.find((row) => row.spaces.some((s) => s.id === spaceId))
  if (!project) return
  let id: string | undefined = spaceId
  const seen = new Set<string>()
  while (id && !seen.has(id)) {
    seen.add(id)
    collapsed.value.delete(id)
    id = project.spaces.find((s) => s.id === id)?.parentId
  }
}

export function useProjects() {
  return {
    projects, loading, empty, home, spaces, selection, manager, error, collapsed,
    refresh, save, configureSetup, retrySetup, retrySpace, setSpaceVisibility, reveal,
  }
}
