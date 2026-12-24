import type { CliCatalogModel, ConcreteModelBinding, CredentialItem, ModelBinding, ModelConfiguration, ModelConnection } from '@/plugins/api/transport/apiTypes'
import { modelVendor } from '@plugins/agent/web/contracts/cliModelView'
import { effortChoices, validEffortToken } from '@plugins/agent/web/contracts/fixedEffort'
import { credentialUsable } from '@plugins/agent/web/contracts/modelRouting'
import { boundConfigurationIds, modelRouteValue } from '@plugins/agent/web/contracts/modelBindings'
import { cliCatalogKey } from '@plugins/agent/web/contracts/cliCatalogKey'
import { i18n } from '@/plugins/api/shared/i18n'

/** The CLI shortlist a group reads: its tool, narrowed to its platform site. */
export function configurationCatalog(configuration: Pick<ModelConfiguration, 'backend' | 'binding'>): { key: string; backend: string; site: string } {
  const site = configuration.binding.kind === 'platform' ? configuration.binding.toolSettings?.site?.trim() || '' : ''
  return { key: cliCatalogKey(configuration.backend, site), backend: configuration.backend, site }
}

/** The speed tier behind the Fast toggle. Empty selects the standard tier. */
export const FAST_SERVICE_TIER = 'fast'

export function listedEfforts(efforts?: readonly string[]): string[] {
  return [...new Set((efforts || []).map(value => value.trim()).filter(Boolean))]
}

/** The coding tool's own level when it names a listed one, else max, else the last. */
export function defaultReasoningEffort(levels: readonly string[], preferred = ''): string {
  if (preferred && levels.includes(preferred)) return preferred
  return levels.includes('max') ? 'max' : levels.at(-1) || ''
}

export interface ConfiguredModelChoice {
  id: string
  name: string
  hint: string
  vendor: string
  /** Use the coding-tool mark, including the automatic sparkle. */
  backend: boolean
  unavailable: boolean
  /** Exact levels accepted by this model and its coding-tool adapter. */
  efforts?: string[]
  /** The listed level the coding tool runs this model at by default. */
  defaultEffort?: string
  /** Speed tiers beyond standard that this exact model accepts. */
  serviceTiers?: string[]
  configurationId?: string
  bindingKind?: ConcreteModelBinding['kind']
  modelId?: string
  configurationName?: string
  tool?: string
  source?: string
}

/** Expand every bound group without merging same-named models from different accounts. */
export function boundModelChoices(input: {
  binding?: ModelBinding
  configurations: ModelConfiguration[]
  connections: ModelConnection[]
  cliModels: Record<string, CliCatalogModel[]>
  cliReady: boolean
  connectionReady?: boolean
  credentials?: CredentialItem[]
}): ConfiguredModelChoice[] {
  const ids = boundConfigurationIds(input.binding, input.configurations)
  const grouped = !!input.binding?.allConfigurations || ids.length > 1
  return ids.flatMap(id => {
    const configuration = input.configurations.find(row => row.id === id && row.state === 'active')
    if (!configuration) return []
    const binding = configuration.binding
    const connection = binding.kind === 'connection' ? input.connections.find(row => row.id === binding.connectionId && row.state === 'active') : undefined
    const credentialId = binding.kind === 'platform' ? binding.credentialId : connection?.credentialId
    const credentialUnavailable = input.credentials !== undefined && !input.credentials.some(credential => credential.id === credentialId && credentialUsable(credential))
    return configuredModelChoices({
      binding, configurationName: configuration.name, backend: configuration.backend,
      cliModels: input.cliModels[configurationCatalog(configuration).key] || [], connectionModels: connection?.models,
      connectionModelServiceTiers: connection?.modelServiceTiers,
      providerId: connection?.providerId, baseUrl: connection?.baseUrl,
      catalogReady: binding.kind === 'connection' ? !!connection && input.connectionReady !== false : input.cliReady,
    }).map(choice => ({
      ...choice,
      id: grouped ? modelRouteValue(id, choice.id) : choice.id,
      configurationId: id, modelId: choice.id, configurationName: configuration.name,
      bindingKind: binding.kind,
      tool: configuration.backend, source: connection?.name,
      unavailable: choice.unavailable || credentialUnavailable || (binding.kind === 'connection' && input.connectionReady !== false && !connection),
    }))
  })
}

