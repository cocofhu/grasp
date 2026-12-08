package api

import "context"

// WorkflowArtifactDeletion removes live artifact records during workflow deletion.
type WorkflowArtifactDeletion interface {
	DeleteWorkflowArtifacts(ctx context.Context, runIDs []string) error
}
