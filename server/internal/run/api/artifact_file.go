package api

import "context"

// ArtifactFileOwner supplies the Run lock and attribution for file imports.
type ArtifactFileOwner interface {
	LockFileNamespace(ctx context.Context, runID string) (found bool, err error)
	ReadFileWorkflow(ctx context.Context, runID string) (workflowID, workflowName string, err error)
}
