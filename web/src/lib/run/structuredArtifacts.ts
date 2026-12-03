// The Go node registry generates the manifest used by these mappings.
// Run `go generate ./internal/nodereg/` from the server directory to refresh it.

import manifest from '@/data/nodeManifest.generated.json'

type NodeManifest = {
  outputKeyToArtifact: Record<string, string>
  artifactToOutputJSON: Record<string, string>
}

const m = manifest as NodeManifest

export const OUTPUT_KEY_TO_ARTIFACT: Record<string, string> = m.outputKeyToArtifact

export const ARTIFACT_TO_OUTPUT_JSON: Record<string, string> = m.artifactToOutputJSON
