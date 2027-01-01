import { computed, ref, shallowRef, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Agent } from '@/plugins/api/transport/apiTypes'
import { httpStatusOf } from '@/plugins/api/shared/listRequestSeq'
import { isManagedRegionKey } from '@/plugins/api/shared/regionPolicy'
import { api } from '../../contracts/client'
import { capabilityIssueKey, validateCapabilities } from '../../contracts/agentCapabilities'
import { draftMcpToApi, envRowErrors, fromDraft, type AgentStudioDraft as Draft } from './agentStudioDraft'
import { instructionsPath } from './agentSkills'
import type { StudioTab } from './agentStudioTabs'

type Setting = 'icon' | 'capabilities' | 'meta'
type Section = StudioTab | 'icon'
type RawTab = 'mcp' | 'env'

function regionEnv(agent: Agent, managed: boolean) {
  return Object.fromEntries(Object.entries(agent.env ?? {}).filter(([key]) => isManagedRegionKey(key) === managed))
}

function changedSections(saved: Agent, current: Agent) {
  const changed = new Set<Section>()
  const differs = (a: unknown, b: unknown) => JSON.stringify(a) !== JSON.stringify(b)
  if (differs(saved.icon, current.icon)) changed.add('icon')
  if (differs(saved.capabilities, current.capabilities)) changed.add('capabilities')
  if (differs(saved.mcp, current.mcp)) changed.add('mcp')
  if (differs(saved.modelBinding, current.modelBinding) || saved.acpBackend !== current.acpBackend
    || differs(saved.layout, current.layout) || differs(regionEnv(saved, true), regionEnv(current, true))) changed.add('meta')
  if (differs(regionEnv(saved, false), regionEnv(current, false))
    || differs(saved.credentialBindings, current.credentialBindings)) changed.add('env')

  // File contents can total 64 MiB. Compare the strings directly on each edit.
  const files = new Map(saved.files?.map(file => [file.path, file.content]))
  for (const file of current.files ?? []) {
    if (files.get(file.path) !== file.content) changed.add(file.path === instructionsPath ? 'instructions' : 'skills')
    files.delete(file.path)
  }
  for (const path of files.keys()) changed.add(path === instructionsPath ? 'instructions' : 'skills')
  return changed
}

// The API replaces the entire agent. Only copy the settings the user just changed.
function withSettings(saved: Agent, current: Agent, fields: Set<Setting>) {
  const payload = { ...saved }
  if (fields.has('icon')) {
    if (current.icon) payload.icon = current.icon
    else delete payload.icon
  }
  if (fields.has('capabilities')) payload.capabilities = current.capabilities
  if (fields.has('meta')) {
    payload.modelBinding = current.modelBinding
    payload.acpBackend = current.acpBackend
    payload.layout = current.layout
    payload.env = { ...regionEnv(saved, false), ...regionEnv(current, true) }
  }
  return payload
}

