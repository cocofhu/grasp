import { onBeforeUnmount, reactive, type Ref } from 'vue'
import { getFeatures } from '@/plugins/api/features'
import { apiErrorText } from '@/plugins/api/transport/apiErrors'
import type { ExtensionReferenceCandidate, ReferenceExtensionId, ArtifactReferenceCandidate, GitHubReferenceCandidate, ReferenceSearchLane, ReferenceSearchResult, ConversationReferenceCandidate } from '@/plugins/api/transport/apiTypes'
import type { ReferenceScope, ReferenceSearchParams, ScopedReferenceSearch } from '@/plugins/api/reference'
import { visibleReferenceSources, referenceSource, referenceSourceByTab, type ReferenceTab } from '@plugins/conversation/web/contracts/referenceSources'
import { parseGitHubReference } from '@plugins/conversation/web/contracts/referenceTokens'

export type { ReferenceScope, ScopedReferenceSearch } from '@/plugins/api/reference'

export type { ReferenceTab } from '@plugins/conversation/web/contracts/referenceSources'
export type GitHubStateFilter = 'open' | 'all'

type LaneName = ReferenceSearchLane
type LaneParams = Omit<ReferenceSearchParams, 'lane' | 'page'>

function scopeKey(scope: ReferenceScope) {
  if ('sessionId' in scope) return `s:${scope.sessionId}`
  return JSON.stringify([scope.projectId, scope.agent, scope.repositories])
}

function fetchLane(scope: ReferenceScope, params: ReferenceSearchParams, signal: AbortSignal, scopedSearch?: ScopedReferenceSearch) {
  if (scopedSearch) return scopedSearch<any>('sessionId' in scope ? scope.sessionId : '', params, signal)
  const client = getFeatures().reference?.client
  if (!client) return Promise.resolve<ReferenceSearchResult<any>>({ lane: params.lane, items: [] })
  if ('sessionId' in scope) return client.session<any>(scope.sessionId, params, signal)
  return client.launch<any>({ ...params, ...scope }, signal)
}
type LaneState<T> = {
  items: T[]
  loading: boolean
  paging: boolean
  skipped: boolean
  /** True once any reply (or failure) has landed since the lane was last reset. */
  settled: boolean
  error: string
  errorCode: string
  incomplete: boolean
  waiting: boolean
  hint: string
  total?: number
  nextPage?: number
  counts?: { issue?: number; pr?: number }
}

