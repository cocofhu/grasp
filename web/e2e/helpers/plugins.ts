import { selectedPlugins } from '../../src/plugins/selection.generated'

export const withoutReference = !selectedPlugins.has('reference')
export const withoutPageHarness = !selectedPlugins.has('page-harness')
