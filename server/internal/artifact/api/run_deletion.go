package api

import "context"

// RunDeletion removes the current artifacts in the run removal transaction.
type RunDeletion interface {
	DeleteCurrentArtifactsForRun(ctx context.Context, runID string) error
}
