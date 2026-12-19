import { computed, ref, watch, type Ref } from 'vue'
import { api } from '@/lib/api/api'
import { cliCatalogFailed, loadCliModels } from '@/lib/agent/cliCatalog'
import type { Agent, CliCatalogModel, CredentialItem, ModelConfiguration, ModelConnection } from '@/lib/api/apiTypes'
import { boundConfigurationIds, effectiveModelAgent, parseModelRoute } from '@/lib/agent/modelBindings'
import { ensureModelCatalogEvents, modelCatalogRevision } from '@/lib/api/modelCatalogEvents'
import { boundModelChoices, configurationCatalog, type ConfiguredModelChoice } from './configuredModels'

export type ScopedSessionModelCatalog = {
  agent?: Pick<Agent, 'name' | 'modelBinding'>
  configurations?: ModelConfiguration[]
  connections?: ModelConnection[]
  cliModels?: Record<string, CliCatalogModel[]>
  cliFailed?: boolean
  efforts?: Record<string, Record<string, string[] | null>>
  unavailableConfigurationIds?: string[]
  runtime?: {
    default: string
    models: { id: string; name: string; vendor?: string; unavailable?: boolean; reasoningEfforts?: string[]; serviceTiers?: string[] }[]
  }
}

/** One reactive directory for every group bound to the session's Agent. */
export function useSessionModelCatalog(agentName: Ref<string>, scopedSource?: () => Promise<ScopedSessionModelCatalog>) {
  const agents = ref<Agent[]>([])
  const scope = ref<ScopedSessionModelCatalog>()
  const configurations = ref<ModelConfiguration[]>([])
  const connections = ref<ModelConnection[]>([])
  const credentials = ref<CredentialItem[]>()
  const cliModels = ref<Record<string, CliCatalogModel[]>>({})
  const cliReady = ref(false)
  const cliFailed = ref(false)
  const listState = ref<'idle' | 'loading' | 'ok' | 'error'>('idle')
  const connectionLoaded = ref(false)
  let loadGeneration = 0
  let cliGeneration = 0
  const agent = computed(() => scope.value?.agent ?? agents.value.find(item => item.name === agentName.value) ?? null)
  const bound = computed(() => boundConfigurationIds(agent.value?.modelBinding, configurations.value))
  const active = computed(() => bound.value.map(id => configurations.value.find(row => row.id === id && row.state === 'active')).filter((row): row is ModelConfiguration => !!row))
  const hasConnections = computed(() => active.value.some(row => row.binding.kind === 'connection'))
  const hasPlatform = computed(() => active.value.some(row => row.binding.kind === 'platform'))
  const catalogConfirmed = computed(() => listState.value === 'ok' && (!hasConnections.value || connectionLoaded.value) && (!hasPlatform.value || cliReady.value && !cliFailed.value))
  const choices = computed<ConfiguredModelChoice[]>(() => {
    const runtime = scope.value?.runtime
    if (runtime) {
      const ordered = [...runtime.models].sort((a, b) => Number(b.id === runtime.default) - Number(a.id === runtime.default))
      return ordered.map(row => ({
        id: row.id, name: row.name || row.id, hint: row.id, vendor: row.vendor || '', backend: !row.vendor,
        unavailable: !!row.unavailable, efforts: row.reasoningEfforts,
        serviceTiers: row.serviceTiers,
      }))
    }
    const rows = boundModelChoices({
      binding: agent.value?.modelBinding, configurations: configurations.value, connections: connections.value,
      cliModels: cliModels.value, cliReady: cliReady.value && !cliFailed.value, connectionReady: connectionLoaded.value, credentials: credentials.value,
    })
    if (!scope.value) return rows
    return rows.map(({ defaultEffort, ...row }) => {
      const efforts = scope.value?.efforts?.[row.configurationId || '']?.[row.modelId || ''] || []
      return {
        ...row,
        efforts,
        ...(defaultEffort && efforts.includes(defaultEffort) ? { defaultEffort } : {}),
        unavailable: row.unavailable || !!scope.value?.unavailableConfigurationIds?.includes(row.configurationId || ''),
      }
    })
  })
  const ready = computed(() => catalogConfirmed.value)
  const configLoaded = computed(() => listState.value === 'ok')
  const blocked = computed(() => (!!agentName.value || !!scopedSource) && (listState.value === 'error' || listState.value === 'ok' && (hasConnections.value && !connectionLoaded.value || hasPlatform.value && cliFailed.value)))

  watch(() => [...new Set(active.value.map(row => configurationCatalog(row).key))].join('|'), async () => {
    if (scopedSource) return
    const generation = ++cliGeneration
    cliReady.value = false
    cliFailed.value = false
    const catalogs = [...new Map(active.value.map(row => configurationCatalog(row)).map(item => [item.key, item])).values()]
    const rows = await Promise.all(catalogs.map(async item => [item, await loadCliModels(item.backend, item.site)] as const))
    if (generation !== cliGeneration) return
    cliModels.value = Object.fromEntries(rows.map(([item, models]) => [item.key, models]))
    cliFailed.value = rows.some(([item]) => cliCatalogFailed(item.backend, item.site))
    cliReady.value = true
  })

  async function load() {
    const generation = ++loadGeneration
    listState.value = 'loading'
    try {
      if (scopedSource) {
        const data = await scopedSource()
        if (generation !== loadGeneration) return
        scope.value = data
        configurations.value = data.configurations || []
        connections.value = data.connections || []
        cliModels.value = data.cliModels || {}
        cliFailed.value = !!data.cliFailed
        cliReady.value = true
        connectionLoaded.value = true
        listState.value = 'ok'
        return
      }
      const [listed, configs, services, keys] = await Promise.all([
        api.listAgents(), api.listModelConfigurations(),
        api.listModelConnections().then(value => ({ ok: true, items: value.items })).catch(() => ({ ok: false, items: [] as ModelConnection[] })),
        Promise.resolve().then(() => api.listCredentials?.()).then(value => value?.items).catch(() => undefined),
      ])
      const defaults = listed.some(agent => agent.inheritModel) ? await api.getSharedAgentConfig() : undefined
      if (generation !== loadGeneration) return
      agents.value = listed.map(agent => effectiveModelAgent(agent, defaults))
      configurations.value = configs.items
      if (services.ok) connections.value = services.items
      if (keys !== undefined) credentials.value = keys
      connectionLoaded.value = services.ok
      listState.value = 'ok'
    } catch {
      if (generation === loadGeneration) listState.value = 'error'
      // A failed read preserves the last known directory and the selected route.
    }
  }
  if (scopedSource) {
    void load()
  } else {
    ensureModelCatalogEvents()
    watch(modelCatalogRevision, () => void load())
    watch(agentName, () => void load(), { immediate: true })
  }

  /** Null means the server directory has not safely confirmed membership. */
  function modelInConfiguration(id: string, configurationId?: string): boolean | null {
    if (listState.value !== 'ok') return null
    const route = parseModelRoute(id)
    const groupId = configurationId || route.configurationId || agent.value?.modelBinding?.configurationId
    if (!groupId || !bound.value.includes(groupId)) return false
    const configuration = active.value.find(row => row.id === groupId)
    if (!configuration) return false
    const primary = configuration.binding.modelId?.trim() || ''
    return !route.modelId || route.modelId === primary || (configuration.binding.auxiliaryModelIds || []).includes(route.modelId)
  }
  return { choices, ready, blocked, configLoaded, catalogConfirmed, modelInConfiguration, defaultConfigurationId: computed(() => agent.value?.modelBinding?.configurationId || '') }
}
