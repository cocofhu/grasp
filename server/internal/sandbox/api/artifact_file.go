package api

import "context"

// ArtifactFileOwner supplies the namespace lock when an import has no Run.
type ArtifactFileOwner interface {
	LockFileNamespace(ctx context.Context, runID string) error
}
