import { computed, onBeforeUnmount, ref, watch, type ComputedRef } from 'vue'
import type { Artifact } from '@/plugins/api/shared/types'
import { api } from '../api/api'
import { artifactKey } from './reactArtifactPreview'

const pageSize = 24

// The resources snapshot is authoritative for open tabs and revocations. Fetch
// pages for the visible grid only, never using a search result as a grant.
export function useArtifactGrid(rows: ComputedRef<Artifact[]>, session: ComputedRef<string>, visible: ComputedRef<boolean>) {
  const search = ref('')
  const source = ref('')
  const keys = ref<string[]>([])
  const cursor = ref('')
  const loading = ref(false)
  const failed = ref(false)
  const byKey = computed(() => new Map(rows.value.map(a => [artifactKey(a), a])))
  const filtered = computed(() => !!(search.value.trim() || source.value))
  const paged = computed(() => !!session.value && (filtered.value || rows.value.length > pageSize))
  const items = computed(() => paged.value ? keys.value.flatMap(key => byKey.value.get(key) ?? []) : rows.value)
  const snapshot = computed(() => rows.value.map(a => [artifactKey(a), a.local, a.shared, a.referenced].join('/')).join('|'))
  let controller: AbortController | undefined

  async function load() {
    if (loading.value) return
    controller = new AbortController()
    const { signal } = controller
    const query = new URLSearchParams({ limit: String(pageSize) })
    if (cursor.value) query.set('cursor', cursor.value)
    if (source.value) query.set('source', source.value)
    if (search.value.trim()) query.set('q', search.value.trim())
    loading.value = true
    failed.value = false
    try {
      const page = await api.sessionArtifactPage(session.value, query, signal)
      if (signal.aborted) return
      keys.value = [...new Set([...keys.value, ...page.items.map(artifactKey)])]
      cursor.value = page.nextCursor
    } catch {
      if (!signal.aborted) failed.value = true
    } finally {
      if (!signal.aborted) loading.value = false
    }
  }

  watch(session, () => { search.value = ''; source.value = '' })
  watch([session, snapshot, search, source, visible], () => {
    controller?.abort()
    loading.value = false
    failed.value = false
    cursor.value = ''
    keys.value = []
    if (visible.value && paged.value) void load()
  }, { immediate: true })
  onBeforeUnmount(() => controller?.abort())
  return { items, source, search, filtered, cursor, load, failed, loading }
}
