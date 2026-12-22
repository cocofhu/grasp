package api

// SandboxResources identifies the namespace of a Conversation's artifacts and preview.
type SandboxResources struct {
	SessionID       string
	Running         bool
	PreviewArtifact string
}
