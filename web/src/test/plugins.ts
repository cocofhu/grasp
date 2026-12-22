import { featurePlugins } from '@/plugins/registry.generated'

/**
 * True when the build leaves out the @ reference plugin, as profiles/minimal.yaml
 * does. Cases that exercise reference pickers, chips or sources run with
 * `it.skipIf(withoutReference)`, so the minimal build still runs every core case.
 */
export const withoutReference = !featurePlugins.reference

/** True when the build leaves out the workspace changes plugin; its toolbar and composer entries are absent. */
export const withoutWorkspaceChanges = !featurePlugins.toolbarWidgets.some(widget => widget.id === 'workspace-changes')
