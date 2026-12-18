import { computed, ref, shallowRef, watch } from 'vue'
import { api } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'
import type { Folder, Space } from '@/lib/api/clients/foldersClient'

import { i18n } from '@/lib/shared/i18n'

export function spacePath(folder: Folder, space: Space) {
  const names: string[] = []
  const seen = new Set<string>()
  let current: Space | undefined = space
  while (current && current.id !== folder.defaultSpaceId && !seen.has(current.id)) {
    names.unshift(current.name)
    seen.add(current.id)
    const id: string | undefined = current.parentId
    current = folder.spaces.find((s) => s.id === id)
  }
  return [folder.personal ? i18n.global.t('folders.personal') : folder.name, ...names].join(' / ')
}

type Manager =
  | { kind: 'folder'; projectId?: string }
  | { kind: 'child' | 'inspect' | 'delete'; folderId: string; spaceId: string }

const folders = ref<Folder[]>([])
const selection = ref('')
const loading = ref(false)
const error = ref('')
const manager = shallowRef<Manager>()
const collapsed = ref(new Set<string>())
const home = computed(
  () =>
    folders.value.find((f) => f.id === selection.value) || folders.value.find((f) => f.personal) || folders.value[0],
)
const spaces = computed(() => folders.value.flatMap((folder) => folder.spaces.map((space) => ({ folder, space }))))
let version = 0
let request: Promise<void> | undefined

export function resetFolders() {
  version++
  request = undefined
  folders.value = []
  loading.value = false
  error.value = ''
  selection.value = ''
  manager.value = undefined
  collapsed.value = new Set()
}

const { user } = useAuth()
watch(() => user.value?.username, resetFolders, { flush: 'sync' })

function refresh() {
  if (request) return request
  const generation = ++version
  loading.value = true
  request = api
    .listFolders()
    .then((result) => {
      if (generation !== version) return
      folders.value = result.folders || []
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

function save(row: Folder | Space) {
  // An older list response must never replace newly created or retried work.
  version++
  request = undefined
  loading.value = false
  error.value = ''
  if ('spaces' in row) {
    const index = folders.value.findIndex((folder) => folder.id === row.id)
    if (index >= 0) folders.value.splice(index, 1, row)
    else {
      folders.value.push(row)
      selection.value = row.id
    }
    return
  }
  const target = folders.value.find((f) => f.id === row.folderId)
  if (!target) return
  const index = target.spaces.findIndex((s) => s.id === row.id)
  if (index >= 0) target.spaces.splice(index, 1, row)
  else target.spaces.push(row)
  reveal(row.id)
}

function reveal(spaceId: string) {
  const folder = folders.value.find((f) => f.spaces.some((s) => s.id === spaceId))
  if (!folder) return
  let id: string | undefined = spaceId
  const seen = new Set<string>()
  while (id && !seen.has(id)) {
    seen.add(id)
    collapsed.value.delete(id)
    id = folder.spaces.find((s) => s.id === id)?.parentId
  }
}

export function useFolders() {
  return { folders, loading, home, spaces, selection, manager, error, refresh, save, reveal, collapsed }
}