const CACHE_TTL = 5 * 60_000
const DEBOUNCE: Partial<Record<LaneName, number>> = { discussion: 250, github: 250 }
const GITHUB_EXACT = /^(?:https?:\/\/github\.com\/|[\w.-]+\/[\w.-]+#\d+$|#\d+$)/i

function emptyLane<T>(): LaneState<T> {
  return { items: [], loading: false, paging: false, skipped: false, settled: false, error: '', errorCode: '', incomplete: false, waiting: false, hint: '', nextPage: undefined, counts: undefined, total: undefined }
}

/**
 * Picker search with one lane per source: debounced, cancelled when the query
 * moves on, sequence-checked so a slow reply never overwrites a newer one,
 * and cached per query for five minutes after a complete success. The previous results, hint or error
 * stay on screen until the new reply lands, so typing does not flash.
 */
export function useReferenceSearch(scope: Ref<ReferenceScope>, scopedSearch?: ScopedReferenceSearch) {
  const conversation = reactive(emptyLane<ConversationReferenceCandidate>()) as LaneState<ConversationReferenceCandidate>
  const github = reactive(emptyLane<GitHubReferenceCandidate>()) as LaneState<GitHubReferenceCandidate>
  const discussion = reactive(emptyLane<GitHubReferenceCandidate>()) as LaneState<GitHubReferenceCandidate>
  const artifact = reactive(emptyLane<ArtifactReferenceCandidate>()) as LaneState<ArtifactReferenceCandidate>
  const extensions: Record<ReferenceExtensionId, LaneState<ExtensionReferenceCandidate>> = {}
  const sources = visibleReferenceSources()
  const active = new Set(sources.map(source => source.lane))
  for (const name of active) {
    if (name.startsWith('x_')) extensions[name as ReferenceExtensionId] = reactive(emptyLane<ExtensionReferenceCandidate>())
  }
  const lanes = Object.assign(extensions, { conversation, github, discussion, artifact })
  const names = Object.keys(lanes) as LaneName[]
  type Control = { seq: number; timer?: ReturnType<typeof setTimeout>; abort?: AbortController }
  const control = Object.fromEntries(names.map(name => [name, { seq: 0 }])) as Record<LaneName, Control>
  const cache = new Map<string, { at: number; data: ReferenceSearchResult<any> }>()

  // A retry deadline is not a search result. Keep it across tab changes
  // without reusing failed data as a successful first page.
  const retryAt = new Map<string, number>()

  function apply<T>(lane: LaneState<T>, data: ReferenceSearchResult<T>, append = false) {
    lane.items = append ? [...lane.items, ...data.items] : data.items
    lane.total = data.total
    lane.nextPage = data.nextPage
    lane.counts = data.counts ?? (append ? lane.counts : undefined)
    lane.hint = data.hint || ''
    lane.error = apiErrorText(data.error, '')
    lane.errorCode = data.error?.reason || ''
    lane.incomplete = !!data.incomplete || (append && lane.incomplete)
    lane.settled = true
  }

  function cancel(name: LaneName) {
    const c = control[name]
    clearTimeout(c.timer)
    c.abort?.abort()
    c.seq++
  }

  function run(name: LaneName, params: LaneParams, page = 1, force = false) {
    if (!active.has(name)) {
      skip(name)
      return
    }
    const lane = lanes[name] as LaneState<any>
    const c = control[name]
    const key = `${scopeKey(scope.value)}|${name}|${params.kind || ''}|${params.state || ''}|${params.q.toLowerCase()}`
    cancel(name)
    const my = c.seq
    lane.skipped = false
    lane.waiting = false
    const hit = page === 1 && !force ? cache.get(key) : undefined
    if (page === 1) {
      lane.paging = false
      if (hit) {
        apply(lane, hit.data)
        lane.loading = false
        if (Date.now() - hit.at < CACHE_TTL) return
      }
      lane.loading = true
    } else {
      lane.paging = true
    }
    const debounce = force || page > 1 || ((name === 'github' || name === 'discussion') && GITHUB_EXACT.test(params.q)) ? 0 : (DEBOUNCE[name] ?? 120)
    const delay = Math.max(debounce, (retryAt.get(key) ?? 0) - Date.now())
    c.timer = setTimeout(async () => {
      retryAt.delete(key)
      const abort = new AbortController()
      c.abort = abort
      try {
        const data = await fetchLane(scope.value, { lane: name, ...params, page }, abort.signal, scopedSearch)
        if (my !== c.seq) return
        if (data.error || data.incomplete) cache.delete(key)
        else if (page === 1) cache.set(key, { at: Date.now(), data })
        apply(lane, data, page > 1)
        const wait = data.error?.retryAfterMs ?? 0
        if (wait > 0) {
          retryAt.set(key, Date.now() + wait)
          lane.waiting = true
          c.timer = setTimeout(() => { lane.waiting = false; retryAt.delete(key) }, wait)
        }
      } catch (e: any) {
        if (abort.signal.aborted || my !== c.seq) return
        cache.delete(key)
        if (page === 1) {
          Object.assign(lane, emptyLane())
        }
        lane.error = String(e?.message || e)
        lane.errorCode = 'upstream'
        lane.settled = true
      } finally {
        if (my === c.seq) {
          lane.loading = false
          lane.paging = false
        }
      }
    }, delay)
  }

  function skip(name: LaneName) {
    cancel(name)
    Object.assign(lanes[name], emptyLane(), { skipped: true })
  }

  function laneParams(name: LaneName, q: string, tab: ReferenceTab, state: GitHubStateFilter): LaneParams {
    if (name === 'github') {
      const source = referenceSourceByTab(tab)
      return { q, state, kind: source?.lane === name ? source.kind : undefined }
    }
    if (name === 'discussion') return { q, state }
    return { q }
  }

  let previousScope = scopeKey(scope.value)

  /** Each tab keeps a result count. An exact GitHub URL searches only its own kind. */
  function search(q: string, tab: ReferenceTab, state: GitHubStateFilter) {
    const key = scopeKey(scope.value)
    if (key !== previousScope) {
      // Never offer a stale row from another project while the new request loads.
      for (const name of names) skip(name)
      previousScope = key
    }
    const query = q.trim()
    const link = /^https?:\/\//i.test(query) ? parseGitHubReference(query) : null
    const linkLane = referenceSource(link?.kind)?.lane
    // Reserve numeric issue shortcuts only when a GitHub source is installed.
    const local = !link && !(active.has('github') && /^#\d+$/.test(query))
    for (const name of names) {
      if (name === 'github' || name === 'discussion') continue
      if (name.startsWith('x_') ? !link : local) run(name, { q: query })
      else skip(name)
    }
    if (!link || linkLane === 'discussion') run('discussion', laneParams('discussion', query, tab, state))
    else skip('discussion')
    if (linkLane === 'discussion') skip('github')
    else run('github', laneParams('github', query, tab, state))
  }

  function loadMore(name: LaneName, q: string, tab: ReferenceTab, state: GitHubStateFilter) {
    const lane = lanes[name]
    if (!lane.nextPage || lane.loading || lane.paging) return
    run(name, laneParams(name, q.trim(), tab, state), lane.nextPage)
  }

  function retry(name: LaneName, q: string, tab: ReferenceTab, state: GitHubStateFilter) {
    const lane = lanes[name]
    if (lane.loading || lane.paging || lane.waiting) return
    // A partial page cannot supply a reliable continuation offset.
    run(name, laneParams(name, q.trim(), tab, state), 1, true)
  }

  function reset() {
    for (const name of names) {
      cancel(name)
      Object.assign(lanes[name], emptyLane())
    }
  }

  onBeforeUnmount(reset)
  return Object.assign(lanes, { search, loadMore, retry, reset })
}
