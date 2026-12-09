package api

// SandboxResources identifies the namespace of a Solo session's artifacts and preview.
type SandboxResources struct {
	RunID           string
	Running         bool
	PreviewArtifact string
}
