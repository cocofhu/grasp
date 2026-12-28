// Build-time capabilities, available even before the plugin registry is ready.
export { embedEnabled, selectedPlugins } from '@/plugins/selection.generated'
export { TOOL_GROUPS } from '@/plugins/tools.generated'
export { authGuideOrder, secretEnvKeys, credentialOrder } from '@/data/codingtools.generated.json'
export { default as providerCatalog } from '@/data/provider-efforts.generated.json'