export function useStudioPersistence(draft: Ref<Draft | null>, agents: Ref<Agent[]>) {
  const { t } = useI18n()
  const baseline = shallowRef<Agent>()
  const current = computed(() => draft.value && fromDraft(draft.value))
  const invalidJson = ref<Partial<Record<RawTab, string>>>({})
  const envError = computed(() => envRowErrors(draft.value?.env ?? []).values().next().value)
  const failed = ref<Partial<Record<Setting, string>>>({})
  let pending: { fields: Set<Setting>; snapshot: Agent } | undefined
  const writes = ref(0)
  const saving = computed(() => writes.value > 0)
  const justSaved = ref(false)
  const changed = computed(() => {
    const result = baseline.value && current.value ? changedSections(baseline.value, current.value) : new Set<Section>()
    if (invalidJson.value.mcp !== undefined) result.add('mcp')
    if (invalidJson.value.env !== undefined || envError.value) result.add('env')
    return result
  })
  const dirty = computed(() => changed.value.size > 0)
  const autoError = computed(() => {
    const fields = Object.keys(failed.value) as Setting[]
    if (!fields.length) return ''
    const name = fields.map(key => t(key === 'icon' ? 'pages.agentStudio.identityIcon.label' : 'pages.agentStudio.tabs.' + key)).join(' / ')
    return t('pages.agentStudio.autoFailed', { name, reason: failed.value[fields[0]!] })
  })

  watch(draft, value => {
    baseline.value = value ? fromDraft(value) : undefined
    const revision = value && agents.value.find(item => item.name === value.name)?.revision
    if (baseline.value && revision) baseline.value.revision = revision
    pending = undefined
    failed.value = {}
    invalidJson.value = {}
    justSaved.value = false
  }, { flush: 'sync' })
  watch(dirty, value => { if (value) justSaved.value = false })

  // Build each request only after the preceding PUT has published its snapshot.
  let tail = Promise.resolve()
  function enqueue(build: (saved: Agent) => Agent | undefined, onSaved?: () => void) {
    const target = draft.value
    writes.value++
    const result = tail.then(async () => {
      if (!target || target !== draft.value || !baseline.value) return false
      const payload = build({ ...baseline.value, name: target.name })
      if (!payload) return true
      // Take the revision at dispatch, after the previous request succeeded.
      // A failed conditional write must never be retried unconditionally.
      const revision = baseline.value.revision
      let committed: Agent
      try {
        const request = revision ? { ...payload, revision } : payload
        const response = await api.saveAgent(request)
        committed = response?.revision ? { ...request, revision: response.revision } : request
      } catch (error) {
        if (httpStatusOf(error) === 409) throw new Error(t('pages.agentStudio.saveConflict'))
        throw error
      }
      const i = agents.value.findIndex(agent => agent.name === payload.name)
      if (i >= 0) agents.value[i] = committed
      if (draft.value !== target) return false
      baseline.value = committed
      onSaved?.()
      justSaved.value = !dirty.value
      return true
    })
    const done = () => { writes.value-- }
    tail = result.then(done, done)
    return result
  }

  async function waitForWrites() {
    while (saving.value) await tail
  }

  function saveSettings(fields: Setting[]) {
    if (!fields.length || !current.value) return
    if (pending) {
      for (const field of fields) pending.fields.add(field)
      pending.snapshot = current.value
      return
    }
    const request = { fields: new Set(fields), snapshot: current.value }
    pending = request
    const target = draft.value
    const batch = new Set<Setting>()
    void enqueue(saved => {
      if (pending === request) pending = undefined
      const latest = request.snapshot
      const changes = changedSections(saved, latest)
      for (const field of request.fields) {
        delete failed.value[field]
        if (changes.has(field)) batch.add(field)
      }
      if (!batch.size) return
      if (batch.has('capabilities')) {
        const issue = validateCapabilities(latest.capabilities)
        if (issue) throw new Error(t(capabilityIssueKey(issue), { value: issue.value }))
      }
      return withSettings(saved, latest, batch)
    }).catch(error => {
      if (target !== draft.value) return
      for (const field of batch) {
        if (changed.value.has(field)) failed.value[field] = error instanceof Error ? error.message : String(error)
      }
    })
  }

  // Only user choices replace these values. Hydration and discard replace the draft.
  // Vue batches a model choice with its corresponding backend, path and region.
  watch([draft, () => draft.value?.icon, () => draft.value?.modelBinding,
    () => draft.value?.capabilities, () => draft.value?.capabilities?.tools],
  ([target, icon, model, caps, tools], [previous, oldIcon, oldModel, oldCaps, oldTools]) => {
    if (!target || target !== previous) return
    const fields: Setting[] = []
    if (icon !== oldIcon) fields.push('icon')
    if (model !== oldModel) fields.push('meta')
    if (caps !== oldCaps || tools !== oldTools) fields.push('capabilities')
    saveSettings(fields)
  })

  function retrySettings() {
    saveSettings(Object.keys(failed.value) as Setting[])
  }

  function saveAll() {
    // fromDraft returns a detached snapshot. Later keystrokes stay dirty even
    // when a previous automatic write is still awaiting its response.
    pending = undefined
    const snapshot = current.value
    const savingMcp = changed.value.has('mcp')
    return enqueue(saved => {
      if (!snapshot) return
      const payload = { ...snapshot, name: saved.name, mcp: savingMcp ? snapshot.mcp : saved.mcp }
      if (changedSections(saved, payload).size) return payload
    }, () => { failed.value = {} })
  }

  function saveMcp(services: Draft['mcp']) {
    pending = undefined
    return enqueue(saved => ({ ...saved, mcp: services.map(draftMcpToApi) }), () => {
      draft.value!.mcp = services
    })
  }

  return { invalidJson, envError, changed, dirty, saving, justSaved, autoError, retrySettings, waitForWrites, saveAll, saveMcp }
}
