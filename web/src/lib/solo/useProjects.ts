import { computed, ref, shallowRef, watch } from 'vue'
import { api } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'
import type { Project, Space } from '@/lib/api/clients/projectsClient'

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

export function resetProjects() {
  version++
  request = undefined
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

function save(row: Project | Space) {
  // An older list response must never replace newly created or retried work.
  version++
  request = undefined
  loading.value = false
  error.value = ''
  if ('spaces' in row) {
    const index = projects.value.findIndex((project) => project.id === row.id)
    if (index >= 0) projects.value.splice(index, 1, row)
    else {
      projects.value.unshift(row)
      selection.value = row.id
    }
    return
  }
  const target = projects.value.find((project) => project.id === row.projectId)
  if (!target) return
  const index = target.spaces.findIndex((s) => s.id === row.id)
  if (index >= 0) target.spaces.splice(index, 1, row)
  else target.spaces.push(row)
  reveal(row.id)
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
  return { projects, loading, empty, home, spaces, selection, manager, error, refresh, save, reveal, collapsed }
}
