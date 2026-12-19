package api

// SandboxResources identifies the namespace of a Solo session's artifacts and preview.
type SandboxResources struct {
	SessionID       string
	Running         bool
	PreviewArtifact string
}
