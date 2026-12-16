package api

// WorkflowRevision identifies the exact product saved by a workflow turn.
type WorkflowRevision struct {
	ArtifactID string
	Name       string
	Revision   int
}