/**
 * Models a Conversation start may offer. Empty id is the platform automatic primary.
 * The list follows configuration order and does not label primary or auxiliary.
 */
export function configuredModelChoices(input: {
  binding?: ConcreteModelBinding | null
  /** 自动平台主模型可使用配置名称；具体模型始终显示真实模型名称。 */
  configurationName?: string
  backend: string
  cliModels?: CliCatalogModel[]
  connectionModels?: { id: string; name?: string; reasoningEfforts?: string[]; capabilities?: { reasoning?: boolean } }[]
  connectionModelServiceTiers?: ModelConnection['modelServiceTiers']
  providerId?: string
  baseUrl?: string
  catalogReady: boolean
}): ConfiguredModelChoice[] {
  const binding = input.binding
  if (!binding) return []
  const primary = binding.modelId?.trim() || ''
  const configurationName = input.configurationName?.trim() || ''
  const auxiliary = (binding.auxiliaryModelIds || []).map((id) => id.trim()).filter(Boolean)
  const ids = binding.kind === 'platform' ? [primary, ...auxiliary] : [primary, ...auxiliary].filter((id, index) => id || index > 0)
  const seen = new Set<string>()
  const choices: ConfiguredModelChoice[] = []
  for (const id of ids) {
    if (seen.has(id)) continue
    seen.add(id)
    if (!id) {
      choices.push({ id: '', name: configurationName || i18n.global.t('common.modelChoice.auto'), hint: i18n.global.t('common.modelChoice.autoHint'), vendor: input.backend, backend: true, unavailable: false })
      continue
    }
    const cli = input.cliModels?.find((model) => model.id === id)
    const connection = input.connectionModels?.find((model) => model.id === id)
    const name = cli?.name || connection?.name || id
    const vendor = modelVendor(id, cli?.name || connection?.name, cli?.vendor || input.providerId || '')
    const known = !!cli || !!connection
    const catalogOnly = input.backend === 'kimi_code' || input.backend === 'cursor'
    const supportsEffort = catalogOnly || input.backend === 'codex' || input.backend === 'deepseek_harness'
    const declaredEfforts = catalogOnly ? cli?.efforts : connection?.reasoningEfforts?.length ? connection.reasoningEfforts : input.backend === 'codex' ? cli?.efforts : undefined
    const adapterEfforts = supportsEffort && (catalogOnly || connection?.capabilities?.reasoning !== false) ? [...new Set((declaredEfforts || []).map(value => value.trim()).filter(Boolean))] : []
    const catalogEfforts = input.backend === 'opencode' ? effortChoices(input.backend, binding.kind, input.providerId, input.baseUrl, id) : []
    const savedEffort = binding.toolSettings?.modelEfforts?.[id]?.trim() || ''
    const efforts = input.backend === 'opencode' && validEffortToken(savedEffort) && !catalogEfforts.includes(savedEffort) ? [] : input.backend === 'opencode' ? catalogEfforts : adapterEfforts
    const apiTiers = binding.kind === 'connection' && input.backend === 'codex' && connection ? input.connectionModelServiceTiers?.[id] : undefined
    const platformTiers = binding.kind === 'platform' && (input.backend === 'codex' || input.backend === 'cursor') ? cli?.serviceTiers : undefined
    const serviceTiers = Array.isArray(apiTiers) ? apiTiers : platformTiers
    choices.push({
      id,
      name,
      hint: id,
      vendor: vendor || input.backend,
      backend: !vendor,
      unavailable: input.catalogReady && !known,
      efforts,
      ...(cli?.defaultEffort && efforts.includes(cli.defaultEffort) ? { defaultEffort: cli.defaultEffort } : {}),
      ...(serviceTiers?.length ? { serviceTiers: [...serviceTiers] } : {}),
    })
  }
  return choices
}
